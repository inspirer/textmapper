package compiler

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/inspirer/textmapper/grammar"
	"github.com/inspirer/textmapper/lalr"
	"github.com/inspirer/textmapper/parsers/tm/ast"
	"github.com/inspirer/textmapper/parsers/tm/selector"
	"github.com/inspirer/textmapper/status"
	"github.com/inspirer/textmapper/syntax"
	"github.com/inspirer/textmapper/util/container"
	"github.com/inspirer/textmapper/util/ident"
)

type syntaxLoader struct {
	resolver       *resolver
	noEmptyRules   bool
	optSuffix      string // if non-empty, triggers auto-instantiation of optional nonterminals
	aliasOptSuffix bool   // whether the default alias of a non-terminal symbol includes the opt suffix.
	*status.Status

	out      *syntax.Model
	sets     []*grammar.NamedSet
	prec     []lalr.Precedence
	mapping  []syntax.RangeToken
	expectSR int
	expectRR int

	namedSets map[string]int // -> index in source.Sets
	asserts   []assert

	params    map[string]int // -> index in source.Params
	nonterms  map[string]int // -> index in source.Nonterms
	cats      map[string]int // -> index in source.Cats
	paramPerm []int          // for parameter permutations
	ruleStack []*rhsRule

	expandOpts *syntax.ExpandOptions
}

func newSyntaxLoader(resolver *resolver, targetLang string, opts *grammar.Options, s *status.Status) *syntaxLoader {
	var expandOpts *syntax.ExpandOptions
	switch targetLang {
	case "cc":
		expandOpts = syntax.CcExpandOptions()
	case "rust":
		expandOpts = syntax.RustExpandOptions()
	default:
		expandOpts = syntax.DefaultExpandOptions()
	}
	expandOpts.ExpansionLimit = opts.ExpansionLimit
	expandOpts.ExpansionWarn = opts.ExpansionWarn

	return &syntaxLoader{
		resolver:       resolver,
		noEmptyRules:   opts.NoEmptyRules,
		optSuffix:      opts.OptInstantiationSuffix,
		aliasOptSuffix: opts.AliasIncludesOptSuffix,
		Status:         s,

		namedSets:  make(map[string]int),
		params:     make(map[string]int),
		nonterms:   make(map[string]int),
		cats:       make(map[string]int),
		expandOpts: expandOpts,
	}
}

func (c *syntaxLoader) collectParams(p ast.ParserSection) {
	for _, part := range p.GrammarPart() {
		if param, ok := part.(*ast.TemplateParam); ok {
			name := param.Name().Text()
			if _, exists := c.params[name]; exists {
				c.Errorf(param.Name(), "redeclaration of '%v'", name)
				continue
			}
			if _, exists := c.resolver.syms[name]; exists {
				c.Errorf(param.Name(), "template parameters cannot be named after terminals '%v'", name)
				continue
			}
			p := syntax.Param{Name: name, Origin: param.Name()}
			if val, ok := param.ParamValue(); ok {
				switch val := val.(type) {
				case *ast.BooleanLiteral:
					p.DefaultValue = val.Text()
				default:
					c.Errorf(val.TmNode(), "unsupported default value")
				}
			}
			if mod, ok := param.Modifier(); ok {
				if mod.Text() == "lookahead" {
					p.Lookahead = true
				} else {
					c.Errorf(mod, "unsupported syntax")
				}
			}
			c.params[name] = len(c.out.Params)
			c.out.Params = append(c.out.Params, p)
		}
	}
}

type nontermImpl struct {
	nonterm int // in source.Nonterms
	def     ast.Nonterm
}

func (c *syntaxLoader) collectNonterms(p ast.ParserSection) []nontermImpl {
	var ret []nontermImpl
	for _, part := range p.GrammarPart() {
		if nonterm, ok := part.(*ast.Nonterm); ok {
			name := nonterm.Name().Text()
			if _, ok := nonterm.Extend(); ok {
				// Nonterminal extensions have to reference an existing one.
				if index, exists := c.nonterms[name]; exists {
					ret = append(ret, nontermImpl{index, *nonterm})
					continue
				}
				c.Errorf(nonterm.Name(), "unresolved nonterminal '%v' to extend", name)

				// Note: we keep going here to avoid cascading errors.
			}

			if _, exists := c.resolver.syms[name]; exists {
				c.Errorf(nonterm.Name(), "redeclaration of '%v'", name)
				continue
			}
			if _, exists := c.nonterms[name]; exists {
				c.Errorf(nonterm.Name(), "redeclaration of '%v'", name)
				continue
			}
			if _, exists := c.params[name]; exists {
				c.Errorf(nonterm.Name(), "redeclaration of a template parameter '%v'", name)
				continue
			}
			id := ident.Produce(name, ident.CamelCase)
			if prev, exists := c.resolver.ids[id]; exists {
				c.Errorf(nonterm.Name(), "%v and %v get the same ID in generated code", name, prev)
			}

			_, inline := nonterm.Inline()
			nt := &syntax.Nonterm{
				Name:   name,
				Origin: nonterm.Name(),
				Inline: inline,
			}
			if rt, ok := nonterm.RawType(); ok {
				nt.Type = strings.TrimSuffix(strings.TrimPrefix(rt.Text(), "{"), "}")
			}

			var seen map[string]bool
			params, _ := nonterm.Params()
			for _, param := range params.List() {
				if seen == nil {
					seen = make(map[string]bool)
				}
				switch param := param.(type) {
				case *ast.ParamRef:
					name := param.Identifier().Text()
					if seen[name] {
						c.Errorf(param, "duplicate parameter reference '%v'", name)
						continue
					}
					seen[name] = true
					if i, ok := c.params[name]; ok {
						if !c.out.Params[i].Lookahead {
							nt.Params = append(nt.Params, i)
						} else {
							c.Errorf(param, "lookahead parameters cannot be declared '%v'", name)
						}
						continue
					}
					c.Errorf(param, "unresolved parameter reference '%v'", name)
				case *ast.InlineParameter:
					name := param.Name().Text()
					if _, exists := c.params[name]; exists {
						c.Errorf(param.Name().TmNode(), "redeclaration of '%v'", name)
						continue
					}
					p := syntax.Param{Name: name, Origin: param.Name().TmNode()}
					if val, ok := param.ParamValue(); ok {
						switch val := val.(type) {
						case *ast.BooleanLiteral:
							p.DefaultValue = val.Text()
						default:
							c.Errorf(val.TmNode(), "unsupported default value")
						}
					}
					nt.Params = append(nt.Params, len(c.out.Params))
					c.out.Params = append(c.out.Params, p)
				}
			}
			c.nonterms[name] = len(c.out.Nonterms)
			ret = append(ret, nontermImpl{len(c.out.Nonterms), *nonterm})
			c.out.Nonterms = append(c.out.Nonterms, nt)
		}
	}
	return ret
}

func (c *syntaxLoader) collectInputs(p ast.ParserSection, header status.SourceNode) {
	for _, part := range p.GrammarPart() {
		if input, ok := part.(*ast.DirectiveInput); ok {
			for _, ref := range input.InputRefs() {
				name := ref.Reference().Name()
				nonterm, found := c.nonterms[name.Text()]
				if !found {
					if _, isSet := c.namedSets[name.Text()]; isSet {
						c.Errorf(name, "named sets cannot be used as input nonterminals")
					} else {
						c.Errorf(name, "unresolved nonterminal '%v'", name.Text())
					}
					continue
				}
				if len(c.out.Nonterms[nonterm].Params) > 0 {
					c.Errorf(name, "input nonterminals cannot be parametrized")
				}
				if c.out.Nonterms[nonterm].Inline {
					c.Errorf(name, "input nonterminals cannot have an 'inline' property")
				}
				_, noeoi := ref.NoEoi()
				c.out.Inputs = append(c.out.Inputs, syntax.Input{Nonterm: nonterm, NoEoi: noeoi})
			}
		}
	}

	if len(c.out.Inputs) > 0 {
		return
	}

	input, found := c.nonterms["input"]
	switch {
	case found && len(c.out.Nonterms[input].Params) > 0:
		c.Errorf(c.out.Nonterms[input].Origin, "the 'input' nonterminal cannot be parametrized")
		found = false
	case found && c.out.Nonterms[input].Inline:
		c.Errorf(c.out.Nonterms[input].Origin, "the 'input' nonterminal cannot have an 'inline' property")
		found = false
	}
	if !found {
		c.Errorf(header, "the grammar does not specify an input nonterminal, use '%%input' to declare one")
		return
	}
	c.out.Inputs = append(c.out.Inputs, syntax.Input{Nonterm: input})
}

func (c *syntaxLoader) collectDirectives(p ast.ParserSection) {
	precTerms := container.NewBitSet(c.resolver.NumTokens)
	injected := container.NewBitSet(c.resolver.NumTokens)
	var seenSR, seenRR bool

	// We resolve `%generate` sets and `%assert` expressions in two passes so that
	// sets can reference other sets defined later in the grammar file.
	// We first allocate the target structure and map its index (pass 1).
	type setResolution struct {
		index int               // Index of the pre-allocated set structure in c.out.Sets.
		expr  ast.SetExpression // The AST set expression to evaluate in pass 2.
	}
	var setsToResolve []setResolution

	for _, part := range p.GrammarPart() {
		switch part := part.(type) {
		case *ast.DirectiveAssert:
			index := len(c.out.Sets)
			c.out.Sets = append(c.out.Sets, &syntax.TokenSet{})
			_, empty := part.Empty()
			c.asserts = append(c.asserts, assert{index: index, empty: empty})
			setsToResolve = append(setsToResolve, setResolution{index, part.RhsSet().Expr()})
		case *ast.DirectiveInterface:
			for _, id := range part.Ids() {
				text := id.Text()
				if _, exists := c.cats[text]; exists {
					c.Errorf(id, "duplicate interface declaration of '%v'", text)
					continue
				}
				index := len(c.out.Cats)
				c.out.Cats = append(c.out.Cats, text)
				c.cats[text] = index
			}
		case *ast.DirectivePrio:
			var assoc lalr.Associativity
			switch part.Assoc().Text() {
			case "left":
				assoc = lalr.Left
			case "right":
				assoc = lalr.Right
			case "nonassoc":
				assoc = lalr.NonAssoc
			default:
				c.Errorf(part, "unsupported associativity")
				continue
			}
			prec := lalr.Precedence{Associativity: assoc}
			for _, ref := range part.Symbols() {
				name := ref.Name()
				sym, ok := c.resolver.syms[name.Text()]
				if !ok || sym >= c.resolver.NumTokens {
					if _, isSet := c.namedSets[name.Text()]; isSet {
						c.Errorf(name, "named sets cannot be used as terminals")
					} else {
						c.Errorf(name, "unresolved reference '%v'", name.Text())
					}
					continue
				}
				if precTerms.Get(sym) {
					c.Errorf(name, "second precedence rule for '%v'", name.Text())
					continue
				}
				precTerms.Set(sym)
				prec.Terminals = append(prec.Terminals, lalr.Sym(sym))
			}
			if len(prec.Terminals) > 0 {
				c.prec = append(c.prec, prec)
			}
		case *ast.DirectiveExpect:
			if seenSR {
				c.Errorf(part, "duplicate %%expect directive")
				continue
			}
			seenSR = true
			c.expectSR, _ = strconv.Atoi(part.Child(selector.IntegerLiteral).Text())
		case *ast.DirectiveExpectRR:
			if seenRR {
				c.Errorf(part, "duplicate %%expect-rr directive")
				continue
			}
			seenRR = true
			c.expectRR, _ = strconv.Atoi(part.Child(selector.IntegerLiteral).Text())
		case *ast.DirectiveInject:
			name := part.Symref().Name()
			sym, ok := c.resolver.syms[name.Text()]
			if !ok || sym >= c.resolver.NumTokens {
				if _, isSet := c.namedSets[name.Text()]; isSet {
					c.Errorf(name, "named sets cannot be injected")
				} else {
					c.Errorf(name, "unresolved reference '%v'", name.Text())
				}
				break
			}
			if injected.Get(sym) {
				c.Errorf(name, "second %%inject directive for '%v'", name.Text())
				break
			}
			injected.Set(sym)
			if as, ok := part.ReportClause().ReportAs(); ok {
				c.Errorf(as, "reporting terminals 'as' some category is not supported")
			}

			var flags []string
			for _, id := range part.ReportClause().Flags() {
				flags = append(flags, id.Text())
			}
			c.mapping = append(c.mapping, syntax.RangeToken{
				Token:  sym,
				Name:   part.ReportClause().Action().Text(),
				Flags:  flags,
				Origin: part,
			})

		case *ast.DirectiveSet:
			name := part.Name()
			if name.Text() == "afterErr" {
				c.Errorf(name, "'afterErr' is reserved for built-in error recovery")
				continue
			}
			if _, ok := c.namedSets[name.Text()]; ok {
				c.Errorf(name, "redeclaration of token set '%v'", name.Text())
				continue
			}

			index := len(c.out.Sets)
			c.out.Sets = append(c.out.Sets, &syntax.TokenSet{})
			c.namedSets[name.Text()] = index
			c.sets = append(c.sets, &grammar.NamedSet{
				Name: name.Text(),
				Expr: part.RhsSet().Text(), // Note: this gets replaced later with instantiated names
			})
			setsToResolve = append(setsToResolve, setResolution{index, part.RhsSet().Expr()})
		}
	}
	// Sets pass 2. Resolve the rhs.
	for _, s := range setsToResolve {
		set := c.convertSet(s.expr)
		if slices.Contains(c.out.Sets, set) {
			// This is another name for a set that we might not have resolved yet. Refer to it.
			set = &syntax.TokenSet{Kind: syntax.Union, Sub: []*syntax.TokenSet{set}, Origin: s.expr.TmNode()}
		}
		*c.out.Sets[s.index] = *set
	}

	for _, mapping := range c.mapping {
		if _, ok := c.cats[mapping.Name]; ok {
			c.Errorf(mapping.Origin, "selector clauses (%v) cannot be used with injected terminals", mapping.Name)
		}
	}
}

func (c *syntaxLoader) convertSet(expr ast.SetExpression) *syntax.TokenSet {
	switch expr := expr.(type) {
	case *ast.SetAnd:
		return &syntax.TokenSet{
			Kind:   syntax.Intersection,
			Sub:    []*syntax.TokenSet{c.convertSet(expr.Left()), c.convertSet(expr.Right())},
			Origin: expr,
		}
	case *ast.SetComplement:
		return &syntax.TokenSet{
			Kind:   syntax.Complement,
			Sub:    []*syntax.TokenSet{c.convertSet(expr.Inner())},
			Origin: expr,
		}
	case *ast.SetCompound:
		return c.convertSet(expr.Inner())
	case *ast.SetOr:
		return &syntax.TokenSet{
			Kind:   syntax.Union,
			Sub:    []*syntax.TokenSet{c.convertSet(expr.Left()), c.convertSet(expr.Right())},
			Origin: expr,
		}
	case *ast.SetSymbol:
		name := expr.Symbol().Name().Text()

		_, isTerminal := c.resolver.syms[name]
		_, isNonterm := c.nonterms[name]
		isOpt := !isTerminal && !isNonterm && c.optSuffix != "" && len(name) > len(c.optSuffix) && strings.HasSuffix(name, c.optSuffix)

		if !isTerminal && !isNonterm && !isOpt {
			if index, ok := c.namedSets[name]; ok {
				if _, ok := expr.Symbol().Args(); ok {
					c.Errorf(expr.Symbol().Name(), "named sets cannot have arguments")
				}
				if op, hasOp := expr.Operator(); hasOp {
					c.Errorf(op, "operator %v cannot be applied to a named set", op.Text())
				}
				return c.out.Sets[index]
			}
		}

		ret := &syntax.TokenSet{Kind: syntax.Any}
		if op, ok := expr.Operator(); ok {
			switch op.Text() {
			case "first":
				ret.Kind = syntax.First
			case "last":
				ret.Kind = syntax.Last
			case "precede":
				ret.Kind = syntax.Precede
			case "follow":
				ret.Kind = syntax.Follow
			default:
				c.Errorf(op, "operator must be one of: first, last, precede or follow")
			}
		}
		ret.Symbol, ret.Args = c.resolveRef(expr.Symbol(), nil /*nonterm*/)
		return ret
	default:
		c.Errorf(expr.TmNode(), "syntax error")
		return &syntax.TokenSet{} // == eoi
	}
}

func (c *syntaxLoader) pred(ref ast.ParamRef, nonterm *syntax.Nonterm, op syntax.PredicateOp, val string, origin ast.PredicateExpression) *syntax.Predicate {
	param, ok := c.resolveParam(ref, nonterm)
	if !ok {
		return nil
	}
	return &syntax.Predicate{
		Op:     op,
		Param:  param,
		Value:  val,
		Origin: origin.TmNode(),
	}
}

func (c *syntaxLoader) predNot(pred *syntax.Predicate, origin ast.PredicateExpression) *syntax.Predicate {
	if pred == nil {
		return nil
	}
	return &syntax.Predicate{
		Op:     syntax.Not,
		Sub:    []*syntax.Predicate{pred},
		Origin: origin.TmNode(),
	}
}

func (c *syntaxLoader) predLiteral(ref ast.ParamRef, nonterm *syntax.Nonterm, literal ast.Literal, origin ast.PredicateExpression) *syntax.Predicate {
	lit, ok := literal.(*ast.StringLiteral)
	if !ok {
		c.Errorf(literal.TmNode(), "string is expected")
		return nil
	}
	val, err := strconv.Unquote(lit.Text())
	if err != nil {
		c.Errorf(lit, "cannot parse string literal: %v", err)
		return nil
	}
	return c.pred(ref, nonterm, syntax.Equals, val, origin)
}

func (c *syntaxLoader) predList(op syntax.PredicateOp, list []ast.PredicateExpression, nonterm *syntax.Nonterm, origin ast.PredicateExpression) *syntax.Predicate {
	var out []*syntax.Predicate
	for _, expr := range list {
		if p := c.convertPredicate(expr, nonterm); p != nil {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return &syntax.Predicate{
		Op:     op,
		Sub:    out,
		Origin: origin.TmNode(),
	}
}

func (c *syntaxLoader) convertPredicate(expr ast.PredicateExpression, nonterm *syntax.Nonterm) *syntax.Predicate {
	switch expr := expr.(type) {
	case *ast.PredicateOr:
		return c.predList(syntax.Or, []ast.PredicateExpression{expr.Left(), expr.Right()}, nonterm, expr)
	case *ast.PredicateAnd:
		return c.predList(syntax.And, []ast.PredicateExpression{expr.Left(), expr.Right()}, nonterm, expr)
	case *ast.ParamRef:
		return c.pred(*expr, nonterm, syntax.Equals, "true", expr)
	case *ast.PredicateNot:
		return c.predNot(c.pred(expr.ParamRef(), nonterm, syntax.Equals, "true", expr), expr)
	case *ast.PredicateEq:
		return c.predLiteral(expr.ParamRef(), nonterm, expr.Literal(), expr)
	case *ast.PredicateNotEq:
		return c.predNot(c.predLiteral(expr.ParamRef(), nonterm, expr.Literal(), expr), expr)
	default:
		c.Errorf(expr.TmNode(), "syntax error")
		return nil
	}
}

func (c *syntaxLoader) resolveParam(ref ast.ParamRef, nonterm *syntax.Nonterm) (int, bool) {
	name := ref.Identifier().Text()
	for _, p := range nonterm.Params {
		if name == c.out.Params[p].Name {
			return p, true
		}
	}

	if p, ok := c.params[name]; ok && c.out.Params[p].Lookahead {
		// Lookahead parameters don't have to be declared.
		return p, true
	}

	c.Errorf(ref.Identifier(), "unresolved parameter reference '%v' (in %v)", name, nonterm.Name)
	return 0, false
}

func (c *syntaxLoader) instantiateOpt(name string, origin ast.Symref) (int, bool) {
	nt := &syntax.Nonterm{
		Name:   name,
		Origin: origin,
	}

	var ref *syntax.Expr
	target := strings.TrimSuffix(name, c.optSuffix)
	var sym int
	var symType string
	if index, ok := c.resolver.syms[target]; ok {
		// Opt-terminal is also supported, e.g. KW_Aopt for KW_A.
		sym = index
		symType = c.resolver.Syms[sym].Type
		if c.expandOpts.OptionalType != nil {
			nt.Type = c.expandOpts.OptionalType(symType)
		}
		ref = &syntax.Expr{Kind: syntax.Reference, Symbol: sym, Origin: origin, Model: c.out, Pos: 1}
	} else if nonterm, ok := c.nonterms[target]; ok {
		sym = c.resolver.NumTokens + nonterm
		symType = c.out.Nonterms[nonterm].Type
		if c.expandOpts.OptionalType != nil {
			nt.Type = c.expandOpts.OptionalType(symType)
		}
		nt.Params = c.out.Nonterms[nonterm].Params
		ref = &syntax.Expr{Kind: syntax.Reference, Symbol: sym, Origin: origin, Model: c.out, Pos: 1}
		for _, param := range nt.Params {
			ref.Args = append(ref.Args, syntax.Arg{Param: param, TakeFrom: param})
		}
	} else {
		// Unresolved.
		return 0, false
	}
	nt.Value = &syntax.Expr{Kind: syntax.Optional, Sub: []*syntax.Expr{ref}, Origin: origin}

	if nt.Type != "" && c.expandOpts.OptionalCmd != nil {
		refs := map[int]syntax.ArgRef{
			1: syntax.ArgRef{Pos: 1, Kind: "reference", Optional: true, Symbol: sym},
		}
		cmdArgs := &syntax.CmdArgs{MaxPos: 2, Names: map[string][]int{target: {1}}, ArgRefs: refs}
		cmd := &syntax.Expr{Kind: syntax.Command, Name: c.expandOpts.OptionalCmd(symType), CmdArgs: cmdArgs, Origin: origin}
		nt.Value = &syntax.Expr{Kind: syntax.Sequence, Sub: []*syntax.Expr{nt.Value, cmd}, Origin: origin}
	}

	c.nonterms[name] = len(c.out.Nonterms)
	index := c.resolver.NumTokens + len(c.out.Nonterms)
	c.out.Nonterms = append(c.out.Nonterms, nt)
	return index, true
}

func (c *syntaxLoader) resolveRef(ref ast.Symref, nonterm *syntax.Nonterm) (int, []syntax.Arg) {
	name := ref.Name()
	text := name.Text()
	index, ok := c.resolver.syms[text]
	if !ok {
		index, ok = c.nonterms[text]
		if ok {
			index += c.resolver.NumTokens
		}
	}
	if !ok && c.optSuffix != "" && len(text) > len(c.optSuffix) && strings.HasSuffix(text, c.optSuffix) {
		index, ok = c.instantiateOpt(text, ref)
	}
	if !ok {
		if _, isSet := c.namedSets[text]; isSet {
			c.Errorf(name, "named sets must be referenced using the set(...) syntax")
		} else {
			c.Errorf(name, "unresolved reference '%v'", text)
		}
		return 0, nil // == eoi
	}

	if index < c.resolver.NumTokens {
		if args, ok := ref.Args(); ok {
			c.Errorf(args, "terminals cannot be parametrized")
		}
		return index, nil
	}

	target := c.out.Nonterms[index-c.resolver.NumTokens]
	required := container.NewBitSet(len(c.out.Params))
	populated := container.NewBitSet(len(c.out.Params))
	for _, p := range target.Params {
		required.Set(p)
	}
	var args []syntax.Arg
	if arguments, ok := ref.Args(); ok {
		for _, arg := range arguments.ArgList() {
			var ref ast.ParamRef
			out := syntax.Arg{Origin: arg.TmNode()}
			switch arg := arg.(type) {
			case *ast.ArgumentFalse:
				ref = arg.Name()
				out.Value = "false"
			case *ast.ArgumentTrue:
				ref = arg.Name()
				out.Value = "true"
			case *ast.ArgumentVal:
				ref = arg.Name()
				if val, ok := arg.Val(); ok {
					switch val := val.(type) {
					case *ast.BooleanLiteral:
						out.Value = val.Text()
					case *ast.ParamRef:
						if nonterm == nil {
							c.Errorf(val.Identifier(), "unresolved parameter reference '%v'", val.Identifier().Text())
							continue
						}
						out.TakeFrom, ok = c.resolveParam(*val, nonterm)
						if !ok {
							continue
						}
					default:
						c.Errorf(val.TmNode(), "unsupported value")
						continue
					}
					break
				}
				if nonterm == nil {
					c.Errorf(ref, "missing value")
					continue
				}
				// Note: matching by name enables value propagation between inline parameters.
				out.TakeFrom, ok = c.resolveParam(ref, nonterm)
				if !ok {
					continue
				}
			default:
				c.Errorf(arg.TmNode(), "syntax error")
				continue
			}
			param, ok := c.resolveParam(ref, target)
			if !ok {
				continue
			}
			if populated.Get(param) {
				c.Errorf(ref, "second argument for '%v'", c.out.Params[param].Name)
				continue
			}
			populated.Set(param)
			required.Clear(param)
			out.Param = param
			out.Origin = ref
			args = append(args, out)
		}
	}

	var uninitialized []string
	for _, p := range required.Slice(nil) {
		param := c.out.Params[p]
		if nonterm != nil {
			var found bool
			for _, from := range nonterm.Params {
				// Note: matching by name enables value propagation between inline parameters.
				if param.Name == c.out.Params[from].Name {
					args = append(args, syntax.Arg{
						Param:    p,
						TakeFrom: from,
					})
					found = true
					break
				}
			}
			if found {
				continue
			}
		}
		if param.DefaultValue != "" {
			args = append(args, syntax.Arg{
				Param: p,
				Value: param.DefaultValue,
			})
			continue
		}
		uninitialized = append(uninitialized, param.Name)
	}
	if len(uninitialized) > 0 {
		c.Errorf(ref.Name(), "uninitialized parameters: %v", strings.Join(uninitialized, ", "))
	}
	c.sortArgs(target.Params, args)
	return index, args
}

func (c *syntaxLoader) sortArgs(params []int, args []syntax.Arg) {
	if len(args) < 2 {
		return
	}
	pos := c.paramPerm
	for i := range pos {
		pos[i] = -1
	}
	for i, param := range params {
		pos[param] = i
	}
	e := len(params)
	for i, index := range pos {
		if index == -1 {
			pos[i] = e
			e++
		}
	}
	sort.Slice(args, func(i, j int) bool { return pos[args[i].Param] < pos[args[j].Param] })
}

func (c *syntaxLoader) convertReportClause(n ast.ReportClause) report {
	action := n.Action().Text()
	if len(action) == 0 {
		return report{}
	}
	var flags []string
	for _, id := range n.Flags() {
		flags = append(flags, id.Text())
	}
	if len(flags) > 0 && c.isSelector(action) {
		c.Errorf(n.Action(), "selector clauses cannot be used together with flags")
		flags = nil
	}
	ret := report{
		node: &syntax.Expr{Kind: syntax.Arrow, Name: action, ArrowFlags: flags, Origin: n},
	}
	if c.isSelector(action) {
		ret.selector = ret.node
		ret.node = nil
	}
	if as, ok := n.ReportAs(); ok {
		if ret.selector != nil {
			c.Errorf(as, "reporting a selector 'as' some other node is not supported")
			return ret
		}
		if !c.isSelector(as.Identifier().Text()) {
			c.Errorf(as, "'as' expects a selector")
			return ret
		}
		ret.selector = &syntax.Expr{Kind: syntax.Arrow, Name: as.Identifier().Text(), Origin: as}
	}
	return ret
}

func (c *syntaxLoader) convertSeparator(sep ast.ListSeparator) *syntax.Expr {
	var subs []*syntax.Expr
	for _, ref := range sep.Separator() {
		sym, _ := c.resolveRef(ref, nil /*nonterm*/)
		if sym >= c.resolver.NumTokens {
			c.Errorf(ref, "separators must be terminals")
			continue
		}
		expr := &syntax.Expr{Kind: syntax.Reference, Symbol: sym, Origin: ref, Model: c.out}
		subs = append(subs, expr)
	}
	switch len(subs) {
	case 0:
		return &syntax.Expr{Kind: syntax.Empty, Origin: sep}
	case 1:
		return subs[0]
	}
	return &syntax.Expr{
		Kind:   syntax.Sequence,
		Sub:    subs,
		Origin: sep,
	}
}

func (c *syntaxLoader) allocatePos(underOpts bool, kind string, sym int) int {
	rule := c.currentRule()
	pos := rule.maxPos()
	rule.incPos()
	ref := syntax.ArgRef{Pos: pos, Kind: kind, Optional: underOpts, Symbol: sym}
	rule.argRefs = append(rule.argRefs, ref)
	return pos
}

func (c *syntaxLoader) pushName(name string, pos ...int) {
	rule := c.currentRule()
	// Names need to be unique across the top-level rule.
	// If a collision occurs, a unique #N suffix will be appended automatically.
	var topNames map[string][]int
	names := rule.names
	if rule.isTopLevel() {
		topNames = rule.names
	} else {
		topNames = rule.top.names
	}
	var index int
	if _, ok := topNames[name+"#0"]; ok {
		for {
			index++
			if _, ok := topNames[fmt.Sprintf("%v#%v", name, index)]; !ok {
				break
			}
		}
	} else if val, ok := topNames[name]; ok {
		topNames[name+"#0"] = val
		names[name+"#0"] = val
		delete(topNames, name)
		delete(names, name)
		index = 1
	}
	if index > 0 {
		name = fmt.Sprintf("%v#%v", name, index)
	}
	topNames[name] = pos
	names[name] = pos
}

func (c *syntaxLoader) convertPart(p ast.RhsPart, nonterm *syntax.Nonterm, underOpts bool) *syntax.Expr {
	rhs := c.currentRule()
	switch p := p.(type) {
	case *ast.Command:
		args := &syntax.CmdArgs{MaxPos: rhs.maxPos()}
		if len(rhs.names) > 0 {
			// Only names and references preceding the command are available to its code.
			// Note: the list below can include entities from a different alternative but
			// they'll be automatically filtered later on.
			args.Names = make(map[string][]int)
			for k, v := range rhs.names {
				if !c.aliasOptSuffix && len(k) > len(c.optSuffix) && strings.HasSuffix(k, c.optSuffix) {
					k = strings.TrimSuffix(k, c.optSuffix)
				}
				args.Names[k] = v
			}
		}
		if len(rhs.argRefs) > 0 {
			args.ArgRefs = make(map[int]syntax.ArgRef)
			for _, argRef := range rhs.argRefs {
				args.ArgRefs[argRef.Pos] = argRef
			}
		}
		text := p.Text()
		return &syntax.Expr{Kind: syntax.Command, Name: text, CmdArgs: args, Origin: p}
	case *ast.RhsAssignment:
		inner := c.convertPart(p.Inner(), nonterm, underOpts)
		name := p.Id().Text()
		subs := []*syntax.Expr{inner}
		return &syntax.Expr{Kind: syntax.Assign, Name: name, Sub: subs, Origin: p}
	case *ast.RhsPlusAssignment:
		subs := []*syntax.Expr{c.convertPart(p.Inner(), nonterm, underOpts)}
		return &syntax.Expr{Kind: syntax.Append, Name: p.Id().Text(), Sub: subs, Origin: p}
	case *ast.RhsAlias:
		ret := c.convertPart(p.Inner(), nonterm, underOpts)

		name := p.Name().Text()

		// Traverse the generated syntax tree for the alias's inner content.
		// If the inner content is a choice or sequence (which have e.Pos == 0),
		// we drill down to collect all explicitly positioned elements.
		// This allows a single alias to cover multiple alternatives or span across a sequence.
		var positions []int
		var collectPos func(e *syntax.Expr)
		collectPos = func(e *syntax.Expr) {
			if e.Pos > 0 && (e.Kind == syntax.Reference || e.Kind == syntax.Set || e.Kind == syntax.List) {
				positions = append(positions, e.Pos)
				return
			}
			for _, sub := range e.Sub {
				collectPos(sub)
			}
		}

		collectPos(ret)
		if len(positions) > 0 {
			c.pushName(name, positions...)
		}
		return ret
	case *ast.RhsCast:
		// TODO implement
	case *ast.RhsLookahead:
		var subs []*syntax.Expr
		for _, pred := range p.Predicates() {
			sym, args := c.resolveRef(pred.Symref(), nonterm)
			if sym < c.resolver.NumTokens {
				c.Errorf(pred.Symref(), "lookahead expressions do not support terminals")
				continue
			}
			expr := &syntax.Expr{Kind: syntax.Reference, Symbol: sym, Args: args, Origin: pred.Symref(), Model: c.out}
			if _, not := pred.Not(); not {
				expr = &syntax.Expr{Kind: syntax.LookaheadNot, Sub: []*syntax.Expr{expr}, Origin: pred}
			}
			subs = append(subs, expr)
		}
		if len(subs) == 0 {
			return &syntax.Expr{Kind: syntax.Empty, Origin: p}
		}
		return &syntax.Expr{Kind: syntax.Lookahead, Sub: subs, Origin: p}
	case *ast.RhsNested:
		return c.convertRules(p.Rule0(), nonterm, report{} /*defaultReport*/, false /*topLevel*/, underOpts, p)
	case *ast.RhsOptional:
		subs := []*syntax.Expr{c.convertPart(p.Inner(), nonterm, true /*underOpts*/)}
		return &syntax.Expr{Kind: syntax.Optional, Sub: subs, Origin: p}
	case *ast.RhsPlusList:
		c.pushRule(true /*topLevel*/)
		seq := c.convertSequence(p.RuleParts(), nonterm, false /*topLevel*/, underOpts, p)
		c.popRule()
		subs := []*syntax.Expr{seq}
		if sep := c.convertSeparator(p.ListSeparator()); sep.Kind != syntax.Empty {
			subs = []*syntax.Expr{seq, sep}
		}
		return &syntax.Expr{Kind: syntax.List, Sub: subs, ListFlags: syntax.OneOrMore, Pos: c.allocatePos(underOpts, "plusList", -1 /*sym*/), Origin: p}
	case *ast.RhsStarList:
		c.pushRule(true /*topLevel*/)
		seq := c.convertSequence(p.RuleParts(), nonterm, false /*topLevel*/, underOpts, p)
		c.popRule()
		subs := []*syntax.Expr{seq}
		if sep := c.convertSeparator(p.ListSeparator()); sep.Kind != syntax.Empty {
			subs = []*syntax.Expr{seq, sep}
		}
		return &syntax.Expr{Kind: syntax.List, Sub: subs, Pos: c.allocatePos(underOpts, "starList", -1 /*sym*/), Origin: p}
	case *ast.RhsPlusQuantifier:
		c.pushRule(true /*topLevel*/)
		subs := []*syntax.Expr{c.convertPart(p.Inner(), nonterm, underOpts)}
		c.popRule()
		return &syntax.Expr{Kind: syntax.List, Sub: subs, ListFlags: syntax.OneOrMore, Pos: c.allocatePos(underOpts, "plusQuantifier", -1 /*sym*/), Origin: p}
	case *ast.RhsStarQuantifier:
		c.pushRule(true /*topLevel*/)
		subs := []*syntax.Expr{c.convertPart(p.Inner(), nonterm, underOpts)}
		c.popRule()
		return &syntax.Expr{Kind: syntax.List, Sub: subs, Pos: c.allocatePos(underOpts, "starQuantifier", -1 /*sym*/), Origin: p}
	case *ast.RhsSet:
		c.pushRule(true /*topLevel*/)
		set := c.convertSet(p.Expr())
		c.popRule()
		// convertSet might return a named set from c.out.Sets, don't insert it the second time.
		index := slices.Index(c.out.Sets, set)
		if index == -1 {
			index = len(c.out.Sets)
			c.out.Sets = append(c.out.Sets, set)
		}
		return &syntax.Expr{Kind: syntax.Set, Pos: c.allocatePos(underOpts, "set", -1 /*sym*/), SetIndex: index, Origin: p, Model: c.out}
	case *ast.RhsSymbol:
		sym, args := c.resolveRef(p.Reference(), nonterm)
		pos := c.allocatePos(underOpts, "reference", sym)
		c.pushName(p.Reference().Name().Text(), pos)
		return &syntax.Expr{Kind: syntax.Reference, Symbol: sym, Args: args, Pos: pos, Origin: p, Model: c.out}
	case *ast.StateMarker:
		return &syntax.Expr{Kind: syntax.StateMarker, Name: p.Name().Text(), Origin: p}
	case *ast.SyntaxProblem:
		c.Errorf(p, "syntax error")
		return &syntax.Expr{Kind: syntax.Empty, Origin: p}
	}
	c.Errorf(p.TmNode(), "unsupported syntax (%T)", p)
	return &syntax.Expr{Kind: syntax.Empty, Origin: p.TmNode()}
}

func (c *syntaxLoader) convertSequence(parts []ast.RhsPart, nonterm *syntax.Nonterm, topLevel, underOpts bool, origin status.SourceNode) *syntax.Expr {
	var subs []*syntax.Expr
	var empty *ast.RhsEmpty
	var nonEmpty, afterMarker bool
	checkMarkers := func(p ast.RhsPart) {
		if afterMarker {
			c.Errorf(p.TmNode(), "%%shift and %%reduce must follow all symbols of the rule; use set(...) to list several tokens")
			afterMarker = false // report once
		}
	}
	for _, p := range parts {
		switch p := p.(type) {
		case *ast.RhsEmpty:
			if empty != nil {
				c.Errorf(p, "duplicate %%empty marker")
			}
			checkMarkers(p)
			empty = p
			continue
		case *ast.RhsPrec:
			if !topLevel {
				c.Errorf(p, "precedence markers are only allowed in the top level rules")
			}
			continue
		case *ast.RhsShift:
			if !topLevel {
				c.Errorf(p, "%%shift markers are only allowed in the top level rules")
			}
			afterMarker = topLevel
			continue
		case *ast.RhsReduce:
			if !topLevel {
				c.Errorf(p, "%%reduce markers are only allowed in the top level rules")
			}
			afterMarker = topLevel
			continue
		case *ast.Command, *ast.StateMarker:
			// ok
		default:
			nonEmpty = true
			checkMarkers(p)
		}

		out := c.convertPart(p, nonterm, underOpts)
		if out.Kind != syntax.Empty {
			subs = append(subs, out)
		}
	}
	switch {
	case c.noEmptyRules && !nonEmpty && empty == nil:
		c.Errorf(origin, "empty alternative without an %%empty marker")
	case nonEmpty && empty != nil:
		c.Errorf(empty, "%%empty marker found inside a non-empty alternative")
	}
	switch len(subs) {
	case 0:
		return &syntax.Expr{Kind: syntax.Empty, Origin: origin}
	case 1:
		return subs[0]
	}
	return &syntax.Expr{
		Kind:   syntax.Sequence,
		Sub:    subs,
		Origin: origin,
	}
}

type report struct {
	node     *syntax.Expr // of syntax.Arrow
	selector *syntax.Expr // of syntax.Arrow
}

func (r report) withDefault(def report) report {
	if r.node == nil && r.selector == nil {
		return def
	}
	if r.selector == nil && def.selector != nil {
		return report{r.node, def.selector}
	}
	return r
}

func (r report) apply(expr *syntax.Expr) *syntax.Expr {
	if r.node != nil {
		e := *r.node
		e.Sub = []*syntax.Expr{expr}
		expr = &e
	}
	if r.selector != nil {
		e := *r.selector
		e.Sub = []*syntax.Expr{expr}
		expr = &e
	}
	return expr
}

func (c *syntaxLoader) isSelector(name string) bool {
	_, ok := c.cats[name]
	return ok
}

func (c *syntaxLoader) convertRules(rules []ast.Rule0, nonterm *syntax.Nonterm, defaultReport report, topLevel, underOpts bool, origin status.SourceNode) *syntax.Expr {
	var subs []*syntax.Expr

	if !topLevel && len(rules) > 1 {
		// This is a nested choice, e.g. the "(a | b)" in "start: (a | b) c".
		underOpts = true
	}

	for _, rule0 := range rules {
		rule, ok := rule0.(*ast.Rule)
		if !ok {
			c.Errorf(rule0.TmNode(), "syntax error")
			continue
		}

		c.pushRule(topLevel)
		var prec *ast.RhsPrec
		var shift *ast.RhsShift
		var reduce *ast.RhsReduce
		for _, p := range rule.RhsPart() {
			switch p := p.(type) {
			case *ast.RhsPrec:
				if prec != nil {
					c.Errorf(p, "duplicate %%prec marker")
					break
				}
				prec = p
			case *ast.RhsShift:
				if shift != nil {
					c.Errorf(p, "duplicate %%shift marker")
					break
				}
				shift = p
			case *ast.RhsReduce:
				if reduce != nil {
					c.Errorf(p, "duplicate %%reduce marker")
					break
				}
				reduce = p
			}
		}

		expr := c.convertSequence(rule.RhsPart(), nonterm, topLevel, underOpts, rule)
		clause, _ := rule.ReportClause()
		expr = c.convertReportClause(clause).withDefault(defaultReport).apply(expr)
		if prec != nil && topLevel {
			sym, _ := c.resolveRef(prec.Symref(), nonterm)
			if sym < c.resolver.NumTokens {
				expr = &syntax.Expr{Kind: syntax.Prec, Symbol: sym, Sub: []*syntax.Expr{expr}, Model: c.out, Origin: prec}
			} else {
				c.Errorf(prec.Symref(), "terminal is expected")
			}
		}
		if shift != nil && topLevel {
			ref, hasRef := shift.Symref()
			rhsSet, hasSet := shift.RhsSet()
			if setIndex, ok := c.resolveTokenSetArg(ref, hasRef, rhsSet, hasSet); ok {
				expr = &syntax.Expr{Kind: syntax.Shift, SetIndex: setIndex, Sub: []*syntax.Expr{expr}, Model: c.out, Origin: shift}
			}
		}
		if reduce != nil && topLevel {
			ref, hasRef := reduce.Symref()
			rhsSet, hasSet := reduce.RhsSet()
			if setIndex, ok := c.resolveTokenSetArg(ref, hasRef, rhsSet, hasSet); ok {
				expr = &syntax.Expr{Kind: syntax.Reduce, SetIndex: setIndex, Sub: []*syntax.Expr{expr}, Model: c.out, Origin: reduce}
			}
		}
		if pred, ok := rule.Predicate(); ok {
			p := c.convertPredicate(pred.PredicateExpression(), nonterm)
			if p != nil {
				expr = &syntax.Expr{Kind: syntax.Conditional, Predicate: p, Sub: []*syntax.Expr{expr}, Model: c.out, Origin: pred}
			}
		}

		subs = append(subs, expr)
		c.popRule()
	}
	switch len(subs) {
	case 0:
		return &syntax.Expr{Kind: syntax.Empty, Origin: origin}
	case 1:
		return subs[0]
	}
	return &syntax.Expr{
		Kind:   syntax.Choice,
		Sub:    subs,
		Origin: origin,
	}
}

// resolveTokenSetArg returns the index of the token set that is used as an argument of a marker.
func (c *syntaxLoader) resolveTokenSetArg(ref ast.Symref, hasRef bool, rhsSet ast.RhsSet, hasSet bool) (int, bool) {
	// Note: equal markers share one set, so that the rules that have them can be compared.
	addSet := func(set *syntax.TokenSet) int {
		index := slices.IndexFunc(c.out.Sets, set.Equal)
		if index == -1 {
			index = len(c.out.Sets)
			c.out.Sets = append(c.out.Sets, set)
		}
		return index
	}
	if hasSet {
		c.pushRule(true /*topLevel*/)
		set := c.convertSet(rhsSet.Expr())
		c.popRule()
		return addSet(set), true
	}
	if !hasRef {
		return 0, false
	}
	name := ref.Name()
	text := name.Text()
	if sym, ok := c.resolver.syms[text]; ok && sym < c.resolver.NumTokens {
		return addSet(&syntax.TokenSet{Kind: syntax.Any, Symbol: sym, Origin: ref}), true
	}
	if index, ok := c.namedSets[text]; ok {
		return index, true
	}
	if _, ok := c.nonterms[text]; ok {
		c.Errorf(ref, "terminal or token set is expected")
		return 0, false
	}
	if c.optSuffix != "" && len(text) > len(c.optSuffix) && strings.HasSuffix(text, c.optSuffix) {
		target := text[:len(text)-len(c.optSuffix)]
		if _, ok := c.resolver.syms[target]; ok {
			c.Errorf(ref, "terminal or token set is expected")
			return 0, false
		}
		if _, ok := c.nonterms[target]; ok {
			c.Errorf(ref, "terminal or token set is expected")
			return 0, false
		}
	}
	c.Errorf(name, "unresolved reference '%v'", text)
	return 0, false
}

func (c *syntaxLoader) load(p ast.ParserSection, header status.SourceNode) {
	c.out = new(syntax.Model)
	for _, sym := range c.resolver.Syms {
		c.out.Terminals = append(c.out.Terminals, syntax.Terminal{Name: sym.ID, Type: sym.Type})
	}
	c.collectParams(p)
	nonterms := c.collectNonterms(p)
	c.paramPerm = make([]int, len(c.out.Params))

	c.collectInputs(p, header)
	c.collectDirectives(p)

	if errSym, ok := c.resolver.syms["error"]; ok {
		// %generate afterErr = set(follow error);
		const name = "afterErr"
		c.namedSets[name] = len(c.out.Sets)
		c.sets = append(c.sets, &grammar.NamedSet{
			Name: name,
			Expr: "set(follow error)",
		})
		c.out.Sets = append(c.out.Sets, &syntax.TokenSet{
			Kind:   syntax.Follow,
			Symbol: errSym,
		})
	}

	for _, nt := range nonterms {
		clause, _ := nt.def.ReportClause()
		if alias, ok := nt.def.Alias(); ok {
			c.Errorf(alias, "nonterminal aliases are not yet supported")
		}
		defaultReport := c.convertReportClause(clause)
		expr := c.convertRules(nt.def.Rule0(), c.out.Nonterms[nt.nonterm], defaultReport, true /*topLevel*/, false /*underOpts*/, nt.def)
		c.out.Nonterms[nt.nonterm].Value = or(c.out.Nonterms[nt.nonterm].Value, expr)
	}
}

func or(a, b *syntax.Expr) *syntax.Expr {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case a.Kind == syntax.Choice && b.Kind == syntax.Choice:
		a.Sub = append(a.Sub, b.Sub...)
		return a
	case a.Kind == syntax.Choice:
		a.Sub = append(a.Sub, b)
		return a
	case b.Kind == syntax.Choice:
		b.Sub = append([]*syntax.Expr{a}, b.Sub...)
		return b
	}
	return &syntax.Expr{Kind: syntax.Choice, Sub: []*syntax.Expr{a, b}, Origin: b.Origin}
}

type rhsRule struct {
	top     *rhsRule         // The top-level rule this rule is nested under. Nil if this is a top-level rule.
	pos     int              // The next position to be allocated. Populated only for top-level rules.
	names   map[string][]int // name -> position. Contains the names visible to the command of this rule.
	argRefs []syntax.ArgRef  // The argument references visible to the command of this rule.
}

// maxPos returns the next position to be allocated w.r.t. the top-level rule.
func (r *rhsRule) maxPos() int {
	if r.isTopLevel() {
		return r.pos
	}
	return r.top.pos
}

func (r *rhsRule) incPos() {
	if r.isTopLevel() {
		r.pos++
	} else {
		r.top.pos++
	}
}

func (r *rhsRule) isTopLevel() bool {
	return r.top == nil
}

func (c *syntaxLoader) pushRule(topLevel bool) {
	var rule *rhsRule
	if topLevel {
		rule = &rhsRule{
			pos:   1,
			names: make(map[string][]int),
		}
	} else {
		p := c.ruleStack[len(c.ruleStack)-1]
		var top *rhsRule
		if p.isTopLevel() {
			top = p
		} else {
			top = p.top
		}
		rule = &rhsRule{
			top:   top,
			names: make(map[string][]int),
		}
	}
	c.ruleStack = append(c.ruleStack, rule)
}

func (c *syntaxLoader) currentRule() *rhsRule {
	return c.ruleStack[len(c.ruleStack)-1]
}

func (c *syntaxLoader) popRule() {
	rule := c.ruleStack[len(c.ruleStack)-1]
	c.ruleStack = c.ruleStack[:len(c.ruleStack)-1]

	if rule.isTopLevel() {
		return
	}

	// This is a nested rule. Add the names and arg refs to the parent rule so that they are
	// accessible to the command of the parent rule.
	//
	// For example, if we have:
	//
	// start: a ( b {cmd1} | c {cmd2} ) {cmd3}
	//
	// both "b" and "c" should be accessible by cmd3 as well.
	p := c.ruleStack[len(c.ruleStack)-1]
	if p.top != nil {
		// The `names` field of a top-level rule is already populated by pushName().
		for name, pos := range rule.names {
			p.names[name] = pos
		}
	}

	p.argRefs = append(p.argRefs, rule.argRefs...)
}
