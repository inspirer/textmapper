package compiler

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/inspirer/textmapper/lalr"
)

// TestOptimizedTables checks that the optimized parser tables of the bundled grammars return the
// same action and goto as the default tables wherever the parser can query them.
func TestOptimizedTables(t *testing.T) {
	files, err := filepath.Glob("../parsers/*/*.tm")
	if err != nil || len(files) == 0 {
		t.Fatalf("no grammars found: %v", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			g, err := Compile(t.Context(), file, string(content), Params{})
			if err != nil {
				t.Fatal(err)
			}
			tab := g.Parser.Tables
			opt := tab.Optimized
			if opt == nil {
				t.Skip("the grammar does not optimize its tables")
			}
			terms := g.Parser.NumTerminals
			var errors int
			report := func(format string, args ...any) {
				if errors++; errors <= 10 {
					t.Errorf(format, args...)
				}
			}

			for nt := 0; nt < len(opt.Goto); nt++ {
				for i := tab.Goto[terms+nt]; i < tab.Goto[terms+nt+1]; i += 2 {
					from, want := tab.FromTo[i], tab.FromTo[i+1]
					got := opt.DefGoto[nt]
					if pos := opt.Goto[nt] + from; pos >= 0 && pos < len(opt.Table) && opt.Check[pos] == from {
						got = opt.Table[pos]
					}
					if got != want {
						report("goto(%v, %v) = %v, want %v", from, g.Syms[terms+nt].Name, got, want)
					}
				}
			}

			for state := range tab.Action {
				for term := range terms {
					want := defaultAction(tab.DefaultEnc, state, term)
					if want == -1 {
						continue // errors can turn into default reductions
					}
					got := opt.DefAct[state]
					if base := opt.Action[state]; base > opt.Base {
						if pos := base + term; pos >= 0 && pos < len(opt.Table) && opt.Check[pos] == term {
							got = opt.Table[pos]
						}
					}
					if got != want {
						report("action(%v, %v) = %v, want %v", state, g.Syms[term].Name, got, want)
					}
				}
			}
		})
	}
}

// defaultAction returns the action of the default tables in the encoding of the optimized ones:
// the rule to reduce, -1 for an error, or -2-state for a shift.
func defaultAction(t *lalr.DefaultEnc, state, term int) int {
	act := t.Action[state]
	if act < -2 {
		a := -act - 3
		for t.Lalr[a] >= 0 && t.Lalr[a] != term {
			a += 2
		}
		act = t.Lalr[a+1]
	}
	switch act {
	case -2:
		return -1
	case -1:
		for i := t.Goto[term]; i < t.Goto[term+1]; i += 2 {
			if t.FromTo[i] == state {
				return -2 - t.FromTo[i+1]
			}
		}
		return -1
	}
	return act
}
