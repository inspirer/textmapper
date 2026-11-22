package lalr

import "testing"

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
