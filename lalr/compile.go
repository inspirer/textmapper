package lalr

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/inspirer/textmapper/status"
	"github.com/inspirer/textmapper/util/container"
	"github.com/inspirer/textmapper/util/debug"
	"github.com/inspirer/textmapper/util/graph"
	"github.com/inspirer/textmapper/util/sparse"
)

// Options parameterizes the LALR table generation.
type Options struct {
	Lookahead      int  // if non-zero, number of lookahead tokens available to the LALR algorithm
	IELR           bool // copy states where LALR would mix up contexts that need different actions
	Optimize       bool // compress tables for faster lookups
	MinimizeDFA    bool // minimize number of states by merging similar ones. This incurs a 15-20% compilation overhead.
	DefaultReduce  bool // Bison compatibility mode, perform a default reduction in non-LR(0) states instead of reporting an error
	CollectStats   bool // capture execution statistics
	Debug          bool // embed debug information into the tables
	DebugConflicts bool // report all conflicts even if they match expectations
	Verbose        bool // verbose explanations of conflicts
}

// Compile generates LALR tables for a given grammar.
func Compile(grammar *Grammar, opts Options) (*Tables, error) {
	c := compile(grammar, opts)
	return c.out, c.s.Err()
}

func compile(grammar *Grammar, opts Options) *compiler {
	c := &compiler{
		grammar:       grammar,
		lookahead:     max(opts.Lookahead, 1),
		defaultReduce: opts.Optimize && opts.DefaultReduce,
		out: &Tables{
			DefaultEnc: &DefaultEnc{},
		},
		empty: container.NewBitSet(len(grammar.Symbols)),
	}

	c.init()
	c.computeEmpty()
	c.computeSets()
	c.computeStates()
	c.computeNonEmpty()
	c.checkLR0()

	c.initLalr()

	useTransitions := c.lookahead > 1
	c.buildLA(useTransitions, opts.CollectStats)
	if opts.IELR {
		start, states := time.Now(), len(c.states)
		if c.splitStates() {
			c.computeNonEmpty()
			c.initLalr()
			c.buildLA(useTransitions, opts.CollectStats)
		}
		if opts.CollectStats {
			c.out.DebugInfo = append(c.out.DebugInfo, fmt.Sprintf("IELR: added %v states (in %v)", len(c.states)-states, time.Since(start)))
		}
	}

	c.populateTables(opts.DebugConflicts)
	if c.lookahead > 1 {
		c.resolveWithLookahead()
	}
	c.addLookaheadRules()
	c.reportConflicts(opts.Verbose, opts.DebugConflicts)
	c.findNestedLookaheads()

	if opts.Debug {
		c.exportDebugInfo()
	}

	if opts.MinimizeDFA {
		minimize(c.out, grammar)
	}
	if opts.Optimize {
		numRules := len(c.out.RuleLen) // takes into account runtime lookahead rules
		c.out.Optimized = Optimize(c.out.DefaultEnc, grammar.Terminals, numRules, opts.DefaultReduce)
	}
	return c
}

type compiler struct {
	grammar       *Grammar
	lookahead     int
	defaultReduce bool // replace errors with the most common reduction of the state
	out           *Tables
	s             status.Status
	conflicts     []*Conflict // to be reported if the number of conflicts does not match the expectations

	index   []int // the rule start in "right"
	right   []int // all rules flattened into one slice, each position in this slice is an LR(0) item
	empty   container.BitSet
	markers map[int][]int // index in "right" -> markers

	// nonEmpty contains exceptions from "empty": nonterminals that cannot be empty in some state,
	// because .greedy drops the rules that they would need for that.
	nonEmpty map[stateSym]bool

	rules  []container.BitSet // nonterminal -> LR(0) items
	shifts [][]int            // symbol -> [<the number of symbol occurrences in "right">]int

	states []*state

	// The "la" fields in individual states can contain either transitions or terminals.
	// Using transitions is slightly slower but it enables building longer lookahead sets (and helps us
	// produce better error messages).
	useTransitions  bool
	allTokensMarker int // sentinel value for "all terminals" in follow sets when useTransitions is true
	// follow stores the computed follow sets for each goto transition. When useTransitions is true,
	// follow[gt] contains goto indices of the next-level terminal transitions, enabling recursive
	// chaining for LALR(k) lookahead.
	follow []sparse.Set

	precGroup map[Sym]int // terminal -> index in grammar.Precedence
	sr, rr    int         // conflicts

	planner lookaheadPlanner
}

type stateSym struct {
	state int
	sym   Sym
}

type state struct {
	index       int
	symbol      Sym
	copyOf      *state // a state with the same core, or nil
	sourceState int
	core        []int
	shifts      []int // slice of target state indices sorted by state.symbol
	reduce      []int // slice of rule indices (sorted)
	lr0         bool
	dropped     []int // items dropped from core by .greedy (sorted)

	// for non-lr0 states
	la []sparse.Set // set of accepted terminals (or terminal transitions) after each reduction in "reduce"
}

func (c *compiler) init() {
	// Initialize markers.
	c.markers = make(map[int][]int)
	for _, name := range c.grammar.Markers {
		c.out.Markers = append(c.out.Markers, StateMarker{Name: name})
	}

	right := make([]int, 0, len(c.grammar.Rules)*8)
	for i, r := range c.grammar.Rules {
		c.index = append(c.index, len(right))
		for _, sym := range r.RHS {
			if sym.IsStateMarker() {
				c.markers[len(right)] = append(c.markers[len(right)], sym.AsMarker())
				continue
			}
			right = append(right, int(sym))
		}
		right = append(right, -1-i)
	}
	c.right = right

	// Initialize c.shifts.
	count := make([]int, len(c.grammar.Symbols))
	for _, r := range right {
		if r >= 0 {
			count[r]++
		}
	}
	buf := make([]int, len(c.right))
	c.shifts = make([][]int, len(c.grammar.Symbols))
	for i, ln := range count {
		c.shifts[i] = buf[:0:ln] // override the cap
		buf = buf[ln:]
	}

	// Initialize runtime lookahead planner.
	c.planner.init(c.grammar)

	c.precGroup = make(map[Sym]int)
	for group, prec := range c.grammar.Precedence {
		for _, term := range prec.Terminals {
			c.precGroup[term] = group
		}
	}
}

// computeEmpty computes the set of nullable nonterminals.
func (c *compiler) computeEmpty() {
	for {
		var keepGoing bool
		for _, r := range c.grammar.Rules {
			if c.empty.Get(int(r.LHS)) {
				continue
			}
			empty := true
			for _, sym := range r.RHS {
				if !sym.IsStateMarker() && !c.empty.Get(int(sym)) {
					empty = false
					break
				}
			}
			if empty {
				c.empty.Set(int(r.LHS))
				keepGoing = true
			}
		}
		if !keepGoing {
			break
		}
	}
}

func (c *compiler) computeSets() {
	d := c.grammar.Terminals
	n := len(c.grammar.Symbols) - d
	first := graph.NewMatrix(n)
	for i, r := range c.grammar.Rules {
		if e := c.right[c.index[i]]; e >= d {
			first.AddEdge(int(r.LHS)-d, e-d)
		}
	}
	var rules []container.BitSet // nonterminal -> LR(0) items
	for i := 0; i < n; i++ {
		rules = append(rules, container.NewBitSet(len(c.right)))
	}
	for i, r := range c.grammar.Rules {
		rules[int(r.LHS)-d].Set(c.index[i])
	}

	g := first.Graph(nil)
	graph.Tarjan(g, func(nonterms []int, _ container.BitSet) {
		set := rules[nonterms[0]]
		for _, nt := range nonterms[1:] {
			set.Or(rules[nt])
			rules[nt] = set
		}
		for _, nt := range nonterms {
			for _, target := range g[nt] {
				set.Or(rules[target])
			}
		}
	})
	c.rules = rules
}

func (c *compiler) computeStates() {
	greedy := container.NewBitSet(len(c.right)) // of item
	for i, m := range c.grammar.Markers {
		if m != "greedy" {
			continue
		}
		for item, v := range c.markers {
			if slices.Contains(v, i) {
				greedy.Set(item)
			}
		}
		break
	}

	for i := range c.grammar.Inputs {
		c.states = append(c.states, &state{index: i, sourceState: -1})
	}
	stateMap := container.NewIntSliceMap(func(core []int) interface{} {
		s := &state{
			index:       len(c.states),
			symbol:      Sym(c.right[core[0]-1]),
			sourceState: -1,
			core:        core,
		}
		c.states = append(c.states, s)
		return s
	})

	set := container.NewBitSet(len(c.right))
	reuse := make([]int, len(c.right))
	for i := 0; i < len(c.states); i++ {
		curr := c.states[i]
		c.stateClosure(curr, set)
		closure := set.Slice(reuse)

		for _, item := range closure {
			r := c.right[item]
			if r >= 0 {
				c.shifts[r] = append(c.shifts[r], item+1)
			} else {
				curr.reduce = append(curr.reduce, -1-r)
			}
			for _, marker := range c.markers[item] {
				c.out.mark(i, marker)
			}
		}
		for sym, core := range c.shifts {
			if len(core) == 0 {
				continue
			}

			var hasGreedy bool
			var dropped []int
			for _, item := range core {
				hasGreedy = hasGreedy || greedy.Get(item)
			}
			if hasGreedy {
				// Keep ".greedy" rules only.
				list := core
				core = core[:0]
				for _, item := range list {
					if greedy.Get(item) {
						core = append(core, item)
					} else {
						dropped = append(dropped, item)
					}
				}
			}

			state := stateMap.Get(core).(*state)
			if state.sourceState == -1 {
				state.sourceState = curr.index
			}
			state.dropped = union(state.dropped, dropped)
			curr.shifts = append(curr.shifts, state.index)
			c.shifts[sym] = core[:0]
		}

		nreduce := len(curr.reduce)
		hasShifts := len(curr.shifts) > 0 && int(c.states[curr.shifts[0]].symbol) < c.grammar.Terminals
		curr.lr0 = nreduce == 0 || nreduce == 1 && !hasShifts
	}

	// Add final states (if needed).
	finalStates := make([]int, len(c.grammar.Inputs))
	for i, inp := range c.grammar.Inputs {
		var last *state
		for _, target := range c.states[i].shifts {
			if state := c.states[target]; state.symbol == inp.Nonterminal {
				last = state
				break
			}
		}
		if last == nil {
			last = &state{index: len(c.states), symbol: inp.Nonterminal, sourceState: i, lr0: true}
			c.states = append(c.states, last)
			c.addShift(c.states[i], last)
		}
		c.detach(last, i)
		finalStates[i] = last.index
	}
	for i, inp := range c.grammar.Inputs {
		if !inp.Eoi {
			// no-eoi inputs are accepted as soon as they are reduced without the last transition on EOI.
			continue
		}
		last := finalStates[i]
		afterEoi := &state{index: len(c.states), symbol: EOI, sourceState: last, lr0: true}
		c.states = append(c.states, afterEoi)
		c.addShift(c.states[last], afterEoi)
		finalStates[i] = afterEoi.index
	}
	c.out.FinalStates = finalStates
	c.out.NumStates = len(c.states)
}

// detach makes sure that "to" is reachable only from the state "from". All other states get a copy.
func (c *compiler) detach(to *state, from int) {
	source := slices.IndexFunc(c.states, func(s *state) bool {
		return s.index != from && slices.Contains(s.shifts, to.index)
	})
	if source == -1 {
		return
	}
	clone := c.cloneState(to)
	clone.sourceState = source
	to.sourceState = from
	for _, state := range c.states {
		if i := slices.Index(state.shifts, to.index); i >= 0 && state.index != from {
			state.shifts[i] = clone.index
		}
	}
}

func (c *compiler) cloneState(s *state) *state {
	ret := *s
	if s.copyOf == nil {
		ret.copyOf = s
	}
	ret.index = len(c.states)
	ret.shifts = slices.Clone(s.shifts)
	c.states = append(c.states, &ret)
	for i, m := range c.out.Markers {
		if slices.Contains(m.States, s.index) {
			c.out.Markers[i].States = append(m.States, ret.index)
		}
	}
	return &ret
}

// computeNonEmpty finds out where .greedy prevents nonterminals from being empty.
func (c *compiler) computeNonEmpty() {
	rules := make(map[Sym][]int) // nonterminal -> rules that can be empty
	for i, rule := range c.grammar.Rules {
		if !slices.ContainsFunc(rule.RHS, func(sym Sym) bool { return !sym.IsStateMarker() && !c.empty.Get(int(sym)) }) {
			rules[rule.LHS] = append(rules[rule.LHS], i)
		}
	}
	if !slices.ContainsFunc(c.states, func(s *state) bool {
		return slices.ContainsFunc(s.dropped, func(item int) bool {
			rule := c.rule(item)
			return slices.Contains(rules[c.grammar.Rules[rule].LHS], rule)
		})
	}) {
		return
	}

	// Start with nothing being empty and remove all nonterminals that have a suitable rule.
	c.nonEmpty = make(map[stateSym]bool)
	for _, state := range c.states {
		for _, target := range state.shifts {
			if sym := c.states[target].symbol; c.empty.Get(int(sym)) {
				c.nonEmpty[stateSym{state.index, sym}] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for key := range c.nonEmpty {
			if slices.ContainsFunc(rules[key.sym], func(rule int) bool { return c.canBeEmpty(key.state, c.index[rule]) }) {
				delete(c.nonEmpty, key)
				changed = true
			}
		}
	}
}

// canBeEmpty returns true if a given item of a state does not need any more tokens to complete its
// rule.
func (c *compiler) canBeEmpty(state, item int) bool {
	for ; c.right[item] >= 0; item++ {
		sym := Sym(c.right[item])
		if !c.empty.Get(int(sym)) || c.nonEmpty[stateSym{state, sym}] {
			return false
		}
		state = c.nextState(state, item)
		if state == -1 {
			return false
		}
	}
	return true
}

func (c *compiler) checkLR0() {
	var states []int
	for _, m := range c.out.Markers {
		if m.Name == "lr0" {
			states = m.States
			break
		}
	}
	if len(states) == 0 {
		return
	}

	lr0 := container.NewBitSet(len(c.right)) // of item
	for i, m := range c.grammar.Markers {
		if m != "lr0" {
			continue
		}
		for item, v := range c.markers {
			if slices.Contains(v, i) {
				lr0.Set(item)
			}
		}
		break
	}

	seen := make(map[int]bool) // rules
	for _, state := range states {
		if c.states[state].lr0 {
			continue
		}
		for _, item := range c.states[state].core {
			if !lr0.Get(item) {
				continue
			}
			rule := c.rule(item)
			if seen[rule] {
				continue
			}
			seen[rule] = true
			c.s.Errorf(c.grammar.Rules[rule].Origin, "Found an lr0 marker inside a non-LR0 state (%v)", state)
		}
	}
}

func (c *compiler) addShift(from, to *state) {
	if len(from.reduce) > 0 && (len(from.shifts) == 0 || int(to.symbol) < c.grammar.Terminals) {
		// The next token decides between the new transition and the reduction.
		from.lr0 = false
	}
	from.shifts = append(from.shifts, to.index)
	if len(from.shifts) == 1 {
		return
	}
	var i int
	for i < len(from.shifts) && c.states[from.shifts[i]].symbol < to.symbol {
		i++
	}
	if i+1 < len(from.shifts) {
		copy(from.shifts[i+1:], from.shifts[i:])
		from.shifts[i] = to.index
	}
}

func (c *compiler) stateClosure(state *state, out container.BitSet) {
	out.ClearAll(len(c.right))
	if state.index < len(c.grammar.Inputs) {
		inp := c.grammar.Inputs[state.index]
		out.Or(c.rules[int(inp.Nonterminal)-c.grammar.Terminals])
		return
	}

	for _, item := range state.core {
		out.Set(item)
		if sym := c.right[item]; sym >= c.grammar.Terminals {
			out.Or(c.rules[sym-c.grammar.Terminals])
		}
	}
}

func (c *compiler) rule(item int) int {
	i := item
	for c.right[i] >= 0 {
		i++
	}
	return -1 - c.right[i]
}

// ruleEnd returns the item where all symbols of the rule have been parsed.
func (c *compiler) ruleEnd(rule int) int {
	if rule+1 < len(c.index) {
		return c.index[rule+1] - 1
	}
	return len(c.right) - 1
}

// lhs returns the nonterminal (not counting terminals) that the item belongs to.
func (c *compiler) lhs(item int) int {
	return int(c.grammar.Rules[c.rule(item)].LHS) - c.grammar.Terminals
}

func (c *compiler) initLalr() {
	// Initialize per-state variables.
	var n int
	for _, state := range c.states {
		if !state.lr0 {
			n += len(state.reduce)
		}
	}
	la := make([]sparse.Set, n)
	for _, state := range c.states {
		if state.lr0 {
			continue
		}
		ln := len(state.reduce)
		state.la = la[:ln]
		la = la[ln:]
	}

	// Initialize goto.
	syms := len(c.grammar.Symbols)
	count := make([]int, syms)
	n = 0
	for _, state := range c.states {
		for _, target := range state.shifts {
			count[c.states[target].symbol]++
			n++
		}
	}
	c.out.Goto = make([]int, syms+1)
	c.out.FromTo = make([]int, 2*n)
	n = 0
	for i := range c.grammar.Symbols {
		c.out.Goto[i] = n
		n += count[i] * 2
		count[i] = n
	}
	c.out.Goto[syms] = n
	for i := len(c.states) - 1; i >= 0; i-- {
		state := c.states[i]
		for _, target := range state.shifts {
			sym := c.states[target].symbol
			i := count[sym] - 2
			count[sym] = i
			c.out.FromTo[i] = state.index
			c.out.FromTo[i+1] = target
		}
	}
}

func (c *compiler) buildLA(useTransitions, stats bool) {
	start := time.Now()

	follow := make([]sparse.Set, len(c.out.FromTo)/2) // goto -> set of accepted terminals (or terminal transitions)
	followSize := c.grammar.Terminals
	if useTransitions {
		// Keep terminal transitions in the sets instead of terminal themselves to be able to
		// reconstruct longer follow chains on demand. Reserve one more bit for the "all terminals"
		// case.
		followSize = 1 + len(follow)
	}

	// Allocate memory for lookback.
	var n int
	for _, state := range c.states {
		if !state.lr0 {
			n += len(state.reduce)
		}
	}
	pool := make([][]int, n)
	lookback := make([][][]int, len(c.states)) // state -> reduce -> list of gotos per reduction to pull LA from
	for i, state := range c.states {
		if state.lr0 {
			continue
		}
		ln := len(state.reduce)
		lookback[i] = pool[:ln]
		pool = pool[ln:]
	}

	aux := container.NewBitSet(followSize)
	reuse := make([]int, max(followSize, c.grammar.Terminals))

	updateFollow := func(g [][]int) {
		var sets []sparse.Set
		graph.Tarjan(g, func(gotos []int, _ container.BitSet) {
			sets := sets[:0]
			for _, nt := range gotos {
				if len(follow[nt]) > 0 {
					sets = append(sets, follow[nt])
				}
				for _, target := range g[nt] {
					sets = append(sets, follow[target])
				}
			}
			set := sparse.Union(sets, aux, reuse)
			for _, nt := range gotos {
				follow[nt] = set
			}
		})
	}

	// Step 1. Build in-rule follow set and process empty symbols.
	empties := make([][]int, len(follow))
	b := sparse.NewBuilder(followSize)
	for gt := range follow {
		from, to := c.states[c.out.FromTo[2*gt]], c.states[c.out.FromTo[2*gt+1]]
		if int(to.symbol) < c.grammar.Terminals && !useTransitions {
			// As an optimization, we can skip computing follow sets for terminal
			// transitions for LALR(1).
			continue
		}

		if from.index < len(c.grammar.Inputs) {
			inp := c.grammar.Inputs[from.index]
			if !inp.Eoi && c.out.FinalStates[from.index] == to.index {
				// This transition terminates parsing and can be followed by any terminal.
				if useTransitions {
					b.Add(len(follow)) // sentinel value meaning "all terminals"
				} else {
					for i := range c.grammar.Terminals {
						b.Add(i)
					}
				}
			}
		}
		for _, shift := range to.shifts {
			sym := c.states[shift].symbol
			if int(sym) < c.grammar.Terminals {
				if useTransitions {
					b.Add(c.selectGoto(to.index, sym))
				} else {
					b.Add(int(sym))
				}
			} else if c.empty.Get(int(sym)) && !c.nonEmpty[stateSym{to.index, sym}] {
				empties[gt] = append(empties[gt], c.selectGoto(to.index, sym))
			}
		}
		follow[gt] = b.Build()
	}
	updateFollow(empties)

	// Step 2. Build cross-rule follow set and populate the lookback slice.
	rules := make([][]int, len(c.grammar.Symbols)-c.grammar.Terminals)
	for i, rule := range c.grammar.Rules {
		nt := int(rule.LHS) - c.grammar.Terminals
		rules[nt] = append(rules[nt], i)
	}

	addLookback := func(state, rule, gt int) {
		for i, rr := range c.states[state].reduce {
			if rr == rule {
				lookback[state][i] = append(lookback[state][i], gt)
				return
			}
		}
		log.Fatal("internal error")
	}

	states := make([]int, 32)
	g := empties
	for i := range g {
		g[i] = g[i][:0]
	}
	for gt := range follow {
		state := c.states[c.out.FromTo[2*gt]]
		sym := c.states[c.out.FromTo[2*gt+1]].symbol
		if int(sym) < c.grammar.Terminals {
			continue
		}
	rules:
		for _, rule := range rules[int(sym)-c.grammar.Terminals] {
			i := c.index[rule]
			states = states[:0]
			curr := state.index

			for ; c.right[i] >= 0; i++ {
				states = append(states, curr)
				curr = c.nextState(curr, i)
				if curr == -1 {
					// This rule was pruned from the inner chain of transitions.
					continue rules
				}
			}

			if !c.states[curr].lr0 {
				// Rule's lookahead symbols include follow set for the current goto (gt).
				addLookback(curr, rule, gt)
			}

			i--
			for is := len(states) - 1; is >= 0; is, i = is-1, i-1 {
				curr, sym := states[is], c.right[i]
				if sym < c.grammar.Terminals && !useTransitions {
					break
				}
				// Inner rule's goto inherits outer follow set.
				g[gt] = append(g[gt], c.selectGoto(curr, Sym(sym)))
				if !c.empty.Get(sym) || c.nonEmpty[stateSym{curr, Sym(sym)}] {
					break
				}
			}
		}
	}
	g = graph.Transpose(g)
	updateFollow(g)

	var sets []sparse.Set
	for i, state := range c.states {
		for i, lookback := range lookback[i] {
			sets = sets[:0]
			for _, from := range lookback {
				sets = append(sets, follow[from])
			}
			state.la[i] = sparse.Union(sets, aux, reuse)
		}
	}

	if stats {
		d := time.Since(start)
		var followEntries int
		for _, set := range follow {
			followEntries += len(set)
		}
		followMem := followEntries*8 + len(follow)*24 // slice header
		c.out.DebugInfo = append(c.out.DebugInfo, fmt.Sprintf("Follow set (built in %v): %v entries across %v transitions; %v", d, followEntries, len(follow), debug.Size(followMem)))
	}

	c.useTransitions = useTransitions
	c.allTokensMarker = len(follow)
	if useTransitions {
		c.follow = follow
	}
}

func (c *compiler) gotoState(state int, sym Sym) int {
	for _, target := range c.states[state].shifts {
		if c.states[target].symbol == sym {
			return target
		}
	}

	// Note: this happens if we pruned some rules from the state.
	return -1
}

// nextState returns the state after the symbol at a given item, or -1 if .greedy drops the rule there.
func (c *compiler) nextState(state, item int) int {
	next := c.gotoState(state, Sym(c.right[item]))
	if next == -1 || slices.Contains(c.states[next].dropped, item+1) {
		return -1
	}
	return next
}

func (c *compiler) selectGoto(state int, sym Sym) int {
	min := c.out.Goto[sym]
	max := c.out.Goto[sym+1]

	if max-min < 32 {
		for e := min; e < max; e += 2 {
			if c.out.FromTo[e] == state {
				return e / 2
			}
		}
	} else {
		for min < max {
			e := (min + max) >> 1 &^ 1
			i := c.out.FromTo[e]
			if i == state {
				return e / 2
			} else if i < state {
				min = e + 2
			} else {
				max = e
			}
		}
	}
	return -1
}

func (c *compiler) populateTables(debugConflicts bool) {
	seen := container.NewBitSet(c.grammar.Terminals)
	actionset := make([]int, c.grammar.Terminals)
	next := make([]int, c.grammar.Terminals)
	reuse := make([]int, c.grammar.Terminals)

	c.out.Action = make([]int, len(c.states))
	c.out.UsedShift = container.NewBitSet(len(c.grammar.Rules))
	c.out.UsedReduce = container.NewBitSet(len(c.grammar.Rules))
	for _, state := range c.states {
		if state.lr0 {
			switch {
			case len(state.reduce) > 0:
				c.out.Action[state.index] = state.reduce[0]
			case len(state.shifts) > 0:
				c.out.Action[state.index] = -1 // shift
			default:
				c.out.Action[state.index] = -2 // error
			}
			continue
		}

		var conflicts conflictBuilder
		actionset = actionset[:0]
		for i := range next {
			next[i] = -2
		}
		for _, target := range state.shifts {
			term := int(c.states[target].symbol)
			if term >= c.grammar.Terminals {
				break
			}
			next[term] = -1
			actionset = append(actionset, term)
		}
		for i, rule := range state.reduce {
			for _, term := range c.reduceLA(state, i, seen, reuse) {
				if next[term] == -2 {
					next[term] = rule
					actionset = append(actionset, term)
				} else {
					next[term] = c.ruleAction(next[term], Sym(term), rule, &conflicts)
				}
			}
		}

		for _, conflict := range conflicts.merge(c.grammar, state.index, c.states) {
			if conflict.CanShift {
				c.trackMarkers(conflict)
			}
			if !conflict.Resolved || debugConflicts {
				c.conflicts = append(c.conflicts, conflict)
			}
		}

		for i, val := range next {
			if val == -3 {
				next[i] = -2 // non-assoc errors are normal syntax errors
			}
		}
		c.out.Action[state.index] = -3 - len(c.out.Lalr)
		for _, term := range actionset {
			c.out.Lalr = append(c.out.Lalr, term, next[term])
		}
		// Note: all other -2 in c.out.Lalr are caused by non-assoc erros.
		c.out.Lalr = append(c.out.Lalr, -1, -2)
	}

	for _, rule := range c.grammar.Rules {
		var len int
		for _, sym := range rule.RHS {
			if !sym.IsStateMarker() {
				len++
			}
		}
		c.out.RuleLen = append(c.out.RuleLen, len)
		c.out.RuleSymbol = append(c.out.RuleSymbol, int(rule.LHS))
	}
}

// addLookaheadRules integrates runtime lookahead rules into the tables.
func (c *compiler) addLookaheadRules() {
	var mapping []int
	var err error
	c.out.Lookaheads, mapping, err = c.planner.compile()
	if err != nil {
		c.s.AddError(err)
	}
	base := len(c.grammar.Rules)
	for i, val := range c.out.Lalr {
		if i%2 == 1 && val >= base {
			c.out.Lalr[i] = mapping[val-base]
		}
	}
	for _, rule := range c.out.Lookaheads {
		c.out.RuleLen = append(c.out.RuleLen, 0)
		c.out.RuleSymbol = append(c.out.RuleSymbol, int(rule.DefaultTarget))
	}
}

// resolveWithLookahead attempts to resolve unresolved conflicts using deeper
// lookahead (LALR(k) for k > 1). It walks the pending conflicts, builds
// lookahead automata, and patches the Lalr array entries.
func (c *compiler) resolveWithLookahead() {
	if c.follow == nil || len(c.conflicts) == 0 {
		return
	}

	builder := newTrieBuilder(c)

	var remaining []*Conflict
	for _, conflict := range c.conflicts {
		if conflict.Resolved || conflict.CanShift {
			// Only resolve reduce/reduce conflicts with deeper lookahead for now.
			// Shift/reduce conflicts can be resolved with precedence declarations.
			remaining = append(remaining, conflict)
			continue
		}

		state := c.states[conflict.State]
		var unresolved []Sym
		var maxLA int

		for _, term := range conflict.Next {
			trie := builder.resolveConflict(state, term)
			if trie == nil {
				unresolved = append(unresolved, term)
				continue
			}

			trie = builder.minimize(trie)

			// Emit the automaton and patch the Lalr entry for this terminal.
			offset := builder.emit(trie)

			// Find and patch the Lalr entry for this state/terminal.
			action := c.out.Action[state.index]
			if action >= -2 {
				continue // not a Lalr state (shouldn't happen)
			}
			base := -3 - action
			for i := base; c.out.Lalr[i] >= 0; i += 2 {
				if c.out.Lalr[i] == int(term) {
					c.planner.dropRule(c.out.Lalr[i+1])
					c.out.Lalr[i+1] = -3 - offset
					break
				}
			}
			c.out.UsedLADepth = max(c.out.UsedLADepth, trie.depth+1)
			maxLA = max(maxLA, trie.depth+1)
		}

		if len(unresolved) == 0 {
			conflict.Resolved = true
			conflict.ResolvedByLA = maxLA
		} else {
			conflict.Next = unresolved
			remaining = append(remaining, conflict)
		}
	}
	c.conflicts = remaining
}

func (c *compiler) reduceLA(state *state, reduce int, seen container.BitSet, reuse []int) []int {
	seen.ClearAll(c.grammar.Terminals)
	if c.useTransitions {
		// The "la" field contains state transitions rather than terminals.
		transitions := state.la[reduce]
		for _, gt := range transitions {
			if gt == c.allTokensMarker {
				// This is a special marker
				seen.SetAll(c.grammar.Terminals)
				break
			}
			sym := c.states[c.out.FromTo[2*gt+1]].symbol
			if sym >= Sym(c.grammar.Terminals) {
				log.Fatal("invariant failure")
			}
			seen.Set(int(sym))
		}
	} else {
		terms := state.la[reduce]
		if len(terms) < 2 {
			return terms
		}
		// Sparse sets are unsorted. Sort them via the bitset.
		for _, sym := range terms {
			seen.Set(int(sym))
		}
	}
	return seen.Slice(reuse)
}

func (c *compiler) reduceRuleInfo(state *state, rule int, next, seen container.BitSet) []string {
	seen.ClearAll(len(c.right))
	reduce := -1
	for i, rr := range state.reduce {
		if rr == rule {
			reduce = i
			break
		}
	}
	if reduce == -1 || !c.useTransitions {
		log.Fatal("internal error")
	}

	for _, gt := range state.la[reduce] {
		if gt == c.allTokensMarker {
			// This is a special marker for no-eoi.
			return nil
		}
		if next.Get(int(c.states[c.out.FromTo[2*gt+1]].symbol)) {
			for _, item := range c.states[c.out.FromTo[2*gt+1]].core {
				seen.Set(item)
			}
		}
	}
	var ret []string
	for _, item := range seen.Slice(nil) {
		if len(ret) == 7 {
			ret = append(ret, "...")
			break
		}
		var b strings.Builder
		c.writeItem(item, &b)
		ret = append(ret, b.String())
	}
	return ret
}

// countConflicts computes the number of conflicts. Copies of a state can have the same conflict, or a
// part of it. It is counted and reported once, for the copy where it involves the most rules.
func (c *compiler) countConflicts() {
	type key struct {
		state *state
		term  Sym
		kind  string
	}
	keyOf := func(conflict *Conflict, term Sym) key {
		state := c.states[conflict.State]
		if state.copyOf != nil {
			state = state.copyOf
		}
		return key{state, term, conflict.Kind}
	}
	index := make(map[key][]*Conflict)
	for _, conflict := range c.conflicts {
		for _, term := range conflict.Next {
			key := keyOf(conflict, term)
			index[key] = append(index[key], conflict)
		}
	}

	covers := func(a, b *Conflict) bool {
		return !slices.ContainsFunc(b.Rules, func(rule int) bool { return !slices.Contains(a.Rules, rule) })
	}
	for _, conflict := range c.conflicts {
		conflict.Next = slices.DeleteFunc(conflict.Next, func(term Sym) bool {
			return slices.ContainsFunc(index[keyOf(conflict, term)], func(oth *Conflict) bool {
				return covers(oth, conflict) && (oth.State < conflict.State || !covers(conflict, oth))
			})
		})
		switch {
		case conflict.Resolved:
			// not a problem
		case conflict.CanShift:
			c.sr += len(conflict.Next)
		default:
			c.rr += len(conflict.Next)
		}
	}
	c.conflicts = slices.DeleteFunc(c.conflicts, func(conflict *Conflict) bool {
		return len(conflict.Next) == 0
	})
}

func (c *compiler) reportConflicts(verbose bool, includeResolved bool) {
	c.countConflicts()
	c.out.SR = c.sr
	c.out.RR = c.rr
	verbose = verbose || includeResolved // includeResolved implies verbose because we don't have a flag for verbose.
	if !includeResolved && c.sr == c.grammar.ExpectSR && c.rr == c.grammar.ExpectRR {
		return
	}

	var unresolved, resolved []*Conflict
	for _, conflict := range c.conflicts {
		if conflict.Resolved {
			resolved = append(resolved, conflict)
		} else {
			unresolved = append(unresolved, conflict)
		}
	}

	if !c.useTransitions && verbose {
		// Recompute lookeaheads for better conflict messages.
		c.buildLA(true /*useTransitions*/, false /*stats*/)
	}

	seen := container.NewBitSet(len(c.right))
	report := func(list []*Conflict, label string) {
		if includeResolved && len(list) > 0 {
			c.out.DebugInfo = append(c.out.DebugInfo, label)
		}
		for _, conflict := range list {
			if verbose {
				next := container.NewBitSet(c.grammar.Terminals)
				for _, term := range conflict.Next {
					next.Set(int(term))
				}
				for _, rule := range conflict.Rules {
					conflict.FollowedBy = append(conflict.FollowedBy, c.reduceRuleInfo(c.states[conflict.State], rule, next, seen))
				}
			}
			msg := conflict.String()
			if includeResolved {
				r := c.grammar.Rules[conflict.Rules[0]].Origin.SourceRange()
				c.out.DebugInfo = append(c.out.DebugInfo, r.String()+": "+msg)
			}
			if !conflict.Resolved && (c.sr != c.grammar.ExpectSR || c.rr != c.grammar.ExpectRR) {
				for _, rule := range conflict.Rules {
					c.s.Errorf(c.grammar.Rules[rule].Origin, "%s", msg)
				}
			}
		}
	}

	report(unresolved, "Unresolved conflicts:")
	if includeResolved {
		report(resolved, "Resolved by precedence and markers:")
	}

	msgSummary := fmt.Sprintf("conflicts: %v shift/reduce and %v reduce/reduce", c.sr, c.rr)
	if includeResolved {
		r := c.grammar.Origin.SourceRange()
		c.out.DebugInfo = append(c.out.DebugInfo, r.String()+": "+msgSummary)
	}
	if c.sr != c.grammar.ExpectSR || c.rr != c.grammar.ExpectRR {
		c.s.Errorf(c.grammar.Origin, "%s", msgSummary)
	}
}

func (c *compiler) resolvePrec(rule int, term Sym) resolution {
	if term == EOI {
		// A parser that reduces the rule instead of accepting the input might never stop.
		return conflict
	}
	r := c.grammar.Rules[rule]
	inShift := slices.Contains(r.Shift, term)
	inReduce := slices.Contains(r.Reduce, term)
	if inShift && inReduce {
		return conflict
	}
	if inShift {
		return doShift
	}
	if inReduce {
		return doReduce
	}
	rulePrec := r.Precedence
	if rulePrec == 0 {
		rhs := r.RHS
		for i := len(rhs) - 1; i >= 0; i-- {
			if sym := rhs[i]; sym > 0 && sym < Sym(c.grammar.Terminals) {
				rulePrec = sym
				break
			}
		}
	}
	if rulePrec == 0 {
		return conflict
	}
	reduce, ok1 := c.precGroup[rulePrec]
	shift, ok2 := c.precGroup[term]
	switch {
	case !ok1 || !ok2:
		return conflict
	case reduce > shift:
		return doReduce
	case reduce < shift:
		return doShift
	}
	switch c.grammar.Precedence[shift].Associativity {
	case Left:
		return doReduce
	case Right:
		return doShift
	case NonAssoc:
		return doError
	}
	return conflict
}

// trackMarkers remembers which rules of a shift/reduce conflict need their %shift or %reduce.
func (c *compiler) trackMarkers(conflict *Conflict) {
	inConflict := func(term Sym) bool { return term != EOI && slices.Contains(conflict.Next, term) }
	for _, rule := range conflict.Rules {
		if slices.ContainsFunc(c.grammar.Rules[rule].Shift, inConflict) {
			c.out.UsedShift.Set(rule)
		}
		if slices.ContainsFunc(c.grammar.Rules[rule].Reduce, inConflict) {
			c.out.UsedReduce.Set(rule)
		}
	}
}

func (c *compiler) ruleAction(action int, term Sym, rule int, b *conflictBuilder) int {
	if b.hasConflict(term) || action == -3 {
		// This is already an unresolved conflict. Add "rule" to the upcoming error message.
		b.addRule(term, conflict, rule, true)
		return action
	}
	if action == -1 { // shift
		res := c.resolvePrec(rule, term)
		b.addRule(term, res, rule, true /*canShift*/)
		switch res {
		case doReduce:
			return rule
		case doError:
			return -3
		}
		return -1 // shift
	}
	otherRule := action

	// reduce/reduce conflict
	switch {
	case otherRule >= c.planner.ruleBase:
		if c.planner.index[rule] != -1 {
			// Updating the resolution rule to include a new lookahead.
			return c.planner.addRule(otherRule, rule)
		}

		// We have a partially resolved conflict.
		// Note: Resolution rules are not part of the grammar, report one of the
		// original lookahead rules.
		otherRule = c.planner.rules[otherRule-c.planner.ruleBase].refRule
	case c.planner.index[rule] != -1 && c.planner.index[otherRule] != -1:
		// New resolution rule.
		return c.planner.addRule(otherRule, rule)
	}

	// TODO hint the user about missing lookaheads.

	b.addRule(term, conflict, rule, false /*canShift*/)
	b.addRule(term, conflict, otherRule, false /*canShift*/)
	return action
}

// union computes the union of two sets represented as sorted slices.
func union(a, b []int) []int {
	switch {
	case len(b) == 0:
		return a
	case len(a) == 0:
		return b
	}

	var ret []int
	var i, j int

	for i < len(a) && j < len(b) {
		if a[i] < b[j] {
			ret = append(ret, a[i])
			i++
			continue
		}
		ret = append(ret, b[j])
		if a[i] == b[j] {
			i++
		}
		j++
	}
	ret = append(ret, a[i:]...)
	ret = append(ret, b[j:]...)
	return ret
}
