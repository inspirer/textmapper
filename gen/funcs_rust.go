package gen

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/inspirer/textmapper/grammar"
	"github.com/inspirer/textmapper/status"
)

func init() {
	for name, f := range map[string]any{
		"rust_str":                    rustString,
		"snake_case":                  snakeCase,
		"screaming_snake":             screamingSnake,
		"rust_has_values":             rustHasValues,
		"rust_value_types":            rustValueTypes,
		"rust_value_index":            rustValueIndex,
		"rust_typed_tokens":           rustTypedTokens,
		"rust_reported_tokens":        rustReportedTokens,
		"rust_struct_generics":        rustStructGenerics,
		"rust_listener":               rustListener,
		"rust_generics":               rustGenerics,
		"rust_param_name":             rustParamName,
		"rust_reduce_dispatch":        rustReduceDispatch,
		"rust_needs_move":             rustNeedsMove,
		"rust_action_func":            rustActionFunc,
		"rust_parser_action":          rustParserAction,
		"rust_list":                   newRustList,
		"rust_int_table":              rustIntTable,
		"rust_rune_ranges":            rustRuneRanges,
		"rust_statements":             rustStatements,
		"rust_keyword_match":          rustKeywordMatch,
		"rust_flags":                  rustFlags,
		"rust_node_flags":             rustNodeFlags,
		"rust_node_bits":              rustNodeBits,
		"rust_cast":                   rustCast,
		"rust_apply_rule_cases":       rustApplyRuleCases,
		"rust_rule_case":              rustRuleCase,
		"rust_apply_rule_usage":       rustApplyRuleUsage,
		"rust_lexer_sets_space":       func(g *grammar.Grammar) bool { s, _ := rustLexerSetsSpace(g); return s },
		"rust_lexer_overwrites_space": func(g *grammar.Grammar) bool { _, o := rustLexerSetsSpace(g); return o },
		"rust_if":                     rustIf,
		"rust_spaces":                 func(n int) string { return strings.Repeat(" ", n) },
		"rust_has_action_code":        rustHasActionCode,
		"rust_stack_end":              rustStackEnd,
		"rust_tuple":                  func(vals ...any) []any { return vals },
		// Replaced per file in Generate.
		"rust_indent_template": func(int, string, any) (string, error) { return "", nil },
	} {
		funcMap[name] = f
	}
}

// rustString returns a Rust string literal for s.
func rustString(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		case 0:
			sb.WriteString(`\0`)
		default:
			if r < 0x20 || r == 0x7f || !unicode.IsPrint(r) && r != ' ' {
				fmt.Fprintf(&sb, `\u{%x}`, r)
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// rustByteString returns a Rust byte string literal for s.
func rustByteString(s string) string {
	var sb strings.Builder
	sb.WriteString(`b"`)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			sb.WriteByte('\\')
			sb.WriteByte(c)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&sb, `\x%02x`, c)
		default:
			sb.WriteByte(c)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// snakeCase converts an identifier into snake_case, keeping acronyms together:
// "JSONText" becomes "json_text", "StartOfMacroRules" becomes "start_of_macro_rules".
// Characters that cannot appear in identifiers become underscores.
func snakeCase(s string) string {
	runes := []rune(s)
	var sb strings.Builder
	underscore := func() {
		if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "_") {
			sb.WriteByte('_')
		}
	}
	for i, r := range runes {
		switch {
		case unicode.IsUpper(r):
			if i > 0 {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) || unicode.IsUpper(prev) && nextLower {
					underscore()
				}
			}
			sb.WriteRune(unicode.ToLower(r))
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(r)
		default:
			underscore()
		}
	}
	return strings.Trim(sb.String(), "_")
}

// screamingSnake converts an identifier into SCREAMING_SNAKE_CASE.
func screamingSnake(s string) string {
	return strings.ToUpper(snakeCase(s))
}

// rustValueTypes returns the distinct types of semantic values (of nonterminals, then of
// terminals) in a stable order. The generated StackValue enum has one variant per type.
func rustValueTypes(g *grammar.Grammar) []string {
	var ret []string
	seen := make(map[string]bool)
	add := func(t string) {
		if t != "" && !seen[t] {
			seen[t] = true
			ret = append(ret, t)
		}
	}
	if g.Parser != nil {
		for _, nt := range g.Parser.Nonterms {
			add(nt.Type)
		}
	}
	for _, sym := range g.Syms[:g.NumTokens] {
		add(sym.Type)
	}
	return ret
}

func rustHasValues(g *grammar.Grammar) bool {
	return len(rustValueTypes(g)) > 0
}

// rustValueIndex returns the index of the StackValue variant holding values of type t.
func rustValueIndex(g *grammar.Grammar, t string) (int, error) {
	for i, vt := range rustValueTypes(g) {
		if vt == t {
			return i, nil
		}
	}
	return 0, fmt.Errorf("%q is not a type of semantic values", t)
}

// rustTypedTokens returns the terminals that carry semantic values.
func rustTypedTokens(g *grammar.Grammar) []grammar.Symbol {
	var ret []grammar.Symbol
	for _, sym := range g.Syms[:g.NumTokens] {
		if sym.Type != "" {
			ret = append(ret, sym)
		}
	}
	return ret
}

// rustReportedTokens returns, for every terminal, whether the token stream reports it to the
// listener when it gets shifted.
func rustReportedTokens(g *grammar.Grammar) []bool {
	ret := make([]bool, g.NumTokens)
	for _, sym := range g.ReportTokens(false) {
		ret[sym.Index] = true
	}
	return ret
}

// rustParserLifetime reports whether the generated Parser has the lifetime parameter 'a, which
// is the lifetime of the input. Semantic values can borrow from the input for 'a, and so can
// parse parameters that mention 'a.
func rustParserLifetime(g *grammar.Grammar) bool {
	if rustHasValues(g) {
		return true
	}
	for _, l := range rustLifetimes(g.Options.ParseParams) {
		if l == "'a" {
			return true
		}
	}
	return false
}

// rustLifetimes returns the named lifetimes that appear in the given declarations, in the order
// of their first appearance ('static and '_ are not named lifetimes).
func rustLifetimes(decls []string) []string {
	var ret []string
	seen := map[string]bool{"'static": true, "'_": true}
	for _, decl := range decls {
		for i := 0; i < len(decl); i++ {
			if decl[i] != '\'' {
				continue
			}
			j := i + 1
			for j < len(decl) && (decl[j] == '_' || decl[j] >= 'a' && decl[j] <= 'z' || decl[j] >= 'A' && decl[j] <= 'Z' || j > i+1 && decl[j] >= '0' && decl[j] <= '9') {
				j++
			}
			if j < len(decl) && decl[j] == '\'' {
				// A character literal.
				i = j
				continue
			}
			if l := decl[i:j]; j > i+1 && !seen[l] {
				seen[l] = true
				ret = append(ret, l)
			}
			i = j - 1
		}
	}
	return ret
}

// rustStructGenerics returns the generic parameters of the Parser struct: the input lifetime 'a
// (if needed) followed by the other lifetimes of the parse parameters.
func rustStructGenerics(g *grammar.Grammar) string {
	var params []string
	if rustParserLifetime(g) {
		params = append(params, "'a")
	}
	for _, l := range rustLifetimes(g.Options.ParseParams) {
		if l != "'a" {
			params = append(params, l)
		}
	}
	if len(params) == 0 {
		return ""
	}
	return "<" + strings.Join(params, ", ") + ">"
}

// rustListener reports whether the parsing methods take a listener (for nodes or for syntax
// errors).
func rustListener(g *grammar.Grammar) bool {
	if g.Parser.IsRecovering {
		return true
	}
	return g.Parser.Types != nil && (len(g.Parser.Types.RangeTypes) > 0 || len(g.Parser.MappedTokens) > 0)
}

// rustGenerics returns the generic parameters of a Parser method that takes a lexer (with the
// input lifetime) and/or a listener.
func rustGenerics(g *grammar.Grammar, lexer, listener bool) string {
	var params []string
	if lexer && !rustParserLifetime(g) {
		params = append(params, "'a")
	}
	if listener && rustListener(g) {
		params = append(params, "L: Listener")
	}
	if len(params) == 0 {
		return ""
	}
	return "<" + strings.Join(params, ", ") + ">"
}

// rustParamName returns the name of a parse parameter declared as "name: Type".
func rustParamName(param string) string {
	if i := strings.IndexByte(param, ':'); i >= 0 {
		return strings.TrimSpace(param[:i])
	}
	return lastID(param)
}

// rustReduceDispatch is ReduceDispatch for parsers with semantic values, which have to move the
// values around on every reduction.
func rustReduceDispatch(g *grammar.Grammar) string {
	if rustHasValues(g) {
		return "always"
	}
	return g.ReduceDispatch()
}

// rustNeedsMove reports whether a rule without a semantic action passes the value of its first
// symbol to its left-hand side.
func rustNeedsMove(g *grammar.Grammar, r grammar.Rule) bool {
	act := g.Parser.Actions[r.Action]
	if act.Code != "" || len(act.Report) > 0 || g.Syms[r.LHS].Type == "" {
		return false
	}
	return needsCast(g, r) == nil && needsInit(g, r) == ""
}

// rustNodeFlags reports whether the listener receives node flags: flags can be set on rules and
// on mapped tokens.
func rustNodeFlags(g *grammar.Grammar) bool {
	return len(g.Parser.UsedFlags) > 0 || len(g.Lexer.UsedFlags) > 0
}

// rustFlags returns a constant expression for a set of node flags.
func rustFlags(flags []string) string {
	switch len(flags) {
	case 0:
		return "NodeFlags(0)"
	case 1:
		return "NodeFlags::" + flags[0]
	}
	var parts []string
	for _, f := range flags {
		parts = append(parts, "NodeFlags::"+f+".0")
	}
	return "NodeFlags(" + strings.Join(parts, " | ") + ")"
}

// rustApplyRuleCases returns the number of cases of apply_rule for individual rules: rules with
// semantic actions, extra nodes, trailing whitespace fixes or value conversions, and lookahead
// rules.
func rustApplyRuleCases(g *grammar.Grammar) int {
	ret := len(g.Parser.Tables.Lookaheads)
	for _, r := range g.Parser.Rules {
		if rustRuleCase(g, *r) {
			ret++
		}
	}
	return ret
}

// rustApplyRuleUses tells which parameters of apply_rule (and the stack size n) its cases use.
type rustApplyRuleUses struct {
	N, Ln, Stack, Lexer, Listener bool
}

func rustApplyRuleUsage(g *grammar.Grammar) rustApplyRuleUses {
	ret := rustApplyRuleUses{
		Lexer:    len(g.Parser.Tables.Lookaheads) > 0,
		Listener: g.Parser.Types != nil,
	}
	for _, r := range g.Parser.Rules {
		if !rustRuleCase(g, *r) {
			continue
		}
		act := g.Parser.Actions[r.Action]
		ret.Stack = true
		if act.Code == "" || len(act.Report) > 0 || g.Options.FixWhitespace && !g.Options.TokenStream && g.HasTrailingNulls(*r) {
			ret.N = true
		}
		if act.Code == "" && (needsCast(g, *r) != nil || rustNeedsMove(g, *r)) {
			ret.Ln = true
		}
	}
	return ret
}

// rustRuleCase reports whether apply_rule has a case for a rule.
func rustRuleCase(g *grammar.Grammar, r grammar.Rule) bool {
	return g.NeedsApplyRule(&r) || g.Syms[r.LHS].Type != "" && (needsCast(g, r) != nil || needsInit(g, r) != "" || rustNeedsMove(g, r))
}

// rustLexerSetsSpace reports whether lexer actions can change the space variable, and whether some
// of them overwrite its value (when code in a space rule sets it again).
func rustLexerSetsSpace(g *grammar.Grammar) (sets, overwrites bool) {
	for _, a := range g.Lexer.Actions {
		sets = sets || a.Space || a.Code != ""
		overwrites = overwrites || a.Space && a.Code != ""
	}
	return sets, overwrites
}

// rustCast returns a cast between signed integer types of the given sizes, or nothing if the
// types are the same.
func rustCast(from, to int) string {
	if from == to {
		return ""
	}
	return fmt.Sprintf(" as i%v", to)
}

// rustHasActionCode reports whether any rule of the grammar has a semantic action with code.
func rustHasActionCode(g *grammar.Grammar) bool {
	for _, r := range g.Parser.Rules {
		if g.Parser.Actions[r.Action].Code != "" {
			return true
		}
	}
	return false
}

// rustNodeBits returns a constant expression of the given integer type for a node type with
// flags (in the upper 16 bits), as an element of a table indented by 4 spaces.
func rustNodeBits(nodeType string, flags []string, typ string) string {
	ret := fmt.Sprintf("NodeType::%v as %v", nodeType, typ)
	if len(flags) == 0 {
		return ret
	}
	bits := fmt.Sprintf("((%v.0 as %v) << 16)", rustFlags(flags), typ)
	if 4+len(ret)+len(bits)+4 > rustMaxWidth {
		// rustfmt breaks the expression (followed by a comma) before the operator.
		return ret + "\n        | " + bits
	}
	return ret + " | " + bits
}

// rustStackEnd returns the end of a slice of the parsing stack that ends k symbols before its top.
func rustStackEnd(k int) string {
	if k == 0 {
		return "n"
	}
	return fmt.Sprintf("n - %v", k)
}

// rustActionFunc returns the name of the method implementing a semantic action. It encodes the
// nonterminal and the location of the action in the grammar to make stack traces readable.
func rustActionFunc(idx int, act *grammar.SemanticAction) string {
	r := act.Origin.SourceRange()
	return fmt.Sprintf("action%v_%v_line%v", idx, snakeCase(act.NtName), r.Line)
}

// rustParserAction translates a semantic action into the body of a Parser method with the
// following signature:
//
//	fn actionN(&mut self, lhs: &mut StackEntry<'a>, stack: &mut [StackEntry<'a>]) -> Result<(), Error>
//
// References follow the C++ conventions: $$ is the value of the left-hand side, $1 (or $name) the
// value of a right-hand side symbol (1-based), @$ and @1 their locations. References to symbols
// that are optional in the original rule produce Option values.
//
// The values referenced by the final action of a rule are moved out of the stack into local
// variables, so the action owns them. Mid-rule actions run while the symbols are still needed
// by the rest of the rule, so they get shared references.
func rustParserAction(code string, args *grammar.ActionVars, origin status.SourceNode, g *grammar.Grammar) (ret string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("crashed with %v in %q with %v", r, code, args)
		}
	}()

	opts := g.Options
	midRule := args.Delta < 0
	type local struct {
		typ      string
		variant  int
		offset   int // from the top of the stack
		optional bool
	}
	locals := make(map[int]*local) // by index in the expanded rule
	var body strings.Builder
	s := code
	for len(s) > 0 {
		next := strings.IndexAny(s, "@$")
		if next == -1 {
			body.WriteString(s)
			break
		}
		ch := s[next]
		body.WriteString(s[:next])
		s = s[next+1:]
		if len(s) == 0 {
			body.WriteByte(ch)
			break
		}

		// $$ and @$
		if s[0] == '$' {
			s = s[1:]
			if ch == '@' {
				body.WriteString("lhs.sym.location")
				continue
			}
			if args.LHSType == "" {
				return "", status.Errorf(origin, "$$ cannot be used inside a nonterminal semantic action without a type")
			}
			body.WriteString("_lhs")
			continue
		}

		// RHS symbol references, e.g. $1, @a. Other uses of $ and @ (such as bindings in patterns
		// or macro variables) are copied as is.
		var d int
		r, w := utf8.DecodeRuneInString(s)
		for unicode.IsDigit(r) || unicode.IsLetter(r) || r == '_' {
			d += w
			r, w = utf8.DecodeRuneInString(s[d:])
		}
		if d == 0 {
			body.WriteByte(ch)
			continue
		}
		val := s[:d]
		s = s[d:]

		ref, err := args.ResolveOneBased(val, opts.MaxRuleSizeForOrdinalRef, string(ch)+val, origin)
		if err != nil {
			return "", err
		}
		index, endIndex, pos := ref.Index, ref.EndIndex, ref.Pos
		argType := args.Types[pos]
		isOptional := args.ArgRefs[pos].Optional
		if _, isAlias := args.CmdArgs.Names[val]; isAlias {
			isOptional = args.MayBeMissing[val]
		}

		// The symbol is present in the original rule but not in this expansion of it.
		if index == -1 {
			switch {
			case ch == '@':
				body.WriteString("None::<Location>")
			case argType == "":
				return "", status.Errorf(origin, "symbol %c%q does not have an associated type", ch, val)
			case midRule:
				fmt.Fprintf(&body, "None::<&%v>", argType)
			default:
				fmt.Fprintf(&body, "None::<%v>", argType)
			}
			continue
		}

		offset := args.SymRefCount - index
		if index != endIndex {
			if ch != '@' {
				return "", status.Errorf(origin, "value is not accessible for alias %q because it spans multiple symbols; use @%s for its location", val, val)
			}
			loc := fmt.Sprintf("Location::new(stack[n - %v].sym.location.begin, stack[n - %v].sym.location.end)", offset, args.SymRefCount-endIndex)
			if isOptional {
				loc = "Some(" + loc + ")"
			}
			body.WriteString(loc)
			continue
		}
		if ch == '@' {
			loc := fmt.Sprintf("stack[n - %v].sym.location", offset)
			if isOptional {
				loc = "Some(" + loc + ")"
			}
			body.WriteString(loc)
			continue
		}
		if argType == "" {
			return "", status.Errorf(origin, "%c%q does not have an associated type", ch, val)
		}
		variant, err := rustValueIndex(g, argType)
		if err != nil {
			return "", status.Errorf(origin, "%v", err)
		}
		if midRule {
			expr := fmt.Sprintf("stack[n - %v].value.as_v%v()", offset, variant)
			if isOptional {
				expr = "Some(" + expr + ")"
			}
			body.WriteString(expr)
			continue
		}
		l, ok := locals[index]
		if !ok {
			l = &local{typ: argType, variant: variant, offset: offset, optional: isOptional}
			locals[index] = l
		} else if l.optional != isOptional {
			return "", status.Errorf(origin, "%c%v refers to a symbol that is referenced as optional and as required in the same action; use one form", ch, val)
		}
		fmt.Fprintf(&body, "_%v", index+1)
	}

	var sb strings.Builder
	sb.WriteString("        let n = stack.len();\n")
	var indices []int
	for index := range locals {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		l := locals[index]
		take := fmt.Sprintf("stack[n - %v].value.take_v%v()", l.offset, l.variant)
		if l.optional {
			sb.WriteString(rustLet(8, fmt.Sprintf("let mut _%v: Option<%v>", index+1, l.typ), "Some("+take+")"))
		} else {
			sb.WriteString(rustLet(8, fmt.Sprintf("let mut _%v: %v", index+1, l.typ), take))
		}
		sb.WriteString("\n")
	}
	var lhsVariant int
	if args.LHSType != "" {
		lhsVariant, err = rustValueIndex(g, args.LHSType)
		if err != nil {
			return "", status.Errorf(origin, "%v", err)
		}
		sb.WriteString(rustLet(8, fmt.Sprintf("let mut _lhs: %v", args.LHSType), "Default::default()"))
		sb.WriteString("\n")
	}
	r := origin.SourceRange()
	fmt.Fprintf(&sb, "        // %v:%v\n", filepath.Base(r.Filename), r.Line)
	sb.WriteString("        ")
	sb.WriteString(rustBlock(body.String(), 8))
	sb.WriteString("\n")
	if args.LHSType != "" {
		fmt.Fprintf(&sb, "        lhs.value = StackValue::V%v(_lhs);\n", lhsVariant)
	}
	return sb.String(), nil
}
