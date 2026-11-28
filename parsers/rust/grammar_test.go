package rust_test

import (
	"os"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/compiler"
	"github.com/inspirer/textmapper/lalr"
)

// TestNoEmptyProductions checks that no nonterminal except the file can match an empty sequence
// of tokens, and that every node covers at least one token. Empty rules make an LALR(1) parser
// decide on a reduction before it sees any of their tokens, and an empty node has no text of its
// own, so its position depends on the whitespace and comments around it.
func TestNoEmptyProductions(t *testing.T) {
	content, err := os.ReadFile("rust.tm")
	if err != nil {
		t.Fatal(err)
	}
	g, err := compiler.Compile(t.Context(), "rust.tm", string(content), compiler.Params{})
	if err != nil {
		t.Fatal(err)
	}
	p := g.Parser

	// Syntactic lookaheads are empty by design.
	lookahead := make(map[lalr.Sym]bool)
	for _, la := range p.Tables.Lookaheads {
		lookahead[la.DefaultTarget] = true
		for _, c := range la.Cases {
			lookahead[c.Target] = true
		}
	}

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
	for sym, ok := range nullable {
		name := g.Syms[sym].Name
		if ok && !lookahead[lalr.Sym(sym)] && name != "SourceFile" {
			t.Errorf("%v can match an empty sequence of tokens", name)
		}
	}

	seen := make(map[string]bool)
	report := func(r *lalr.Rule, typ int) {
		name := p.Types.RangeTypes[typ].Name
		key := name + " in " + g.Syms[r.LHS].Name
		if name == "SourceFile" || seen[key] {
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
		for _, rng := range p.Actions[r.Action].Report {
			if allNullable(r.RHS[rng.Start:rng.End]) {
				report(&r.Rule, rng.Type)
			}
		}
	}
}
