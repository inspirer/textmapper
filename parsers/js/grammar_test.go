package js_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/compiler"
	"github.com/inspirer/textmapper/lalr"
	"github.com/inspirer/textmapper/parsers/js"
	"github.com/inspirer/textmapper/parsers/parsertest"
)

// TestNoEmptyNodes checks that every node covers at least one token. An empty node has no text
// of its own, so its position depends on the whitespace and comments around it. The file and
// inserted semicolons are the exceptions.
func TestNoEmptyNodes(t *testing.T) {
	content, err := os.ReadFile("js.tm")
	if err != nil {
		t.Fatal(err)
	}
	g, err := compiler.Compile(t.Context(), "js.tm", string(content), compiler.Params{})
	if err != nil {
		t.Fatal(err)
	}
	p := g.Parser

	nullable := make([]bool, len(g.Syms))
	allNullable := func(rhs []lalr.Sym) bool {
		for _, sym := range rhs {
			if !sym.IsStateMarker() && !nullable[sym] {
				return false
			}
		}
		return true
	}
	for changed := true; changed; {
		changed = false
		for _, r := range p.Rules {
			if !nullable[r.LHS] && allNullable(r.RHS) {
				nullable[r.LHS] = true
				changed = true
			}
		}
	}

	seen := make(map[string]bool)
	report := func(r *lalr.Rule, typ int) {
		name := p.Types.RangeTypes[typ].Name
		key := name + " in " + g.Syms[r.LHS].Name
		if name == "File" || seen[key] {
			return
		}
		seen[key] = true
		var rhs []string
		for _, sym := range r.RHS {
			if !sym.IsStateMarker() {
				rhs = append(rhs, g.Syms[sym].Name)
			}
		}
		t.Errorf("%v can be empty: %v : %v", name, g.Syms[r.LHS].Name, strings.Join(rhs, " "))
	}
	for _, r := range p.Rules {
		if r.Type >= 0 && allNullable(r.RHS) {
			report(&r.Rule, r.Type)
		}
		if r.Action == 0 {
			continue
		}
		// Note: report ranges index symbol references, without state markers.
		var refs []lalr.Sym
		for _, sym := range r.RHS {
			if !sym.IsStateMarker() {
				refs = append(refs, sym)
			}
		}
		for _, rng := range p.Actions[r.Action].Report {
			if allNullable(refs[rng.Start:rng.End]) {
				report(&r.Rule, rng.Type)
			}
		}
	}
}

// TestPostOrder checks that the parser reports every node after the nodes inside it, so that a
// listener can build the tree bottom-up, on all inputs of TestParser. Siblings can come out of
// order: a node of an inline group, as in "('defer' -> ImportPhase)", is reported together with
// its parent, after the siblings that follow it. The tree builder in package ast inserts such
// nodes at their place.
func TestPostOrder(t *testing.T) {
	type node struct {
		t          js.NodeType
		start, end int
	}
	var s js.TokenStream
	var p js.Parser
	ctx := context.Background()
	seen := make(map[string]bool)
	for _, tc := range parseTests {
		for _, input := range tc.inputs {
			src := parsertest.New(t, tc.nt.String(), input).Source()
			var nodes []node
			listener := func(nt js.NodeType, offset, endoffset int) {
				switch nt {
				case js.InsertedSemicolon, js.MultiLineComment, js.SingleLineComment, js.InvalidToken:
					return // tokens
				}
				nodes = append(nodes, node{nt, offset, endoffset})
			}
			s.Init(src, listener)
			s.SetDialect(tc.dialect)
			p.Init(func(js.SyntaxError) bool { return true }, listener)
			switch {
			case strings.Contains(input, "/*astype*/"):
				p.ParseTypeSnippet(ctx, &s)
			case strings.Contains(input, "/*asexpr*/"):
				p.ParseExpressionSnippet(ctx, &s)
			case strings.Contains(input, "/*asscript*/"):
				p.ParseScript(ctx, &s)
			default:
				p.ParseModule(ctx, &s)
			}
			// A node reported after another one cannot lie strictly inside it.
			for j, b := range nodes {
				for _, a := range nodes[:j] {
					inside := a.start <= b.start && b.end <= a.end && (a.start != b.start || a.end != b.end)
					if !inside || b.start == b.end {
						continue
					}
					key := b.t.String() + " after " + a.t.String()
					if !seen[key] {
						seen[key] = true
						t.Errorf("%v %q is reported after %v %q in %q", b.t, src[b.start:b.end], a.t, src[a.start:a.end], src)
					}
					break
				}
			}
		}
	}
}
