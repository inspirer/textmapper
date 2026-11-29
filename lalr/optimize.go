package lalr

import (
	"fmt"
	"log"
	"math/bits"
	"strings"
)

// DisplacementEnc is a less compact but faster representation of the parser tables.
type DisplacementEnc struct {
	DefGoto []int // nonterm -> new state (or -1)
	Goto    []int // nonterm -> offset in Table

	DefAct []int // state -> rule to reduce, -1 for an error, -2-state for a shift
	Action []int // state -> a) val==Base => use DefAct, b) val>Base => use Table[val+next]

	Base  int
	Table []int // storage for actions and target states
	Check []int // == j, if Table[D(i)+j] is a stored value
}

func (e *DisplacementEnc) TableStats() string {
	var b strings.Builder

	kb := func(size int) string {
		return fmt.Sprintf("%.1f KB", float64(size)/1024.)
	}

	var zero int
	for _, val := range e.Check {
		if val == -1 {
			zero++
		}
	}

	fmt.Fprintf(&b, "Faster encoding:\n\tTable+Check = %v, zero = %.2f%%\n", kb(len(e.Table)*4*2), float64(zero*100)/float64(len(e.Check)))
	fmt.Fprintf(&b, "\tDefAct+Action = %v\n", kb(len(e.Action)*4*2))
	fmt.Fprintf(&b, "\tDefGoto+Goto = %v\n", kb(len(e.DefGoto)*4*2))

	return b.String()
}

// Optimize converts parsing tables into a faster displacement encoding.
func Optimize(t *DefaultEnc, terms, rules int, defaultReduce bool) *DisplacementEnc {
	syms := len(t.Goto) - 1
	states := len(t.Action)
	ret := &DisplacementEnc{
		DefGoto: make([]int, syms-terms),
		Goto:    make([]int, syms-terms),
		DefAct:  make([]int, states),
		Action:  make([]int, states),
		Base:    -terms,
	}

	// Transpose terminal transitions from symbol-major (t.FromTo) to state-major so
	// action rows can read shifts in O(1) without binary searching t.FromTo.
	// Iterating terminals in order keeps each state's shift slice sorted by terminal.
	shiftStart := make([]int32, states+1)
	termEnd := t.Goto[terms]
	for i := 0; i < termEnd; i += 2 {
		shiftStart[t.FromTo[i]+1]++
	}
	for i := 1; i <= states; i++ {
		shiftStart[i] += shiftStart[i-1]
	}
	shifts := make([]pair, termEnd/2)
	shiftPos := make([]int32, states)
	copy(shiftPos, shiftStart[:states])
	for term := 0; term < terms; term++ {
		for i, end := t.Goto[term], t.Goto[term+1]; i < end; i += 2 {
			from := t.FromTo[i]
			p := shiftPos[from]
			shifts[p] = pair{int32(term), int32(t.FromTo[i+1])}
			shiftPos[from] = p + 1
		}
	}

	// reuse is a zeroed scratch counter array for pickDefault:
	//   actions lie in [-states-1, rules-1], indexed with bias = states+2;
	//   gotos lie in [0, states-1], indexed with bias = 0.
	reuse := make([]int32, states+rules+2)
	var ruleCount []int32 // for the default reduction, always all-zeros between rows
	if defaultReduce {
		ruleCount = make([]int32, rules)
	}
	var touched []int // rules with a non-zero count in ruleCount
	next := make([]int, terms)
	shiftTarget := make([]int32, terms)
	shiftGen := make([]int32, terms)
	var arena pairArena
	lines := make([]line, 0, states+(syms-terms))
	target := make([]int, 0, states+(syms-terms)) // >= 0 for Action, -1-nonterm for Goto

	for state, act := range t.Action {
		var knownDef bool
		var def, n int
		switch {
		case act >= 0:
			ret.DefAct[state] = act
			ret.Action[state] = ret.Base
			continue
		case act == -1: // shift
			ss := shifts[shiftStart[state]:shiftStart[state+1]]
			if 2*len(ss) < terms {
				// Errors (-1) are strictly more common than all shifts combined, so -1 is the default.
				ret.DefAct[state] = -1
				if len(ss) == 0 {
					ret.Action[state] = ret.Base
					continue
				}
				pairs := arena.alloc(len(ss))
				for i, p := range ss {
					pairs[i] = pair{p.pos, -2 - p.val}
				}
				lines = append(lines, line{pairs})
				target = append(target, state)
				continue
			}
			for i := range next {
				next[i] = -1 // error
			}
			for _, p := range ss {
				next[p.pos] = int(-2 - p.val)
			}
		case act == -2: // error
			ret.DefAct[state] = -1
			ret.Action[state] = ret.Base
			continue
		default:
			undef := -1
			if defaultReduce {
				undef = -2 - states
				touched = touched[:0]
			}
			for i := range next {
				next[i] = undef
			}
			gen := int32(state + 1)
			for _, p := range shifts[shiftStart[state]:shiftStart[state+1]] {
				shiftTarget[p.pos] = p.val
				shiftGen[p.pos] = gen
			}
			var nonErr int
			a := -act - 3
			for ; t.Lalr[a] >= 0; a += 2 {
				term := t.Lalr[a]
				act := t.Lalr[a+1]
				switch act {
				case -1: // shift
					if shiftGen[term] != gen {
						log.Fatal("internal invariant violated: shift action without goto")
					}
					act = int(-2 - shiftTarget[term])
				case -2: // error, which is caused by a non-assoc precedence
					act = -1
				default:
					if act < 0 || act >= rules {
						log.Fatal("internal invariant violated: rule index out of range")
					}
					if defaultReduce {
						ruleCount[act]++
						touched = append(touched, act)
					}
				}
				prev := next[term]
				if prev != act {
					next[term] = act
					if !defaultReduce {
						if prev == -1 {
							nonErr++
						} else if act == -1 {
							nonErr--
						}
					}
				}
			}
			if defaultReduce {
				// If requested, we replace all errors (except ones caused by non-assoc precedence)
				// with the most common reduction. This reduces the output tables size at the
				// expense or error message quality.

				// Note: this picks the smallest rule index among the most frequent ones,
				// exactly as a left-to-right scan over all rules would.
				def := -1 // error, aka no default
				var max int32
				for _, rule := range touched {
					if v := ruleCount[rule]; v > max || v == max && rule < def {
						max = v
						def = rule
					}
				}
				for _, rule := range touched {
					ruleCount[rule] = 0
				}
				for i, v := range next {
					if v == undef {
						next[i] = def
					}
				}
			} else if 2*nonErr < terms {
				// Errors (-1) outnumber all non-error actions combined.
				knownDef = true
				def = -1
				n = nonErr
			}
		}

		if !knownDef {
			def = pickDefault(next, reuse, states+2)
			for _, val := range next {
				if val != def {
					n++
				}
			}
		}
		ret.DefAct[state] = def
		if n == 0 {
			ret.Action[state] = ret.Base
			continue
		}
		pairs := arena.alloc(n)
		k := 0
		for term, val := range next {
			if val != def {
				pairs[k] = pair{int32(term), int32(val)}
				k++
			}
		}
		lines = append(lines, line{pairs})
		target = append(target, state)
	}

	targets := make([]int, 0, states)
	for nt := 0; nt < syms-terms; nt++ {
		min := t.Goto[terms+nt]
		max := t.Goto[terms+nt+1]
		if min == max {
			ret.DefGoto[nt] = -1
			ret.Goto[nt] = -states
			continue
		}

		// Note: states without a transition on this nonterminal never query it, so
		// "error" entries do not need to be preserved and the most common
		// real target becomes the default.
		targets = targets[:0]
		for i := min; i < max; i += 2 {
			targets = append(targets, t.FromTo[i+1])
		}
		def := pickDefault(targets, reuse, 0)
		ret.DefGoto[nt] = def

		var n int
		for _, to := range targets {
			if to != def {
				n++
			}
		}
		if n == 0 {
			// Goto lookups do not check for a missing line, so the offset must keep every probe
			// (offset + state) below zero. Any larger offset could be the base of another line.
			ret.Goto[nt] = -states
			continue
		}
		pairs := arena.alloc(n)
		k := 0
		for i := min; i < max; i += 2 {
			if to := t.FromTo[i+1]; to != def {
				pairs[k] = pair{int32(t.FromTo[i]), int32(to)}
				k++
			}
		}
		lines = append(lines, line{pairs})
		target = append(target, -1-nt)
	}

	indices, table, check := pack(lines)
	for i, target := range target {
		val := indices[i]
		if target >= 0 {
			ret.Action[target] = val
		} else {
			ret.Goto[-1-target] = val
		}
	}

	ret.Table = table
	ret.Check = check
	return ret
}

type line struct {
	pairs []pair // non-empty, sorted by pos
}

type pair struct {
	pos, val int32
}

func pack(input []line) (indices, table, check []int) {
	type entry struct {
		index int
		pairs []pair
	}
	indices = make([]int, len(input))

	var total, delta, maxLen int
	for _, l := range input {
		ln := len(l.pairs)
		if ln == 0 {
			log.Fatal("internal invariant violated: empty line")
		}
		total += ln
		if ln > maxLen {
			maxLen = ln
		}
		if p := int(l.pairs[0].pos); p > delta {
			delta = p
		}
	}

	// Stable counting sort by decreasing line length.
	count := make([]int, maxLen+2)
	for _, l := range input {
		count[len(l.pairs)]++
	}
	pos := 0
	for ln := maxLen; ln >= 1; ln-- {
		c := count[ln]
		count[ln] = pos
		pos += c
	}
	entries := make([]entry, len(input))
	for i, l := range input {
		ln := len(l.pairs)
		p := count[ln]
		entries[p] = entry{index: i, pairs: l.pairs}
		count[ln] = p + 1
	}

	initSize := total + total/8
	if initSize < 64 {
		initSize = 64
	}
	allocator := allocator{
		delta:  delta,
		prev:   make(map[key]int, len(entries)),
		shapes: make(map[key]shapeEntry, len(entries)/4),
		table:  make([]int, initSize),
		check:  make([]int, initSize),
	}
	allocator.taken.grow(initSize + 128)
	allocator.usedBase.grow(delta + initSize + 64)

	// Iterate in the order of decreasing number of pairs.
	for _, e := range entries {
		base := allocator.place(e.pairs)
		indices[e.index] = base
	}
	table = allocator.table[:allocator.size]
	check = allocator.check[:allocator.size]
	for i, e := range check {
		check[i] = e - 1 // -1 means "unused"
	}
	return indices, table, check
}

const numDilateLevels = 6 // run widths 1, 2, 4, 8, 16, 32

type allocator struct {
	size      int
	delta     int
	lowzero   [numDilateLevels]int // first free slot per dilated level; monotonically non-decreasing
	taken     dilatedBitmap
	usedBase  bitmap
	prev      map[key]int
	shapes    map[key]shapeEntry // position-only shape -> cached search plan and earliest viable slot
	table     []int
	check     []int
	probePool []probe // arena for shapePlan.probes
	buckets   [numDilateLevels][]int32
}

// probe tests 1<<lvl consecutive bits of "taken" at offset (anchor + off).
// wOff and s pre-split "off" as off = wOff*64 + s (with 0 <= s < 64) for aligned word loops.
type probe struct {
	wOff int32
	off  int32
	s    uint8
	lvl  uint8
}

type shapePlan struct {
	anchorOff int32
	anchorLvl uint8
	probes    []probe
}

type shapeEntry struct {
	pairs     []pair
	nextStart int
	plan      shapePlan
}

type key struct {
	hash int
	len  int
}

func samePos(a, b []pair) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].pos != b[i].pos {
			return false
		}
	}
	return true
}

func (a *allocator) grow(size int) {
	if len(a.table) < size {
		newCap := len(a.table) * 2
		if newCap < size {
			newCap = size
		}
		nt := make([]int, newCap)
		copy(nt, a.table)
		a.table = nt
		nc := make([]int, newCap)
		copy(nc, a.check)
		a.check = nc
	}
}

func (a *allocator) allocProbes(n int) []probe {
	if n == 0 {
		return nil
	}
	if len(a.probePool) < n {
		const chunk = 4 << 10
		sz := chunk
		if n > sz {
			sz = n
		}
		a.probePool = make([]probe, sz)
	}
	ret := a.probePool[:n:n]
	a.probePool = a.probePool[n:]
	return ret
}

// buildPlan decomposes the positions of a line into an exact covering of dilated probes
// (widths 32, 16, 8, 4, 2, 1), ordered by descending width so the widest contiguous run
// drives the aligned outer scan and remaining runs eliminate candidates quickly.
func (a *allocator) buildPlan(pairs []pair, min int32) shapePlan {
	for lvl := range a.buckets {
		a.buckets[lvl] = a.buckets[lvl][:0]
	}
	var total int

	for i := 0; i < len(pairs); {
		j := i + 1
		for j < len(pairs) && pairs[j].pos == pairs[j-1].pos+1 {
			j++
		}
		startOff := pairs[i].pos - min
		runLen := j - i
		pos := startOff
		rem := runLen
		for rem >= 32 {
			a.buckets[5] = append(a.buckets[5], pos)
			total++
			pos += 32
			rem -= 32
		}
		if rem > 0 {
			if pos > startOff {
				// Overlap a final 32-bit probe covering the tail of the run.
				a.buckets[5] = append(a.buckets[5], startOff+int32(runLen)-32)
				total++
			} else {
				switch {
				case rem == 1:
					a.buckets[0] = append(a.buckets[0], pos)
					total++
				case rem == 2:
					a.buckets[1] = append(a.buckets[1], pos)
					total++
				case rem == 3:
					a.buckets[1] = append(a.buckets[1], pos, pos+1)
					total += 2
				case rem == 4:
					a.buckets[2] = append(a.buckets[2], pos)
					total++
				case rem <= 7:
					a.buckets[2] = append(a.buckets[2], pos, pos+int32(rem)-4)
					total += 2
				case rem == 8:
					a.buckets[3] = append(a.buckets[3], pos)
					total++
				case rem <= 15:
					a.buckets[3] = append(a.buckets[3], pos, pos+int32(rem)-8)
					total += 2
				case rem == 16:
					a.buckets[4] = append(a.buckets[4], pos)
					total++
				default: // 17..31
					a.buckets[4] = append(a.buckets[4], pos, pos+int32(rem)-16)
					total += 2
				}
			}
		}
		i = j
	}

	var anchorOff int32
	var anchorLvl uint8
	var probes []probe
	if total > 1 {
		probes = a.allocProbes(total - 1)
	}
	hasAnchor := false
	k := 0
	for lvl := numDilateLevels - 1; lvl >= 0; lvl-- {
		offs := a.buckets[lvl]
		// Iterate in reverse so distant offsets are probed first within each width bucket.
		for idx := len(offs) - 1; idx >= 0; idx-- {
			off := offs[idx]
			if !hasAnchor {
				anchorOff = off
				anchorLvl = uint8(lvl)
				hasAnchor = true
				continue
			}
			rel := off - anchorOff
			probes[k] = probe{
				wOff: rel >> 6,
				off:  rel,
				s:    uint8(rel & 63),
				lvl:  uint8(lvl),
			}
			k++
		}
	}
	return shapePlan{
		anchorOff: anchorOff,
		anchorLvl: anchorLvl,
		probes:    probes,
	}
}

func (a *allocator) place(pairs []pair) int {
	min, max := int(pairs[0].pos), int(pairs[len(pairs)-1].pos)

	// Compute both full-line and position-only hashes in one pass.
	var hash, shapeHash int
	for _, p := range pairs {
		pos := int(p.pos)
		shapeHash = shapeHash*31 + pos
		hash = hash*31 + pos
		hash = hash*31 + int(p.val)
	}

	// Attempt to dedupe lines.
	k := key{hash, len(pairs)}
	if base, ok := a.prev[k]; ok {
		// Note: base can cause out-of-bound problems in case of hash collisions.
		ok := min+base >= 0 && max+base < a.size
		if ok {
			for _, p := range pairs {
				if a.table[base+int(p.pos)] != int(p.val) || a.check[base+int(p.pos)] != int(p.pos)+1 {
					ok = false
					break
				}
			}
		}
		if ok {
			return base
		}
	}

	// Reserve enough bits to allocate these pairs at the very end of the table.
	// Note: the search reads a 64-bit window at the very last candidate offset, so
	// extra words are reserved on top of the search range.
	a.taken.grow(a.size + max - min + 1 + 64)
	a.usedBase.grow(a.delta + a.size + max - min + 1 + 64)

	// Bits are only ever set, so the first free slot never moves backwards.
	lz := a.taken.level(0).nextZero(a.lowzero[0])
	a.lowzero[0] = lz
	start := lz

	// A line with the exact same positions cannot fit at or before the previous
	// placement of that shape, since taken and usedBase bits are never cleared.
	shKey := key{shapeHash, len(pairs)}
	var plan shapePlan
	var hasPlan bool
	if se, ok := a.shapes[shKey]; ok && samePos(se.pairs, pairs) {
		if se.nextStart > start {
			start = se.nextStart
		}
		plan = se.plan
		hasPlan = true
	}
	if !hasPlan {
		plan = a.buildPlan(pairs, int32(min))
	}

	// Advance past all prefixes that have no free run of the anchor's width.
	if lvl := plan.anchorLvl; lvl > 0 {
		if a.lowzero[lvl] < lz {
			a.lowzero[lvl] = lz
		}
		lzA := a.taken.level(lvl).nextZero(a.lowzero[lvl])
		a.lowzero[lvl] = lzA
		if c := lzA - int(plan.anchorOff); c > start {
			start = c
		}
	}

	base := a.search(min, start, plan)
	if a.usedBase.get(a.delta + base) {
		// A line that fits nowhere goes to the end of the table, where every slot is free, but
		// its base can still belong to a line whose positions all come before its first one.
		// Two lines must never share a base: a lookup in either would find the entries of the
		// other. The next free base is at most a.size, as every used base is smaller.
		for a.usedBase.get(a.delta + base) {
			base++
		}
		a.taken.grow(base + max + 1 + 64)
		a.usedBase.grow(a.delta + base + 1 + 64)
	}
	a.shapes[shKey] = shapeEntry{pairs: pairs, nextStart: base + min + 1, plan: plan}

	a.taken.setPairs(base, pairs)
	a.usedBase.set(a.delta + base)
	if max+base >= a.size {
		a.size = max + base + 1
		a.grow(a.size)
	}
	a.prev[k] = base
	for _, p := range pairs {
		pos := int(p.pos)
		a.table[base+pos] = int(p.val)
		a.check[base+pos] = pos + 1
	}
	return base
}

// search finds the smallest base offset (with first pair at >= start) at which all
// the pairs of a line fit into the free slots of the table. It tests 64 candidate
// offsets at a time, aligning the 64-bit window to the widest contiguous run in the
// line ("anchor") so that dilated bitmaps skip dense regions in a single load and
// test runs of up to 32 consecutive pairs per probe.
func (a *allocator) search(min, start int, plan shapePlan) int {
	size := a.size
	if start >= size {
		return size - min
	}

	aOff := int(plan.anchorOff)
	usedBase := a.usedBase

	// When start < 64 and aOff > 0, check candidates in [start, min(64, size)) with a
	// single candidate-aligned word so that all remaining candidates satisfy cand >= 64,
	// guaranteeing (cand + aOff)&^63 >= aOff and non-negative indices in the main loop.
	if start < 64 && aOff > 0 {
		first := (uint64(1) << uint(start)) - 1
		m := ^(a.taken.data[0] | first)
		if m != 0 {
			m &^= a.taken.level(plan.anchorLvl).word(aOff)
			for _, pr := range plan.probes {
				if m == 0 {
					break
				}
				m &^= a.taken.level(pr.lvl).word(aOff + int(pr.off))
			}
			if m != 0 {
				m &^= usedBase.word(a.delta - min)
				if m != 0 {
					cand := bits.TrailingZeros64(m)
					if cand >= size {
						return size - min
					}
					return cand - min
				}
			}
		}
		start = 64
		if start >= size {
			return size - min
		}
	}

	aStart := start + aOff
	aSize := size + aOff
	wStart := uint(aStart) >> 6
	endW := uint(aSize+63) >> 6
	stride := a.taken.stride
	data := a.taken.data
	anchorBmp := data[uint(plan.anchorLvl)*stride : uint(plan.anchorLvl)*stride+endW]
	probes := plan.probes
	first := uint64(0)
	if s := uint(aStart) & 63; s != 0 {
		first = (uint64(1) << s) - 1 // candidates below "start" are already taken
	}
	ubDelta := a.delta - min - aOff

	if len(probes) == 0 {
		for w := wStart; w < endW; w++ {
			m := ^(anchorBmp[w] | first)
			first = 0
			if m == 0 {
				continue
			}
			m &^= usedBase.word(int(w<<6) + ubDelta)
			if m != 0 {
				cand := int(w<<6) + bits.TrailingZeros64(m) - aOff
				if cand >= size {
					break
				}
				return cand - min
			}
		}
		return size - min
	}

	// Hoist the widest secondary probe out of the inner loop: it eliminates most
	// remaining candidates without entering the probe loop or reloading its slice.
	p0 := probes[0]
	p0Base := uint(p0.lvl)*stride + uint(int(wStart)+int(p0.wOff))
	p0Bmp := data[p0Base : p0Base+(endW-wStart)+1]
	p0S := uint(p0.s) & 63
	p0RS := (64 - p0S) & 63
	rest := probes[1:]

	for w := wStart; w < endW; w++ {
		m := ^(anchorBmp[w] | first)
		first = 0
		if m == 0 {
			continue
		}
		idx0 := w - wStart
		if p0S == 0 {
			m &^= p0Bmp[idx0]
		} else {
			m &^= p0Bmp[idx0]>>p0S | p0Bmp[idx0+1]<<p0RS
		}
		if m == 0 {
			continue
		}
		for _, pr := range rest {
			j := uint(pr.lvl)*stride + uint(int(w)+int(pr.wOff))
			if s := uint(pr.s); s == 0 {
				m &^= data[j]
			} else {
				m &^= data[j]>>(s&63) | data[j+1]<<((64-s)&63)
			}
			if m == 0 {
				break
			}
		}
		if m == 0 {
			continue
		}
		// usedBase rarely conflicts (<0.1% of windows), so check it only after all taken probes pass.
		m &^= usedBase.word(int(w<<6) + ubDelta)
		if m != 0 {
			cand := int(w<<6) + bits.TrailingZeros64(m) - aOff
			if cand >= size {
				break
			}
			return cand - min
		}
	}
	return size - min
}

// dilatedBitmap maintains "taken" together with power-of-two OR-dilations in a single
// flat backing slice: bit x of level lvl (at data[lvl*stride + x/64]) is 1 iff any of
// level 0 bits [x .. x+(1<<lvl)-1] is 1.
type dilatedBitmap struct {
	data   []uint64
	stride uint
}

func (d *dilatedBitmap) level(lvl uint8) bitmap {
	off := uint(lvl) * d.stride
	return bitmap(d.data[off : off+d.stride])
}

func (d *dilatedBitmap) grow(size int) {
	// Two extra words so word() and updateWord() can always read [j+1].
	ln := uint((size+63)/64 + 2)
	if d.stride >= ln {
		return
	}
	newStride := d.stride * 2
	if newStride < ln {
		newStride = ln
	}
	nd := make([]uint64, numDilateLevels*newStride)
	if d.stride > 0 {
		for lvl := uint(0); lvl < numDilateLevels; lvl++ {
			copy(nd[lvl*newStride:], d.data[lvl*d.stride:(lvl+1)*d.stride])
		}
	}
	d.data = nd
	d.stride = newStride
}

func (d *dilatedBitmap) setPairs(base int, pairs []pair) {
	b0 := d.data[:d.stride]
	for _, p := range pairs {
		idx := uint(base + int(p.pos))
		b0[idx>>6] |= uint64(1) << (idx & 63)
	}
	// Recompute dilated levels once per affected word (each bit in word w can affect
	// words w and w-1 of the dilated bitmaps since max run width is 32 <= 64).
	last := -1
	for _, p := range pairs {
		w := (base + int(p.pos)) >> 6
		if w == last {
			continue
		}
		if w > 0 && w-1 > last {
			d.updateWord(uint(w - 1))
		}
		d.updateWord(uint(w))
		last = w
	}
}

func (d *dilatedBitmap) updateWord(w uint) {
	s := d.stride
	data := d.data
	_ = data[5*s+w]
	lo := data[w]
	hi := data[w+1]

	lo |= lo>>1 | hi<<63
	hi |= hi >> 1
	data[s+w] = lo

	lo |= lo>>2 | hi<<62
	hi |= hi >> 2
	data[2*s+w] = lo

	lo |= lo>>4 | hi<<60
	hi |= hi >> 4
	data[3*s+w] = lo

	lo |= lo>>8 | hi<<56
	hi |= hi >> 8
	data[4*s+w] = lo

	lo |= lo>>16 | hi<<48
	data[5*s+w] = lo
}

// bitmap is a growable bit set backed by 64-bit words. Unlike container.BitSet it
// supports reading an arbitrarily aligned 64-bit window in two loads.
type bitmap []uint64

func (b *bitmap) grow(size int) {
	// One extra word so that word() can always read b[j+1].
	ln := (size+63)/64 + 1
	if len(*b) < ln {
		if cap(*b) >= ln {
			*b = (*b)[:ln]
		} else {
			newCap := cap(*b) * 2
			if newCap < ln {
				newCap = ln
			}
			nb := make([]uint64, ln, newCap)
			copy(nb, *b)
			*b = nb
		}
	}
}

func (b bitmap) set(i int) {
	b[uint(i)/64] |= 1 << (uint(i) % 64)
}

func (b bitmap) get(i int) bool {
	return b[uint(i)/64]&(1<<(uint(i)%64)) != 0
}

// word returns bits [x, x+64) of the bit set.
func (b bitmap) word(x int) uint64 {
	j := uint(x) >> 6
	s := uint(x) & 63
	// Note: in Go a shift by 64 yields 0, so the s==0 case needs no branch.
	return b[j]>>s | b[j+1]<<(64-s)
}

func (b bitmap) nextZero(start int) int {
	index := uint(start) / 64
	val := ^b[index] >> (uint(start) % 64)
	if val != 0 {
		return start + bits.TrailingZeros64(val)
	}
	for index++; index < uint(len(b)); index++ {
		if val := b[index]; val != ^uint64(0) {
			return int(index)*64 + bits.TrailingZeros64(^val)
		}
	}
	return int(index) * 64
}

// pickDefault returns the most common element in a given array. Ties are broken
// in favor of the smallest value.
//
// "reuse" is an all-zeros scratch counter array indexed by (value + bias). Only
// the touched buckets are cleared before returning.
func pickDefault(arr []int, reuse []int32, bias int) int {
	ret, cnt := arr[0], int32(0)
	for _, val := range arr {
		c := reuse[val+bias] + 1
		reuse[val+bias] = c
		if c > cnt || c == cnt && val < ret {
			ret, cnt = val, c
		}
	}
	for _, val := range arr {
		reuse[val+bias] = 0
	}
	return ret
}

// pairArena hands out small non-overlapping slices carved out of larger chunks,
// which keeps the number of allocations (and the GC pressure) low.
type pairArena struct {
	free []pair
}

func (a *pairArena) alloc(n int) []pair {
	if n == 0 {
		return nil
	}
	if len(a.free) < n {
		const chunk = 16 << 10
		size := chunk
		if n > size {
			size = n
		}
		a.free = make([]pair, size)
	}
	ret := a.free[:n:n]
	a.free = a.free[n:]
	return ret
}
