package lalr

import (
	"slices"

	"github.com/inspirer/textmapper/util/container"
)

// splitStates copies the states that need different actions in different contexts, and reports
// whether there are any. The lookahead sets have to be computed again in this case.
//
// LALR(1) has one state per set of LR(0) items. If the parser can get there in several contexts,
// the lookahead sets of the state are unions over all of them. This causes reduce/reduce conflicts
// that the grammar does not have. It can also make the parser reject valid inputs: when a rule wins
// over a shift because of its precedence or %reduce, it wins even in the contexts where it cannot be
// reduced.
//
// Like IELR(1), we start from the LALR(1) states and try to add as few states as possible:
//
//  1. findChoices collects the actions that depend on the context.
//  2. trackBack finds the lookahead terminals that affect these choices in all other states.
//  3. copyStates makes a copy of a state for every context that differs in such terminals.
//  4. mergeCopies joins the copies that never contradict each other.
//
// The resulting parser takes the same actions as a canonical LR(1) parser, except that it can
// perform extra reductions before it reports a syntax error (LALR(1) parsers do this as well).
//
// Note: we compare contexts by the next token only. If LALR(k) can resolve a conflict by looking at
// more tokens, it does not need any copies. Otherwise, all contexts with the conflict get their own
// copies, which often helps, but LALR(k) can still mix up contexts that have the same next token.
func (c *compiler) splitStates() bool {
	s := &splitter{
		c:        c,
		closures: make([]map[int]container.BitSet, len(c.states)),
		choices:  make([][]choice, len(c.states)),
		matters:  make([][]container.BitSet, len(c.states)),
		byState:  make([][]int, len(c.states)),
		runtime:  container.NewIntSliceSet(),
		tries:    newTrieBuilder(c),
	}
	if !s.findChoices() {
		return false
	}
	s.prepare()
	s.trackBack()
	if !s.copyStates() {
		c.s.Errorf(c.grammar.Origin, "ielr = true needs more than %v copies of states to tell all contexts apart, simplify the grammar or remove the option", maxCopies)
		return false
	}
	s.mergeCopies()
	return s.rebuild()
}

// maxCopies limits the number of copies before merging. It can grow exponentially with the size of
// the grammar, but even JavaScript needs only 21 thousand.
const maxCopies = 1 << 16

type splitter struct {
	c *compiler

	choices [][]choice           // state -> actions that depend on the context
	matters [][]container.BitSet // state -> index in core -> lookahead terminals that affect the choices, if any

	reads   []container.BitSet // state -> terminals that it can shift, maybe after reducing some empty rules
	dropped bool               // some rules were dropped by .greedy

	// Items are represented by their positions in compiler.right.
	null   container.BitSet // items where the rest of the rule can be empty
	starts [][]int          // nonterminal -> first items of its rules that consist of another nonterminal and symbols that can be empty
	users  [][]int          // nonterminal -> items in "starts" that it comes after

	closures []map[int]container.BitSet // state -> see closure()

	copies  []*stateCopy
	byState [][]int // state -> its copies
	parent  []int   // copy -> the copy it was merged into, or itself

	runtime    *container.IntSliceSet // sets of lookaheads that compete at runtime
	tries      *trieBuilder           // for LALR(k)
	unresolved int                    // the number of conflicts that LALR(k) has to resolve in the copies
}

// choice is a terminal for which the action of a state depends on the context, i.e. on which of
// the items accept the terminal there.
type choice struct {
	term  Sym
	shift bool  // can be shifted
	items []int // completed rules
}

// stateCopy is a state in one or more contexts.
type stateCopy struct {
	state int
	la    []container.BitSet // index in core -> accepted terminals, limited to those that matter
	next  []int              // copies of the states in state.shifts
}

func (s *splitter) findChoices() bool {
	c := s.c
	var found bool
	shift := container.NewBitSet(c.grammar.Terminals)
	seen := container.NewBitSet(c.grammar.Terminals)
	reuse := make([]int, c.grammar.Terminals)
	items := make([][]int, c.grammar.Terminals) // terminal -> completed rules
	for _, state := range c.states {
		if state.lr0 {
			continue
		}
		shift.ClearAll(c.grammar.Terminals)
		for _, target := range state.shifts {
			if sym := c.states[target].symbol; int(sym) < c.grammar.Terminals {
				shift.Set(int(sym))
			}
		}
		for term := range items {
			items[term] = items[term][:0]
		}
		for i, rule := range state.reduce {
			for _, term := range c.reduceLA(state, i, seen, reuse) {
				items[term] = append(items[term], c.ruleEnd(rule))
			}
		}
		for term, items := range items {
			ch := choice{term: Sym(term), shift: shift.Get(term), items: items}
			if s.isContextual(state, ch) {
				ch.items = slices.Clone(items)
				s.choices[state.index] = append(s.choices[state.index], ch)
				found = true
			}
		}
	}
	return found
}

// isContextual returns true if the action can change when some of the rules cannot be reduced. This
// includes lookahead rules: if there is only one, it is reduced without checking its predicates.
func (s *splitter) isContextual(state *state, ch choice) bool {
	if !ch.shift {
		return len(ch.items) > 1 && !s.isResolvedLater(state, ch)
	}
	return slices.ContainsFunc(ch.items, func(item int) bool {
		res := s.c.resolvePrec(s.c.rule(item), ch.term)
		return res == doReduce || res == doError
	})
}

// isResolvedLater returns true if several rules have a conflict, but LALR(k) can resolve it in all
// contexts at once.
func (s *splitter) isResolvedLater(state *state, ch choice) bool {
	if s.c.lookahead == 1 {
		return false
	}
	isConflict := slices.ContainsFunc(ch.items, func(item int) bool {
		return s.c.planner.index[s.c.rule(item)] == -1 // not a lookahead rule
	})
	return isConflict && s.tries.resolveConflict(state, ch.term) != nil
}

// prepare computes how lookahead sets propagate within a state.
func (s *splitter) prepare() {
	c := s.c
	terms := c.grammar.Terminals

	s.reads = container.NewBitSetSlice(terms, len(c.states))
	empties := make([][]int, len(c.states)) // state -> next states for the symbols that can be empty
	for i, state := range c.states {
		for _, target := range state.shifts {
			if sym := int(c.states[target].symbol); sym < terms {
				s.reads[i].Set(sym)
			} else if c.empty.Get(sym) && !c.nonEmpty[stateSym{i, Sym(sym)}] {
				empties[i] = append(empties[i], target)
			}
		}
		s.dropped = s.dropped || len(state.dropped) > 0
	}
	for i, inp := range c.grammar.Inputs {
		if !inp.Eoi {
			s.reads[c.out.FinalStates[i]].SetAll(terms) // can be followed by any terminal
		}
	}
	for changed := true; changed; {
		changed = false
		for i, targets := range empties {
			for _, target := range targets {
				if addAll(s.reads[i], s.reads[target]) {
					changed = true
				}
			}
		}
	}

	s.null = container.NewBitSet(len(c.right))
	for item := len(c.right) - 1; item >= 0; item-- {
		if sym := c.right[item]; sym < 0 || c.empty.Get(sym) && s.null.Get(item+1) {
			s.null.Set(item)
		}
	}
	nonterms := len(c.grammar.Symbols) - terms
	s.starts = make([][]int, nonterms)
	s.users = make([][]int, nonterms)
	for i, rule := range c.grammar.Rules {
		item := c.index[i]
		if sym := c.right[item]; sym >= terms && s.null.Get(item+1) {
			nt := int(rule.LHS) - terms
			s.starts[nt] = append(s.starts[nt], item)
			s.users[sym-terms] = append(s.users[sym-terms], item)
		}
	}
}

// inherits returns true if the nonterminal at a given item can be the last one in its rule, and so
// can be followed by everything that follows the rule.
func (s *splitter) inherits(state, item int) bool {
	if !s.null.Get(item + 1) {
		return false
	}
	if !s.dropped {
		return true
	}
	next := s.c.nextState(state, item)
	return next != -1 && s.c.canBeEmpty(next, item+1)
}

// closure returns lookahead sets for all nonterminals that can start in a state. Without "la" (the
// lookahead sets of the core items), it returns only the terminals that do not depend on the context.
func (s *splitter) closure(state int, la []container.BitSet) map[int]container.BitSet {
	if la == nil && s.closures[state] != nil {
		return s.closures[state]
	}

	c := s.c
	terms := c.grammar.Terminals
	ret := make(map[int]container.BitSet)
	var queue []int
	for _, target := range c.states[state].shifts {
		if nt := int(c.states[target].symbol) - terms; nt >= 0 {
			ret[nt] = slices.Clone(s.reads[target])
			queue = append(queue, nt)
		}
	}
	if la != nil {
		for i, item := range c.states[state].core {
			if nt := c.right[item] - terms; nt >= 0 && s.inherits(state, item) {
				addAll(ret[nt], la[i])
			}
		}
	}
	for len(queue) > 0 {
		nt := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, item := range s.starts[nt] {
			sub := c.right[item] - terms
			if s.inherits(state, item) && addAll(ret[sub], ret[nt]) {
				queue = append(queue, sub)
			}
		}
	}
	if la == nil {
		s.closures[state] = ret
	}
	return ret
}

// trackBack finds the terminals that affect the choices, for all core items of all states.
func (s *splitter) trackBack() {
	c := s.c
	terms := c.grammar.Terminals
	from := make([][]int, len(c.states))
	for _, state := range c.states {
		for _, target := range state.shifts {
			from[target] = append(from[target], state.index)
		}
	}

	var queue []int
	queued := container.NewBitSet(len(c.states))
	markCore := func(state, index int, set container.BitSet) {
		if s.matters[state] == nil {
			s.matters[state] = container.NewBitSetSlice(terms, len(c.states[state].core))
		}
		if addAll(s.matters[state][index], set) && !queued.Get(state) {
			queued.Set(state)
			queue = append(queue, state)
		}
	}
	// markNonterm handles nonterminals that start in a state. They get their lookahead sets from the
	// items that come before the nonterminal.
	marked := make([]map[int]container.BitSet, len(c.states)) // state -> nonterminal -> terminals
	var markNonterm func(state, nt int, set container.BitSet)
	markNonterm = func(state, nt int, set container.BitSet) {
		closure := s.closure(state, nil)
		if marked[state] == nil {
			marked[state] = make(map[int]container.BitSet)
		}
		if marked[state][nt] == nil {
			// Terminals that are accepted in all contexts do not have to be tracked.
			marked[state][nt] = slices.Clone(closure[nt])
		}
		if !addAll(marked[state][nt], set) {
			return
		}
		set = subtract(set, closure[nt])
		for i, item := range c.states[state].core {
			if c.right[item] == nt+terms && s.inherits(state, item) {
				markCore(state, i, set)
			}
		}
		for _, item := range s.users[nt] {
			if user := c.lhs(item); closure[user] != nil && s.inherits(state, item) {
				markNonterm(state, user, set)
			}
		}
	}
	mark := func(state, item int, set container.BitSet) {
		if i := slices.Index(c.states[state].core, item); i >= 0 {
			markCore(state, i, set)
		} else {
			markNonterm(state, c.lhs(item), set)
		}
	}

	for state, list := range s.choices {
		for _, ch := range list {
			set := container.NewBitSet(terms)
			set.Set(int(ch.term))
			for _, item := range ch.items {
				mark(state, item, set)
			}
		}
	}
	for len(queue) > 0 {
		state := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		queued.Clear(state)
		for i, item := range c.states[state].core {
			for _, prev := range from[state] {
				mark(prev, item-1, s.matters[state][i])
			}
		}
	}
}

// lookaheads returns the terminals that are accepted after a given item.
func (s *splitter) lookaheads(cp *stateCopy, closure map[int]container.BitSet, item int) container.BitSet {
	if i := slices.Index(s.c.states[cp.state].core, item); i >= 0 {
		if cp.la == nil {
			return nil
		}
		return cp.la[i]
	}
	return closure[s.c.lhs(item)]
}

// copyStates finds all contexts for all states. It returns false if there are too many of them.
func (s *splitter) copyStates() bool {
	c := s.c
	index := container.NewIntSliceMap(func(key []int) int {
		id := len(s.copies)
		s.copies = append(s.copies, &stateCopy{state: key[0]})
		s.byState[key[0]] = append(s.byState[key[0]], id)
		return id
	})
	for i := range c.grammar.Inputs {
		index.Get([]int{i})
	}
	var key []int
	for i := 0; i < len(s.copies); i++ {
		if len(s.copies) > maxCopies {
			return false
		}
		curr := s.copies[i]
		var closure map[int]container.BitSet
		for _, target := range c.states[curr.state].shifts {
			key = append(key[:0], target)
			var la []container.BitSet
			if matters := s.matters[target]; matters != nil {
				if closure == nil {
					closure = s.closure(curr.state, curr.la)
				}
				la = container.NewBitSetSlice(c.grammar.Terminals, len(matters))
				for i, item := range c.states[target].core {
					for w, val := range s.lookaheads(curr, closure, item-1) {
						la[i][w] = val & matters[i][w]
					}
					for _, val := range la[i] {
						key = append(key, int(val))
					}
				}
			}
			next := index.Get(key)
			if cp := s.copies[next]; cp.la == nil {
				cp.la = la
			}
			curr.next = append(curr.next, next)
		}
	}
	return true
}

// mergeCopies joins copies of the same state if they never take different actions, and neither do
// the states that follow them.
//
// Note: this can also join conflicts between different sets of rules, as long as the same rule wins in
// all of them. They are reported as one conflict.
func (s *splitter) mergeCopies() {
	s.parent = make([]int, len(s.copies))
	actions := make([][]int, len(s.copies))
	for id, cp := range s.copies {
		s.parent[id] = id
		if len(s.byState[cp.state]) > 1 {
			actions[id] = s.actions(cp)
		}
	}

	type merge struct {
		from, to int
		actions  []int // of "to", before the merge
	}
	var log []merge
	var stack [][2]int
	// try merges two copies and everything that has to be merged as a result, or does nothing.
	try := func(a, b int) {
		log = log[:0]
		stack = append(stack[:0], [2]int{a, b})
		for len(stack) > 0 {
			to, from := s.find(stack[len(stack)-1][0]), s.find(stack[len(stack)-1][1])
			stack = stack[:len(stack)-1]
			if to == from {
				continue
			}
			if to > from {
				to, from = from, to
			}
			merged, ok := mergeActions(actions[to], actions[from])
			if !ok {
				for _, m := range slices.Backward(log) {
					s.parent[m.from] = m.from
					actions[m.to] = m.actions
				}
				return
			}
			log = append(log, merge{from, to, actions[to]})
			s.parent[from] = to
			actions[to] = merged
			for i, next := range s.copies[to].next {
				if other := s.copies[from].next[i]; other != next {
					stack = append(stack, [2]int{next, other})
				}
			}
		}
	}
	for _, list := range s.byState {
		for i, id := range list {
			for _, other := range list[:i] {
				if s.find(id) != id {
					break // already merged
				}
				if s.find(other) == other {
					try(other, id)
				}
			}
		}
	}
}

func (s *splitter) find(id int) int {
	for s.parent[id] != id {
		id = s.parent[id]
	}
	return id
}

const noAction = -2

// actions returns the action of a copy for each of the choices in its state.
func (s *splitter) actions(cp *stateCopy) []int {
	if len(s.choices[cp.state]) == 0 {
		return nil
	}
	var ret, rules []int
	closure := s.closure(cp.state, cp.la)
	for _, ch := range s.choices[cp.state] {
		rules = rules[:0]
		for _, item := range ch.items {
			if la := s.lookaheads(cp, closure, item); la != nil && la.Get(int(ch.term)) {
				rules = append(rules, s.c.rule(item))
			}
		}
		ret = append(ret, s.pickAction(ch, rules))
	}
	return ret
}

// pickAction returns a value that identifies the action selected by populateTables if only the given
// rules can be reduced.
func (s *splitter) pickAction(ch choice, rules []int) int {
	action := noAction
	if ch.shift {
		action = -1
	}
	planner := &s.c.planner
	planned := len(planner.rules)
	var conflicts conflictBuilder
	for _, rule := range rules {
		if action == noAction {
			action = rule
			continue
		}
		action = s.c.ruleAction(action, ch.term, rule, &conflicts)
		if action == -3 {
			return -3 - rule // Note: two rules like that in one state are a conflict
		}
	}
	if action >= planner.ruleBase {
		action = planner.ruleBase + s.runtime.Insert(planner.rules[action-planner.ruleBase].lookaheads)
		planner.rules = planner.rules[:planned]
	}
	if s.c.lookahead > 1 && !ch.shift && conflicts.hasConflict(ch.term) {
		// Return a unique value to keep this copy apart from all others that accept the token. Their
		// next tokens could make it impossible to resolve the conflict.
		s.unresolved++
		return -3 - len(s.c.grammar.Rules) - s.unresolved
	}
	return action
}

// mergeActions fails if there is a choice where both sides have an action and they are different.
func mergeActions(a, b []int) ([]int, bool) {
	for i, val := range b {
		if val != a[i] && val != noAction && a[i] != noAction {
			return nil, false
		}
	}
	ret := slices.Clone(a)
	for i, val := range b {
		if val != noAction {
			ret[i] = val
		}
	}
	return ret, true
}

// rebuild adds the remaining copies to the list of states. The first copy of every state replaces
// the original one.
func (s *splitter) rebuild() bool {
	c := s.c
	n := len(c.states)
	index := make([]int, len(s.copies)) // copy -> state
	for state, list := range s.byState {
		for i, id := range list {
			switch {
			case i == 0:
				index[id] = state
			case s.find(id) == id:
				index[id] = c.cloneState(c.states[state]).index
			}
		}
	}
	if len(c.states) == n {
		return false
	}
	for id, cp := range s.copies {
		if s.find(id) != id {
			continue
		}
		state := c.states[index[id]]
		for i, next := range cp.next {
			state.shifts[i] = index[s.find(next)]
		}
	}

	// Find the shortest path to each state (used in error messages).
	var queue []*state
	for i, state := range c.states {
		state.sourceState = -1
		if i < len(c.grammar.Inputs) {
			queue = append(queue, state)
		}
	}
	for i := 0; i < len(queue); i++ {
		for _, target := range queue[i].shifts {
			if state := c.states[target]; state.sourceState == -1 {
				state.sourceState = queue[i].index
				queue = append(queue, state)
			}
		}
	}
	c.out.NumStates = len(c.states)
	return true
}

// addAll adds all elements of "other" to "set" and returns true if this changes the set.
func addAll(set, other container.BitSet) bool {
	var changed bool
	for i, val := range other {
		if val&^set[i] != 0 {
			set[i] |= val
			changed = true
		}
	}
	return changed
}

// subtract returns the elements of a that are not in b.
func subtract(a, b container.BitSet) container.BitSet {
	ret := slices.Clone(a)
	for i, val := range b {
		ret[i] &^= val
	}
	return ret
}
