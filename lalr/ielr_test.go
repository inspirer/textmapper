package lalr

import (
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/util/container"
)

var ielrTests = []stateTest{
	// After ae, E is followed by a, and F by b. After be, it is the other way around. After ce, the
	// parser can use the same state as after ae.
	{`S -> aEa; S -> bEb; S -> aFb; S -> bFa; S -> cEc; S -> cF; E -> e; F -> e`, []string{
		`0: a -> 1; b -> 2; c -> 3; S -> 16;`,
		`1 (from 0, a): S: a _ E a; S: a _ F b; e -> 4; E -> 5; F -> 6;`,
		`2 (from 0, b): S: b _ E b; S: b _ F a; e -> 18; E -> 7; F -> 8;`,
		`3 (from 0, c): S: c _ E c; S: c _ F; e -> 4; E -> 9; F -> 10;`,
		`4 (from 1, e, LA): E: e _; F: e _; reduce E [a,c]; reduce F [EOI,b]; resolved: a->{E: e} c->{E: e} EOI->{F: e} b->{F: e};`,
		`5 (from 1, E): S: a E _ a; a -> 11;`,
		`6 (from 1, F): S: a F _ b; b -> 12;`,
		`7 (from 2, E): S: b E _ b; b -> 13;`,
		`8 (from 2, F): S: b F _ a; a -> 14;`,
		`9 (from 3, E): S: c E _ c; c -> 15;`,
		`10 (from 3, F): S: c F _;`,
		`11 (from 5, a): S: a E a _;`,
		`12 (from 6, b): S: a F b _;`,
		`13 (from 7, b): S: b E b _;`,
		`14 (from 8, a): S: b F a _;`,
		`15 (from 9, c): S: c E c _;`,
		`16 (from 0, S): EOI -> 17;`,
		`17 (from 16, EOI):`,
		`18 (from 2, e, LA): E: e _; F: e _; reduce E [b]; reduce F [a]; resolved: b->{E: e} a->{F: e};`,
	}},
	// After ba, the second a has to be shifted: the rule cannot be reduced there, although it wins
	// over the shift.
	{`S -> aAa; S -> bAb; A -> a %R a; A -> aa`, []string{
		`0: a -> 1; b -> 2; S -> 9;`,
		`1 (from 0, a): S: a _ A a; a -> 3; A -> 4;`,
		`2 (from 0, b): S: b _ A b; a -> 11; A -> 5;`,
		`3 (from 1, a, LA): A: a _; A: a _ a; a -> 6; reduce A [a]; resolved: a->{A: a};`,
		`4 (from 1, A): S: a A _ a; a -> 7;`,
		`5 (from 2, A): S: b A _ b; b -> 8;`,
		`6 (from 3, a): A: a a _;`,
		`7 (from 4, a): S: a A a _;`,
		`8 (from 5, b): S: b A b _;`,
		`9 (from 0, S): EOI -> 10;`,
		`10 (from 9, EOI):`,
		`11 (from 2, a, LA): A: a _; A: a _ a; a -> 6; reduce A [b]; resolved: a->shift b->{A: a};`,
	}},
	// Both copies have the same conflict on c, it is reported once.
	{`%L a; S -> aAa; S -> bAb; S -> aAc; S -> bAc; A -> a; A -> aa; A -> ac`, []string{
		`0: a -> 1; b -> 2; S -> 12;`,
		`1 (from 0, a): S: a _ A a; S: a _ A c; a -> 3; A -> 4;`,
		`2 (from 0, b): S: b _ A b; S: b _ A c; a -> 14; A -> 5;`,
		`3 (from 1, a, LA): A: a _; A: a _ a; A: a _ c; a -> 6; c -> 7; reduce A [a,c]; resolved: a->{A: a} c->shift;`,
		`4 (from 1, A): S: a A _ a; S: a A _ c; a -> 8; c -> 9;`,
		`5 (from 2, A): S: b A _ b; S: b A _ c; b -> 10; c -> 11;`,
		`6 (from 3, a): A: a a _;`,
		`7 (from 3, c): A: a c _;`,
		`8 (from 4, a): S: a A a _;`,
		`9 (from 4, c): S: a A c _;`,
		`10 (from 5, b): S: b A b _;`,
		`11 (from 5, c): S: b A c _;`,
		`12 (from 0, S): EOI -> 13;`,
		`13 (from 12, EOI):`,
		`14 (from 2, a, LA): A: a _; A: a _ a; A: a _ c; a -> 6; c -> 7; reduce A [b,c]; resolved: a->shift c->shift b->{A: a};`,

		`input:4:0: input: a a`,
		`shift/reduce conflict (next: c)`,
		`    A : a`,
		`        followed by: S: a A c _`,
		``,
		`input:0:0: conflicts: 1 shift/reduce and 0 reduce/reduce`,
	}},
}

func TestIELR(t *testing.T) {
	testStates(t, ielrTests, Options{IELR: true, Verbose: true})
}

func TestIELRMarkers(t *testing.T) {
	g, err := parseGrammar(`S -> aAa; S -> bAb; A -> a %R a; A -> aa`)
	if err != nil {
		t.Fatalf("parseGrammar failed with %v", err)
	}
	g.Markers = []string{"marker"}
	g.Rules[3].RHS = slices.Insert(g.Rules[3].RHS, 1, Marker(0)) // A -> a .marker a
	tables, err := Compile(g, Options{IELR: true})
	if err != nil {
		t.Fatalf("Compile failed with %v", err)
	}
	if got, want := tables.Markers[0].States, []int{3, 11}; !slices.Equal(got, want) {
		t.Errorf("marked states = %v, want: %v", got, want)
	}
}

func TestTooManyContexts(t *testing.T) {
	// Any subset of 17 tokens can be accepted after `e`, depending on the tokens before it.
	const nonterms, tokens = "SABCDGHIJKLMOPQRTU", "fghijklmnopqrstuv"
	input := "E -> e; F -> e; U -> E"
	for i, token := range tokens {
		curr, next := nonterms[i], nonterms[i+1]
		input += fmt.Sprintf("; %c -> a%c; %[1]c -> a%[2]c%c; %[1]c -> b%[2]c; U -> F%[3]c", curr, next, token)
	}
	g, err := parseGrammar(input)
	if err != nil {
		t.Fatalf("parseGrammar failed with %v", err)
	}
	_, err = Compile(g, Options{IELR: true})
	if want := "ielr = true needs more than 65536 copies of states"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Compile() = %v, want: %v", err, want)
	}
}

// TestCanonicalLR1 checks on random grammars that the parser takes the same actions as a canonical
// LR(1) parser and has conflicts on the same tokens, and that states are copied only when it is
// necessary.
func TestCanonicalLR1(t *testing.T) {
	inputs := []string{
		// After c, `a` is an error because of E in one context and because of F in another one. If
		// they are merged, it becomes a conflict.
		`%NA a; S -> aEa; S -> aFb; S -> bFa; S -> bE; S -> aG; S -> bG; E -> c %P a; F -> c %P a; G -> cab`,
		// The states after px and rx can be merged. The states after px and qx cannot, although the
		// states after pxz and qxz can.
		`S -> pAa; S -> pBb; S -> pC; S -> pDe; S -> qAb; S -> qBa; S -> qCc; S -> qDd; S -> rAa; S -> rBb; S -> rCd; S -> rDc; ` +
			`A -> xy; B -> xy; C -> xz; D -> xz`,
		// X always wins over the shift, but it has to compete with Y in one of the contexts.
		`S -> aAc; S -> aBb; S -> aC; S -> bAc; S -> bBc; S -> bC; A -> dX; B -> dY; C -> dc; X -> %R c; Y ->`,
		// The next token depends on the context: .greedy drops the longer rules of M and K.
		`S -> aMa; S -> bMb; M -> A^; M -> Aa; A -> a %R a; A -> aa`,
		`S -> aMa; S -> bMb; S -> aKb; S -> bKa; M -> E^; M -> Ea; M -> Eb; K -> F^; K -> Fa; K -> Fb; E -> e; F -> e`,
		// .greedy drops K, so A cannot be followed by x after a.
		`S -> aMt; S -> aKx; S -> bMx; M -> A^; K -> A; A -> d %R x; A -> dx`,
		// T is never empty because of .greedy, and `t` can follow A only at the end of M or K.
		`S -> aMt; S -> eMc; M -> A; M -> ATt; T -> B; T -> B^c; B ->; A -> d %R t; A -> dt`,
		`S -> aMt; S -> bKt; M -> AT; K -> A; T -> B; T -> B^c; B ->; A -> d %R t; A -> dt`,
	}
	r := rand.New(rand.NewSource(1))
	for range 10_000 {
		inputs = append(inputs, randomFeatures(r))
	}

	var grammars, copies int
	for _, input := range inputs {
		g, err := parseGrammar(input)
		if err != nil {
			t.Fatalf("parseGrammar(%v) failed with %v", input, err)
		}
		addLookaheads(g)

		lalr := compile(g, Options{})
		if final := lalr.out.FinalStates; len(final) > 1 && len(lalr.states[final[1]].core) > 0 {
			continue // the parser stops after N, and never sees the conflicts that come next
		}
		canonical := canonicalLR1(g)
		ielr := compile(g, Options{IELR: true})
		if diff := compareActions(canonical, ielr); diff != "" {
			t.Errorf("%v: %v", input, diff)
		}
		if want, got := conflicts(canonical), conflicts(ielr); !maps.Equal(want, got) {
			t.Errorf("%v: conflicts = %v, want: %v", input, got, want)
		}
		lalrOK := compareActions(canonical, lalr) == "" && maps.Equal(conflicts(canonical), conflicts(lalr))
		if lalrOK && ielr.sr == 0 && len(ielr.states) != len(lalr.states) {
			t.Errorf("%v: got %v states instead of %v for no reason", input, len(ielr.states), len(lalr.states))
		}
		if !lalrOK {
			grammars++
			copies += len(ielr.states) - len(lalr.states)
		}
		if lalr.rr == 0 {
			// There is nothing to do for LALR(k).
			lalrk := compile(g, Options{IELR: true, Lookahead: 2})
			if !slices.Equal(ielr.out.Action, lalrk.out.Action) || !slices.Equal(ielr.out.Lalr, lalrk.out.Lalr) {
				t.Errorf("%v: got different actions in %v states with LALR(2), want the same %v states", input, len(lalrk.states), len(ielr.states))
			}
		}
	}
	// Any increase means that some of the copies could have been merged.
	if grammars != 211 || copies != 453 {
		t.Errorf("added %v states in %v grammars, want: 453 in 211", copies, grammars)
	}
}

// randomFeatures returns a random grammar that uses everything that affects parser actions:
// precedence, markers, .greedy, runtime lookaheads (X, Y, and Z), and a second input without EOI (N).
func randomFeatures(r *rand.Rand) string {
	nonterms := []string{"SABC", "SNAB"}[r.Intn(2)][:2+r.Intn(3)]
	input := randomGrammar(r, nonterms, "abcXYZ"+nonterms)
	if r.Intn(2) == 0 {
		input = randomContexts(r, "cXYZABC") + []string{"", "; N -> aA", "; N -> cB", "; N -> C"}[r.Intn(4)]
	}
	list := strings.Split(input+"; X ->; Y ->; Z ->", "; ")
	r.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
	for i, rule := range list {
		if start := strings.Index(rule, "-> ") + 3; start > 2 && r.Intn(12) == 0 {
			pos := start + r.Intn(len(rule)-start+1)
			list[i] = rule[:pos] + "^" + rule[pos:]
		}
		if marker := r.Intn(12); marker < 3 {
			list[i] += fmt.Sprintf(" %%%c %c", "PRS"[marker], "abc"[r.Intn(3)])
		}
	}
	for _, term := range r.Perm(3) {
		if assoc := r.Intn(4); assoc < 3 {
			list = slices.Insert(list, 0, fmt.Sprintf("%%%v %c", []string{"L", "R", "NA"}[assoc], "abc"[term]))
		}
	}
	return strings.Join(list, "; ")
}

// canonicalLR1 builds a parser that has a separate state for every context, like the canonical LR(1)
// algorithm does.
//
// To find out what can come after a rule, we reduce it on a real parser stack, and then look for
// other reductions that lead to a state where the terminal can be shifted.
func canonicalLR1(g *Grammar) *compiler {
	c := &compiler{
		grammar: g,
		out:     &Tables{DefaultEnc: &DefaultEnc{}},
		empty:   container.NewBitSet(len(g.Symbols)),
	}
	c.init()
	c.computeSets()
	c.computeStates()

	// Nonterminals that can be reduced in a given state before the parser shifts anything.
	empty := make(map[stateSym]bool)
	completes := func(state, item int) bool {
		for ; c.right[item] >= 0; item++ {
			sym := Sym(c.right[item])
			if !empty[stateSym{state, sym}] {
				return false
			}
			state = c.gotoState(state, sym)
		}
		return slices.Contains(c.states[state].reduce, -1-c.right[item])
	}
	for changed := true; changed; {
		changed = false
		for state := range c.states {
			for i, rule := range g.Rules {
				key := stateSym{state, rule.LHS}
				if !empty[key] && c.gotoState(state, rule.LHS) != -1 && completes(state, c.index[i]) {
					empty[key] = true
					changed = true
				}
			}
		}
	}

	// next collects the terminals that can be shifted with a given stack, maybe after some reductions.
	var next func(stack []int, seen map[string]bool, out container.BitSet)
	next = func(stack []int, seen map[string]bool, out container.BitSet) {
		key := fmt.Sprint(stack)
		if seen[key] {
			return
		}
		seen[key] = true
		top := stack[len(stack)-1]
		if i := slices.Index(c.out.FinalStates, top); i != -1 && !g.Inputs[i].Eoi {
			out.SetAll(g.Terminals)
			return
		}
		for queue := []int{top}; len(queue) > 0; queue = queue[1:] {
			for _, target := range c.states[queue[0]].shifts {
				if sym := c.states[target].symbol; int(sym) < g.Terminals {
					out.Set(int(sym))
				} else if key := fmt.Sprint("after empty rules: ", target); empty[stateSym{queue[0], sym}] && !seen[key] {
					seen[key] = true
					queue = append(queue, target)
				}
			}
		}
		for _, item := range c.states[top].core {
			if completes(top, item) {
				rule := c.rule(item)
				rest := slices.Clone(stack[:len(stack)-(item-c.index[rule])])
				next(append(rest, c.gotoState(rest[len(rest)-1], g.Rules[rule].LHS)), seen, out)
			}
		}
	}

	type context struct {
		stack []int              // of LR(0) states
		la    []container.BitSet // index in core -> terminals that can come after the rule
	}
	var contexts []context
	var states []*state
	final := make([]int, len(g.Inputs))
	index := make(map[string]int)
	add := func(stack []int, la []container.BitSet) int {
		orig := c.states[stack[len(stack)-1]]
		key := fmt.Sprint(orig.index, la)
		if ret, ok := index[key]; ok {
			return ret
		}
		index[key] = len(states)
		contexts = append(contexts, context{stack, la})
		clone := *orig
		clone.index, clone.shifts, clone.lr0, clone.sourceState = len(states), nil, len(orig.reduce) == 0, -1
		states = append(states, &clone)
		if i := slices.Index(c.out.FinalStates, orig.index); i != -1 {
			final[i] = clone.index
		}
		return clone.index
	}
	for i := range g.Inputs {
		add([]int{i}, nil)
	}
	for i := 0; i < len(states); i++ {
		stack, la := contexts[i].stack, contexts[i].la
		orig := c.states[stack[len(stack)-1]]
		follow := make(map[Sym]container.BitSet) // nonterminal -> terminals that can come after it
		for _, target := range orig.shifts {
			if sym := c.states[target].symbol; int(sym) >= g.Terminals {
				follow[sym] = container.NewBitSet(g.Terminals)
				next(append(slices.Clone(stack), target), make(map[string]bool), follow[sym])
			}
		}
		lookaheads := func(item int) container.BitSet {
			if i := slices.Index(orig.core, item); i != -1 {
				return la[i]
			}
			return follow[g.Rules[c.rule(item)].LHS]
		}
		for _, rule := range orig.reduce {
			states[i].la = append(states[i].la, lookaheads(c.ruleEnd(rule)).Slice(nil))
		}
		for _, target := range orig.shifts {
			var la []container.BitSet
			for _, item := range c.states[target].core {
				la = append(la, lookaheads(item-1))
			}
			states[i].shifts = append(states[i].shifts, add(append(slices.Clone(stack), target), la))
		}
	}
	c.states, c.out.FinalStates = states, final
	c.populateTables(false /*debugConflicts*/)
	c.addLookaheadRules()
	return c
}

// compareActions walks both automata at the same time and returns the first difference, if any.
func compareActions(canonical, c *compiler) string {
	type pair struct{ canonical, state int }
	var queue []pair
	seen := make(map[pair]bool)
	for i := range c.grammar.Inputs {
		queue = append(queue, pair{i, i})
	}
	for i := 0; i < len(queue); i++ {
		curr := queue[i]
		for term := range c.grammar.Terminals {
			want, got := actionString(canonical, curr.canonical, term), actionString(c, curr.state, term)
			if want == "" && got != "shift" {
				continue // extra reductions are fine
			}
			if want != got {
				return fmt.Sprintf("in state %v on %v: got %q, want %q", curr.state, c.grammar.Symbols[term], got, want)
			}
		}
		want, got := slices.Index(canonical.out.FinalStates, curr.canonical), slices.Index(c.out.FinalStates, curr.state)
		if want != got {
			return fmt.Sprintf("in state %v: final = %v, want: %v", curr.state, got, want)
		}
		for _, target := range canonical.states[curr.canonical].shifts {
			next := pair{target, c.gotoState(curr.state, canonical.states[target].symbol)}
			if next.state == -1 {
				return fmt.Sprintf("in state %v: no transition on %v", curr.state, c.grammar.Symbols[canonical.states[target].symbol])
			}
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return ""
}

func actionString(c *compiler, state, term int) string {
	action := c.out.Action[state]
	if action < -2 {
		i := -3 - action
		for c.out.Lalr[i] >= 0 && c.out.Lalr[i] != term {
			i += 2
		}
		action = c.out.Lalr[i+1]
		if c.out.Lalr[i] >= 0 && action == -2 {
			return "error" // non-associative operator
		}
	}
	switch {
	case action >= len(c.grammar.Rules):
		return fmt.Sprintf("lookahead %v", c.out.Lookaheads[action-len(c.grammar.Rules)])
	case action >= 0:
		return fmt.Sprintf("reduce %v", action)
	case action == -1 && c.gotoState(state, Sym(term)) != -1:
		return "shift"
	}
	return ""
}

// conflicts returns a set of unresolved conflicts. It does not tell which rules are involved, since
// one state can stand for several contexts where the same rule competes with different ones.
func conflicts(c *compiler) map[string]bool {
	ret := make(map[string]bool)
	for _, conflict := range c.conflicts {
		for _, term := range conflict.Next {
			ret[fmt.Sprint(c.states[conflict.State].core, c.grammar.Symbols[term], conflict.CanShift)] = true
		}
	}
	return ret
}
