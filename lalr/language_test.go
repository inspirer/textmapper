package lalr

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// TestLanguage checks random grammars: if there are no conflicts, the parser has to accept exactly
// the inputs that can be derived from S. Without EOI, it has to stop after the first such prefix.
func TestLanguage(t *testing.T) {
	const maxLen = 5
	inputs := []string{""}
	for i := 0; len(inputs[i]) < maxLen; i++ {
		inputs = append(inputs, inputs[i]+"a", inputs[i]+"b", inputs[i]+"c")
	}

	var lookahead int
	tested := make(map[bool]int)
	r := rand.New(rand.NewSource(1))
	for range 20_000 {
		input := randomGrammar(r)
		if r.Intn(4) == 0 {
			input = randomSuffixes(r)
		}
		g, err := parseGrammar(input)
		if err != nil {
			t.Fatalf("parseGrammar(%v) failed with %v", input, err)
		}
		valid := sentences(g, maxLen)
		if valid == nil {
			continue
		}
		terminals := strings.Join(g.Symbols[1:g.Terminals], "")
		for _, eoi := range []bool{true, false} {
			g.Inputs[0].Eoi = eoi
			opts := Options{Lookahead: 1 + r.Intn(3)}
			tables, err := Compile(g, opts)
			if err != nil {
				continue // has conflicts
			}
			tested[eoi]++
			if tables.UsedLADepth > 1 {
				lookahead++
			}
			for _, in := range inputs {
				if strings.Trim(in, terminals) != "" {
					continue // some tokens are not in the grammar
				}
				want := -1
				for i := range len(in) + 1 {
					if valid[in[:i]] && (i == len(in) || !eoi) {
						want = i
						break
					}
				}
				got, err := parse(g, tables, in)
				if got != want || err != nil {
					t.Errorf("%v (eoi = %v, %+v): parse(%q) = %v, %v, want: %v", input, eoi, opts, in, got, err, want)
					break
				}
			}
		}
	}
	if tested[true] < 1000 || tested[false] < 500 || lookahead < 500 {
		t.Errorf("not enough grammars without conflicts: %v, %v of them need more lookahead", tested, lookahead)
	}
}

// randomGrammar returns a small grammar in the format of parseGrammar.
func randomGrammar(r *rand.Rand) string {
	nonterms := "SABC"[:2+r.Intn(3)]
	symbols := "abc" + nonterms
	var rules []string
	for _, nt := range nonterms {
		for range 1 + r.Intn(3) {
			var rhs strings.Builder
			for range r.Intn(4) {
				rhs.WriteByte(symbols[r.Intn(len(symbols))])
			}
			rules = append(rules, strings.TrimSpace(fmt.Sprintf("%c -> %v", nt, rhs.String())))
		}
	}
	return strings.Join(rules, "; ")
}

// randomSuffixes returns a grammar that often needs more than one token of lookahead: A and B are the
// same, and the difference is in what follows them.
func randomSuffixes(r *rand.Rand) string {
	rules := []string{"S -> C", "S -> D", "C -> A", "D -> B", "A -> c", "B -> c"}
	for i := range 4 {
		for range r.Intn(3) {
			rules[i] += string("aaabbbCD"[r.Intn(8)])
		}
	}
	return strings.Join(rules, "; ")
}

// sentences returns all inputs of up to maxLen terminals that can be derived from S, or nil if some
// nonterminal cannot produce any.
func sentences(g *Grammar, maxLen int) map[string]bool {
	sets := make([]map[string]bool, len(g.Symbols))
	for i, name := range g.Symbols {
		sets[i] = make(map[string]bool)
		if i < g.Terminals {
			sets[i][name] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, rule := range g.Rules {
			list := []string{""}
			for _, sym := range rule.RHS {
				var next []string
				for _, prefix := range list {
					for s := range sets[sym] {
						if len(prefix)+len(s) <= maxLen {
							next = append(next, prefix+s)
						}
					}
				}
				slices.Sort(next)
				list = slices.Compact(next)
			}
			for _, s := range list {
				if !sets[rule.LHS][s] {
					sets[rule.LHS][s] = true
					changed = true
				}
			}
		}
	}
	for _, set := range sets {
		if len(set) == 0 {
			return nil
		}
	}
	return sets[g.Inputs[0].Nonterminal]
}

// parse runs a parser for the first input symbol and returns the number of tokens in the parsed
// part of the input, or -1 for a syntax error.
func parse(g *Grammar, t *Tables, input string) (int, error) {
	var pos int
	next := func(i int) int { // returns one of the tokens that have not been shifted yet
		if pos+i < len(input) {
			return slices.Index(g.Symbols, input[pos+i:pos+i+1])
		}
		return int(EOI)
	}
	stack := []int{0}
	for range 1000 {
		state := stack[len(stack)-1]
		if state == t.FinalStates[0] {
			return min(pos, len(input)), nil
		}
		action := t.Action[state]
		for i := 0; action < -2; i++ {
			offset, term := -3-action, next(i)
			for t.Lalr[offset] >= 0 && t.Lalr[offset] != term {
				offset += 2
			}
			action = t.Lalr[offset+1]
		}
		symbol := next(0)
		switch {
		case action >= 0:
			stack = stack[:len(stack)-t.RuleLen[action]]
			symbol = t.RuleSymbol[action]
		case action == -1 && t.gotoState(state, symbol) >= 0:
			pos++
		default:
			return -1, nil
		}
		stack = append(stack, t.gotoState(stack[len(stack)-1], symbol))
	}
	return -1, fmt.Errorf("the parser does not stop")
}
