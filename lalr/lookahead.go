package lalr

import (
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"

	"github.com/inspirer/textmapper/status"
	"github.com/inspirer/textmapper/util/container"
)

// lookaheadPlanner handles ambiguities that cannot be solved via the LALR mechanism
// and need a runtime lookahead.
type lookaheadPlanner struct {
	ruleBase   int
	lookaheads []Lookahead
	index      []int     // rule -> index in lookaheads
	rules      []*laRule // additional lookahead rules
	g          *Grammar
}

type laRule struct {
	index      int
	refCount   int
	refRule    int
	lookaheads []int
}

func (b *lookaheadPlanner) init(g *Grammar) {
	b.g = g
	b.ruleBase = len(g.Rules)
	b.lookaheads = g.Lookaheads

	nonterms := make([]int, len(g.Symbols)-g.Terminals)
	for i := range nonterms {
		nonterms[i] = -1
	}
	for i, la := range g.Lookaheads {
		key := int(la.Nonterminal) - g.Terminals
		if nonterms[key] != -1 {
			log.Fatal("internal error")
		}
		nonterms[key] = i
	}

	for _, rule := range g.Rules {
		if nonterms[int(rule.LHS)-g.Terminals] != -1 && len(rule.RHS) != 0 {
			log.Fatalf("non-empty rule for a lookahead nonterminal")
		}
		b.index = append(b.index, nonterms[int(rule.LHS)-g.Terminals])
	}
}

func (b *lookaheadPlanner) addRule(prev, rule int) int {
	ret := &laRule{
		index:    b.ruleBase + len(b.rules),
		refCount: 1,
	}
	if prev >= b.ruleBase {
		b.dropRule(prev)
		ret.lookaheads = append(ret.lookaheads, b.rules[prev-b.ruleBase].lookaheads...)
	} else {
		ret.lookaheads = append(ret.lookaheads, b.index[prev])
	}
	ret.lookaheads = append(ret.lookaheads, b.index[rule])
	ret.refRule = rule
	b.rules = append(b.rules, ret)
	return ret.index
}

// dropRule is called when "rule" is replaced in the tables. Unused lookahead rules are not compiled.
func (b *lookaheadPlanner) dropRule(rule int) {
	if rule >= b.ruleBase {
		b.rules[rule-b.ruleBase].refCount--
	}
}

func (b *lookaheadPlanner) compile() (ret []LookaheadRule, mapping []int, err error) {
	var s status.Status
	sm := container.NewIntSliceMap(func(key []int) int {
		val := len(ret)
		var input []Lookahead
		for _, k := range key {
			input = append(input, b.lookaheads[k])
		}
		rule, err := newLookaheadRule(input)
		if err != nil {
			var sb strings.Builder
			sb.WriteString("Lookaheads must use mutually exclusive conditions and enumerate disambiguating\n")
			fmt.Fprintf(&sb, "nonterminals in the same order, failed with %v:\n", err)
			for _, la := range input {
				sb.WriteString("\t(?= ")
				for i, pred := range la.Predicates {
					if i > 0 {
						sb.WriteString(" & ")
					}
					if pred.Negated {
						sb.WriteRune('!')
					}
					sb.WriteString(b.g.Symbols[b.g.Inputs[pred.Input].Nonterminal])
				}
				sb.WriteString(")\n")
			}
			msg := sb.String()
			for _, la := range input {
				s.Add(la.Origin.SourceRange(), msg)
			}

			// Avoid cascading failures by having some reasonable rule.
			rule = LookaheadRule{DefaultTarget: input[0].Nonterminal}
		}
		ret = append(ret, rule)
		return val
	})
	for _, r := range b.rules {
		if r.refCount == 0 {
			mapping = append(mapping, -1)
			continue
		}
		sort.Ints(r.lookaheads)
		for i, val := range r.lookaheads[1:] {
			if r.lookaheads[i] == val {
				// By construction, a single laRule contains a set of conflicting production
				// rules, and production rules correspond 1:1 to lookaheads.
				log.Fatal("internal error: no duplicates are allowed")
			}
		}
		r.index = sm.Get(r.lookaheads)
		mapping = append(mapping, b.ruleBase+r.index)
	}
	return ret, mapping, s.Err()
}

func newLookaheadRule(lookaheads []Lookahead) (LookaheadRule, error) {
	type node struct {
		input int32
		prev  []*node
		state uint8
		depth int
	}
	nodes := make(map[int32]*node) // input -> node

	var top node
	for _, la := range lookaheads {
		var prev *node
		for _, pred := range la.Predicates {
			n, ok := nodes[pred.Input]
			if !ok {
				n = &node{input: pred.Input}
				nodes[pred.Input] = n
			}
			if prev != nil {
				n.prev = append(n.prev, prev)
			}
			prev = n
		}
		if prev != nil {
			top.prev = append(top.prev, prev)
		}
	}

	var cycle bool
	var order []int32
	var dfs func(n *node)
	dfs = func(n *node) {
		switch n.state {
		case 1:
			cycle = true
			return
		case 2:
			return
		}
		n.state = 1
		n.depth = 1
		for _, prev := range n.prev {
			dfs(prev)
			if prev.depth >= n.depth {
				n.depth = prev.depth + 1
			}
		}
		n.state = 2
		order = append(order, n.input)
	}
	dfs(&top)
	ok := !cycle && top.depth == len(nodes)+1
	if !ok {
		if cycle {
			return LookaheadRule{}, fmt.Errorf("inconsistent order")
		}
		return LookaheadRule{}, fmt.Errorf("ambiguous order")
	}

	// Note: the algorithm below is O(n^4), but n is small (<= 4 in all practical grammars).
	var ret LookaheadRule
outer:
	for len(lookaheads) > 1 {
		// Lookaheads should be enumerated in the order of increasing costs, so
		// trying the list from the beginning every time.
		for i, next := range order {
			k, negated, ok := pickLookahead(next, lookaheads)
			if ok {
				ret.Cases = append(ret.Cases, LookaheadCase{
					Predicate: Predicate{Input: next, Negated: negated},
					Target:    lookaheads[k].Nonterminal,
				})
				lookaheads[k] = lookaheads[len(lookaheads)-1]
				lookaheads = lookaheads[:len(lookaheads)-1]
				order[i] = order[len(order)-1]
				order = order[:len(order)-1]
				continue outer
			}
		}
		return LookaheadRule{}, fmt.Errorf("cannot decide on the next lookahead")
	}
	ret.DefaultTarget = lookaheads[0].Nonterminal
	return ret, nil
}

func pickLookahead(input int32, lookaheads []Lookahead) (index int, negated, ok bool) {
	pos, neg := -1, -1
	for i, la := range lookaheads {
		negated, ok := la.Accepts(input)
		if !ok {
			// This lookahead is not dependent on "input". Give up.
			return -1, false, false
		}
		switch {
		case !negated && pos == -1:
			pos = i
		case negated && neg == -1:
			neg = i
		case negated:
			neg = -2 // ambiguous
		default:
			pos = -2 // ambiguous
		}
	}
	if pos >= 0 {
		return pos, false, true
	}
	return neg, true, neg >= 0
}

// findNestedLookaheads finds lookaheads that need other lookaheads to reach their final states.
func (c *compiler) findNestedLookaheads() {
	if len(c.out.Lookaheads) == 0 {
		return
	}
	// Every lookahead is reported once, where it is used first.
	lookaheads := slices.Clone(c.grammar.Lookaheads)
	slices.SortStableFunc(lookaheads, func(a, b Lookahead) int { return a.offset() - b.offset() })
	seen := make(map[int32]bool)
	for _, la := range lookaheads {
		for _, pred := range la.Predicates {
			if seen[pred.Input] {
				continue
			}
			seen[pred.Input] = true
			nested, stack, ok := c.nestedLookahead(int(pred.Input))
			if !ok {
				continue
			}
			c.out.NestedLookaheads = append(c.out.NestedLookaheads, NestedLookahead{
				Nonterminal: c.grammar.Inputs[pred.Input].Nonterminal,
				Nested:      c.grammar.Inputs[nested].Nonterminal,
				Stack:       stack,
				Endless:     c.isEndless(pred.Input),
				Origin:      la.Origin,
			})
		}
	}
}

// nestedLookahead returns the first lookahead that a parser for the given input can run into, and the
// shortest stack that leads there.
func (c *compiler) nestedLookahead(input int) (nested int32, stack []Sym, ok bool) {
	type node struct {
		state int
		prev  int // index in queue
	}
	queue := []node{{state: input}}
	seen := container.NewBitSet(len(c.states))
	seen.Set(input)
	for i := 0; i < len(queue); i++ {
		state := queue[i].state
		if state == c.out.FinalStates[input] {
			continue
		}
		for k := -3 - c.out.Action[state]; k >= 0 && c.out.Lalr[k] >= 0; k += 2 {
			rule := c.out.Lalr[k+1] - len(c.grammar.Rules)
			if rule < 0 || len(c.out.Lookaheads[rule].Cases) == 0 {
				continue
			}
			for n := i; n > 0; n = queue[n].prev {
				stack = append(stack, c.states[queue[n].state].symbol)
			}
			slices.Reverse(stack)
			return c.out.Lookaheads[rule].Cases[0].Input, stack, true
		}
		for _, next := range c.states[state].shifts {
			sym := c.states[next].symbol
			if seen.Get(next) || int(sym) < c.grammar.Terminals && c.action(state, sym) != -1 {
				continue // already there, or the shift has lost a conflict
			}
			seen.Set(next)
			queue = append(queue, node{state: next, prev: i})
		}
	}
	return 0, nil, false
}

// isEndless reports whether a lookahead can need its own result before it consumes any tokens. All
// other lookaheads are expected to both succeed and fail.
func (c *compiler) isEndless(input int32) bool {
	type link struct{ below, state int } // two adjacent states on the parser stack
	for term := range Sym(c.grammar.Terminals) {
		// Follow all reductions that are possible while the next token is still "term".
		links := []link{{-1, int(input)}}
		add := func(l link) {
			if !slices.Contains(links, l) {
				links = append(links, l)
			}
		}
		pop := func(states []int) (ret []int) {
			for _, l := range links {
				if slices.Contains(states, l.state) {
					ret = append(ret, l.below)
				}
			}
			return ret
		}
		push := func(states []int, sym Sym) {
			for _, state := range states {
				add(link{state, c.gotoState(state, sym)})
			}
		}
		for n := 0; n < len(links); {
			n = len(links)
			for _, l := range links[:n] {
				if slices.Contains(c.out.FinalStates, l.state) {
					continue // this lookahead is over
				}
				for _, rule := range c.reductions(l.state, term) {
					top := []int{l.state}
					if rule < len(c.grammar.Rules) {
						for range c.out.RuleLen[rule] {
							top = pop(top)
						}
						push(top, c.grammar.Rules[rule].LHS)
						continue
					}
					la := c.out.Lookaheads[rule-len(c.grammar.Rules)]
					push(top, la.DefaultTarget)
					for _, nested := range la.Cases {
						if nested.Input == input {
							return true
						}
						push(top, nested.Target)
						add(link{-1, int(nested.Input)})
					}
				}
			}
		}
	}
	return false
}

// reductions returns the rules that the parser can reduce in a given state before a token. There can
// be more than one if the choice depends on the tokens after it.
func (c *compiler) reductions(state int, term Sym) (ret []int) {
	var add func(action int)
	add = func(action int) {
		if action >= 0 {
			ret = append(ret, action)
		}
		for i := -3 - action; i >= 0 && c.out.Lalr[i] >= 0; i += 2 {
			add(c.out.Lalr[i+1])
		}
	}
	add(c.action(state, term))
	return ret
}

// action returns what the parser does in a given state before a token.
func (c *compiler) action(state int, term Sym) int {
	ret := c.out.Action[state]
	if ret >= -2 {
		return ret
	}
	i := -3 - ret
	for c.out.Lalr[i] >= 0 && c.out.Lalr[i] != int(term) {
		i += 2
	}
	if c.out.Lalr[i] < 0 && c.defaultReduce {
		return ret // Optimize picks one of the reductions of this state
	}
	return c.out.Lalr[i+1]
}
