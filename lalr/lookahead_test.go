package lalr

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestLookahead(t *testing.T) {
	var tests = []struct {
		input [][]int // the last int in each row is the outcome
		want  string
	}{
		{[][]int{
			{1, 7},
			{2, 8},
		}, "ERR: ambiguous order"},
		{[][]int{
			{1, 2, 7},
			{2, 1, 8},
		}, "ERR: inconsistent order"},
		{[][]int{
			{1, 7},
			{-1, 8},
		}, "1 -> 7, default -> 8"},
		{[][]int{
			{-1, 8},
			{1, 7},
		}, "1 -> 7, default -> 8"},
		{[][]int{
			{1, 7},
			{1, -2, 8},
		}, "ERR: cannot decide on the next lookahead"},
		{[][]int{
			{1, -2, 7},
			{1, -2, 8},
		}, "ERR: cannot decide on the next lookahead"},
		{[][]int{
			{1, 2, 7},
			{1, -2, 8},
		}, "2 -> 7, default -> 8"},
		{[][]int{
			{1, 2, 7},
			{-2, 8},
		}, "2 -> 7, default -> 8"},
		{[][]int{
			{6, 1, 2, 3, 7},
			{6, 1, 2, -3, 8},
			{6, -1, 2, 9},
			{6, -1, -2, 10},
		}, "!2 -> 10, !1 -> 9, 3 -> 7, default -> 8"},
		{[][]int{
			{6, 1, 2, 3, 7},
			{-6, 1, 2, -3, 8},
			{-6, -1, 2, 9},
			{6, -1, -2, 10},
		}, "!2 -> 10, 6 -> 7, 1 -> 8, default -> 9"},
		{[][]int{
			{1, -2, 8, 7},
			{1, -2, -8, 8},
		}, "8 -> 7, default -> 8"},
		{[][]int{
			{1, -2, 8, 7},
			{1, -2, -9, 8},
		}, "ERR: ambiguous order"},
	}

	for _, tc := range tests {
		var lookaheads []Lookahead
		for _, la := range tc.input {
			var preds []Predicate
			for _, p := range la[:len(la)-1] {
				var negated bool
				if p < 0 {
					p = -p
					negated = true
				}
				preds = append(preds, Predicate{Input: int32(p), Negated: negated})
			}
			lookaheads = append(lookaheads, Lookahead{Predicates: preds, Nonterminal: Sym(la[len(la)-1])})
		}
		rule, err := newLookaheadRule(lookaheads)
		if err != nil {
			if got := "ERR: " + err.Error(); got != tc.want {
				t.Errorf("newLookaheadRule(%v) failed with %v, want %v", tc.input, got, tc.want)
			}
			continue
		}
		if got := ruleString(rule); got != tc.want {
			t.Errorf("newLookaheadRule(%v) = %s, want %s", tc.input, got, tc.want)
		}
	}
}

func ruleString(rule LookaheadRule) string {
	var b strings.Builder
	for _, c := range rule.Cases {
		if c.Negated {
			b.WriteString("!")
		}
		fmt.Fprintf(&b, "%d -> %d, ", c.Input, c.Target)
	}
	fmt.Fprintf(&b, "default -> %d", rule.DefaultTarget)
	return b.String()
}

func TestNestedLookaheads(t *testing.T) {
	tests := []struct {
		input string
		opts  Options
		want  string
	}{
		{"S -> Xab; S -> Yac", Options{}, "S never ends"},
		{"S -> aXab; S -> aYac", Options{}, "S needs S after a"},

		// S needs its own result after one of the results of N.
		{"S -> UXab; S -> UYac; S -> Vad; N -> aa", Options{}, "S never ends"},
		{"S -> VXab; S -> VYac; S -> Uad; N -> aa", Options{}, "S never ends"},
		{"S -> UAXab; S -> UAYac; S -> VAad; N -> aa; A -> BB; B ->", Options{}, "S never ends"},
		{"S -> VAXab; S -> VAYac; S -> UAad; N -> aa; A -> BB; B ->", Options{}, "S never ends"},

		// S needs N before an 'a', and N needs S before a 'b'. Default reductions ignore the token.
		{"S -> Uab; S -> Vac; N -> Xbc; N -> Yba", Options{}, "S needs N, N needs S"},
		{"S -> Uab; S -> Vac; N -> Xbc; N -> Yba", Options{Optimize: true}, "S needs N, N needs S"},
		{"S -> Uab; S -> Vac; N -> Xbc; N -> Yba", Options{DefaultReduce: true}, "S needs N, N needs S"},
		{"S -> Uab; S -> Vac; N -> Xbc; N -> Yba", Options{Optimize: true, DefaultReduce: true}, "S never ends, N never ends"},
		{"S -> Uab; S -> Vac; N -> cXbc; N -> cYba", Options{Optimize: true, DefaultReduce: true}, "S needs N, N needs S after c"},

		// The token after 'a' tells whether to reduce A or B.
		{"S -> AXab; S -> AYac; S -> Bad; A -> ; B ->", Options{Lookahead: 2}, "S never ends"},
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			input := tc.input
			for _, name := range []string{"X", "Y", "U", "V"} {
				if strings.Contains(input, name) {
					input += "; " + name + " ->"
				}
			}
			g, err := parseGrammar(input)
			if err != nil {
				t.Fatalf("parseGrammar() failed with %v", err)
			}
			for _, la := range []struct {
				name string
				pred Predicate
			}{
				{"X", Predicate{Input: 0}},                // (?= S)
				{"Y", Predicate{Input: 0, Negated: true}}, // (?= !S)
				{"U", Predicate{Input: 1}},                // (?= N)
				{"V", Predicate{Input: 1, Negated: true}}, // (?= !N)
			} {
				if nt := slices.Index(g.Symbols, la.name); nt != -1 {
					// Note: "Origin" is optional.
					g.Lookaheads = append(g.Lookaheads, Lookahead{Nonterminal: Sym(nt), Predicates: []Predicate{la.pred}})
				}
			}
			tables, err := Compile(g, tc.opts)
			if err != nil {
				t.Fatalf("Compile() failed with %v", err)
			}
			var got []string
			for _, la := range tables.NestedLookaheads {
				s := g.Symbols[la.Nonterminal]
				if la.Endless {
					got = append(got, s+" never ends")
					continue
				}
				s += " needs " + g.Symbols[la.Nested]
				if len(la.Stack) > 0 {
					s += " after"
				}
				for _, sym := range la.Stack {
					s += " " + g.Symbols[sym]
				}
				got = append(got, s)
			}
			if got := strings.Join(got, ", "); got != tc.want {
				t.Errorf("got: %v, want: %v", got, tc.want)
			}
		})
	}
}
