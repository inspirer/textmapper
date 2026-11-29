package lalr

import (
	"math/rand"
	"slices"
	"testing"
)

func TestOptimizeGotoWithoutLine(t *testing.T) {
	// Ten states, one terminal and two nonterminals. A goes to state 5 from everywhere, so it gets
	// no goto line. The only goto line of B starts at state 3 and is packed at offset -3, right
	// where an unchecked lookup of A from state 3 would land.
	enc := &DefaultEnc{
		Action: []int{-2, -2, -2, -2, -2, -2, -2, -2, -2, -2},
		Goto:   []int{0, 0, 6, 14},
		FromTo: []int{
			3, 5, 4, 5, 6, 5, // A
			3, 7, 4, 8, 6, 8, 9, 8, // B
		},
	}
	const terms = 1
	opt := Optimize(enc, terms, 0, false)

	for sym := terms; sym < len(enc.Goto)-1; sym++ {
		nt := sym - terms
		for i := enc.Goto[sym]; i < enc.Goto[sym+1]; i += 2 {
			from, want := enc.FromTo[i], enc.FromTo[i+1]
			got := opt.DefGoto[nt]
			if pos := opt.Goto[nt] + from; pos >= 0 && pos < len(opt.Table) && opt.Check[pos] == from {
				got = opt.Table[pos]
			}
			if got != want {
				t.Errorf("goto(%v, nonterminal %v) = %v, want %v", from, nt, got, want)
			}
		}
	}
}

func TestDilatedBitmap(t *testing.T) {
	const totalBits = 320
	var db dilatedBitmap
	db.grow(totalBits)

	ref := make([]bool, totalBits)
	rng := rand.New(rand.NewSource(42))

	// Place pairs across word boundaries (0, 1, 63, 64, 65, 127, 128, ...) and random positions.
	batches := [][]int{
		{0, 1, 63, 64, 127, 128},
		{15, 16, 17, 31, 32, 33, 62, 65, 95, 96},
		{190, 191, 192, 193, 255, 256},
	}
	for range 10 {
		var b []int
		for range 8 {
			b = append(b, rng.Intn(totalBits-32))
		}
		slices.Sort(b)
		b = slices.Compact(b)
		batches = append(batches, b)
	}

	for bi, batch := range batches {
		pairs := make([]pair, len(batch))
		for i, pos := range batch {
			pairs[i] = pair{pos: int32(pos)}
			ref[pos] = true
		}
		db.setPairs(0, pairs)

		for lvl := uint8(0); lvl < numDilateLevels; lvl++ {
			width := 1 << lvl
			bm := db.level(lvl)
			for x := 0; x <= totalBits-width; x++ {
				want := false
				for d := 0; d < width; d++ {
					if ref[x+d] {
						want = true
						break
					}
				}
				if got := bm.get(x); got != want {
					t.Fatalf("batch %d lvl %d (width %d) bit %d: got %v, want %v", bi, lvl, width, x, got, want)
				}
			}
		}
	}
}

// packReference is a simple bit-at-a-time first-fit reference implementation of pack.
func packReference(input []line) (indices, table, check []int) {
	type entry struct {
		index int
		pairs []pair
	}
	entries := make([]entry, len(input))
	indices = make([]int, len(input))
	var delta int
	for i, l := range input {
		entries[i] = entry{index: i, pairs: l.pairs}
		if p := int(l.pairs[0].pos); p > delta {
			delta = p
		}
	}
	slices.SortStableFunc(entries, func(a, b entry) int {
		return len(b.pairs) - len(a.pairs)
	})

	taken := make(map[int]bool)
	usedBase := make(map[int]bool)
	prev := make(map[key]int)
	size := 0

	for _, e := range entries {
		ps := e.pairs
		min, max := int(ps[0].pos), int(ps[len(ps)-1].pos)
		var h int
		for _, p := range ps {
			h = h*31 + int(p.pos)
			h = h*31 + int(p.val)
		}
		k := key{h, len(ps)}
		if base, ok := prev[k]; ok && min+base >= 0 && max+base < size {
			match := true
			for _, p := range ps {
				if table[base+int(p.pos)] != int(p.val) || check[base+int(p.pos)] != int(p.pos)+1 {
					match = false
					break
				}
			}
			if match {
				indices[e.index] = base
				continue
			}
		}

		base, found := 0, false
		for cand := 0; cand < size && !found; cand++ {
			b := cand - min
			if usedBase[delta+b] {
				continue
			}
			ok := true
			for _, p := range ps {
				if taken[b+int(p.pos)] {
					ok = false
					break
				}
			}
			if ok {
				base, found = b, true
			}
		}
		if !found {
			// Every slot at the end of the table is free, but the base must be unused too.
			base = size - min
			for usedBase[delta+base] {
				base++
			}
		}
		for _, p := range ps {
			taken[base+int(p.pos)] = true
		}
		usedBase[delta+base] = true
		if max+base >= size {
			size = max + base + 1
			for len(table) < size {
				table = append(table, 0)
				check = append(check, 0)
			}
		}
		prev[k] = base
		for _, p := range ps {
			table[base+int(p.pos)] = int(p.val)
			check[base+int(p.pos)] = int(p.pos) + 1
		}
		indices[e.index] = base
	}
	for i := range check {
		check[i]--
	}
	return indices, table, check
}

func TestPackMatchesFirstFitReference(t *testing.T) {
	rng := rand.New(rand.NewSource(12345))
	var lines []line

	// Cover every contiguous run length 1..70 (all buildPlan branches) plus non-zero anchor offsets
	// with small initial sizes (start < 64 && aOff > 0) and repeated shapes with distinct values.
	for runLen := 1; runLen <= 70; runLen++ {
		ps := make([]pair, 0, runLen+2)
		ps = append(ps, pair{pos: 0, val: int32(runLen)})
		offset := 5
		for i := 0; i < runLen; i++ {
			ps = append(ps, pair{pos: int32(offset + i), val: int32(100 + i)})
		}
		lines = append(lines, line{ps})
		// Same shape, different values (exercises shape cache).
		ps2 := slices.Clone(ps)
		ps2[0].val = int32(runLen + 1000)
		lines = append(lines, line{ps2})
		// Exact duplicate (exercises prev dedupe).
		lines = append(lines, line{slices.Clone(ps)})
	}

	// Sparse lines with large min (negative bases) and mixed runs.
	for i := 0; i < 120; i++ {
		var positions []int
		basePos := rng.Intn(80)
		count := 1 + rng.Intn(25)
		for len(positions) < count {
			p := basePos + rng.Intn(120)
			positions = append(positions, p)
		}
		slices.Sort(positions)
		positions = slices.Compact(positions)
		ps := make([]pair, len(positions))
		for j, p := range positions {
			ps[j] = pair{pos: int32(p), val: int32(rng.Intn(50))}
		}
		lines = append(lines, line{ps})
		// Repeat the shape with different values.
		if i%3 == 0 {
			ps2 := slices.Clone(ps)
			ps2[0].val += 100
			lines = append(lines, line{ps2})
		}
	}

	gotIdx, gotTab, gotChk := pack(lines)
	wantIdx, wantTab, wantChk := packReference(lines)

	if !slices.Equal(gotIdx, wantIdx) {
		t.Fatalf("indices mismatch: got %v, want %v", gotIdx, wantIdx)
	}
	if !slices.Equal(gotTab, wantTab) {
		t.Fatalf("table mismatch (len got=%d want=%d)", len(gotTab), len(wantTab))
	}
	if !slices.Equal(gotChk, wantChk) {
		t.Fatalf("check mismatch (len got=%d want=%d)", len(gotChk), len(wantChk))
	}
}

func TestOptimizeShiftDefaultTieBreaking(t *testing.T) {
	// 4 terminals, 4 states:
	// - state 0: shift-only with 1 shift (2*1 < 4, sparse fast path)
	// - state 1: shift-only with 2 shifts to the SAME target state 3 (2*2 == 4, tie with -1;
	//            shift value -2-3 = -5 < -1 so -5 must win the tie!)
	// - state 2: shift-only with 3 shifts (2*3 > 4, dense path)
	// - state 3: error state
	enc := &DefaultEnc{
		Action: []int{-1, -1, -1, -2},
		Goto:   []int{0, 6, 10, 12, 12},
		FromTo: []int{
			0, 2, 1, 3, 2, 3, // term 0
			1, 3, 2, 3, // term 1
			2, 3, // term 2
			// term 3: none
		},
	}
	opt := Optimize(enc, 4, 0, false)

	if opt.DefAct[0] != -1 {
		t.Errorf("state 0 DefAct = %d, want -1", opt.DefAct[0])
	}
	if opt.DefAct[1] != -5 {
		t.Errorf("state 1 DefAct = %d, want -5 (tie with -1 broken in favor of smaller value)", opt.DefAct[1])
	}
	if opt.DefAct[2] != -5 {
		t.Errorf("state 2 DefAct = %d, want -5", opt.DefAct[2])
	}
	for state := range enc.Action {
		for term := 0; term < 4; term++ {
			want := -1
			if to := enc.gotoState(state, term); to >= 0 {
				want = -2 - to
			}
			got := opt.DefAct[state]
			if base := opt.Action[state]; base > opt.Base {
				if pos := base + term; pos >= 0 && pos < len(opt.Table) && opt.Check[pos] == term {
					got = opt.Table[pos]
				}
			}
			if got != want {
				t.Errorf("action(%d, %d) = %d, want %d", state, term, got, want)
			}
		}
	}
}

// TestPackKeepsLinesApart checks the property that table lookups rely on: looking up a position
// at the base of a line finds the line's own value where it has one and nothing elsewhere.
func TestPackKeepsLinesApart(t *testing.T) {
	const span = 40
	cases := [][]line{
		// The second line fits nowhere, so it goes to the end of the table, where its base would
		// be the base of the first line.
		{{[]pair{{0, 1}}}, {[]pair{{1, 2}}}},
	}
	// Many short lines fill the table, so that lines often fit nowhere.
	rng := rand.New(rand.NewSource(7))
	for range 500 {
		var lines []line
		for range 1 + rng.Intn(100) {
			var positions []int
			for range 1 + rng.Intn(3) {
				positions = append(positions, rng.Intn(span))
			}
			slices.Sort(positions)
			positions = slices.Compact(positions)
			ps := make([]pair, len(positions))
			for i, p := range positions {
				ps[i] = pair{pos: int32(p), val: int32(rng.Intn(5))}
			}
			lines = append(lines, line{ps})
		}
		cases = append(cases, lines)
	}

	for i, lines := range cases {
		indices, table, check := pack(lines)
		for j, l := range lines {
			for pos := range span {
				want, has := 0, false
				for _, p := range l.pairs {
					if int(p.pos) == pos {
						want, has = int(p.val), true
					}
				}
				at := indices[j] + pos
				found := at >= 0 && at < len(table) && check[at] == pos
				if found != has || found && table[at] != want {
					t.Fatalf("case %d, line %d %v at base %d: lookup of %d found=%v, want %v (value %d)",
						i, j, l.pairs, indices[j], pos, found, has, want)
				}
			}
		}
	}
}
