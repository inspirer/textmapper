package lalr

import (
	"bufio"
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/status"
	"github.com/inspirer/textmapper/util/container"
	"github.com/inspirer/textmapper/util/diff"
)

var emptyTests = []struct {
	input string
	want  string
}{
	{`S -> AA; A -> aA; A -> b; C ->`, `C`},
	{`S -> AA; A -> aA; A -> b; A ->`, `SA`},
	{`S -> AA; A ->`, `SA`},
}

func TestEmpty(t *testing.T) {
	for _, tc := range emptyTests {
		g, err := parseGrammar(tc.input)
		if err != nil {
			t.Errorf("parseGrammar(%v) failed with %v", tc.input, err)
			continue
		}
		c := &compiler{
			grammar: g,
			empty:   container.NewBitSet(len(g.Symbols)),
		}
		c.computeEmpty()
		var buf strings.Builder
		for i, sym := range g.Symbols {
			if c.empty.Get(i) {
				buf.WriteString(sym)
			}
		}
		if got := buf.String(); got != tc.want {
			t.Errorf("empty(%v) = %v, want: %v", tc.input, got, tc.want)
		}
	}
}

var stateTests = []struct {
	input string
	want  []string
}{
	{`S ->; S -> a`, []string{
		`0 (LA): a -> 1; S -> 2; reduce S [EOI]; resolved: a->shift EOI->{S:};`,
		`1 (from 0, a): S: a _;`,
		`2 (from 0, S): EOI -> 3;`,
		`3 (from 2, EOI):`,
	}},
	{`S -> A; A -> aa`, []string{
		`0: a -> 1; S -> 4; A -> 2;`,
		`1 (from 0, a): A: a _ a; a -> 3;`,
		`2 (from 0, A): S: A _;`,
		`3 (from 1, a): A: a a _;`,
		`4 (from 0, S): EOI -> 5;`,
		`5 (from 4, EOI):`,
	}},
	{`S -> Sa; S -> a`, []string{
		`0: a -> 1; S -> 2;`,
		`1 (from 0, a): S: a _;`,
		`2 (from 0, S): S: S _ a; EOI -> 4; a -> 3;`, // shift-shift is still LR0
		`3 (from 2, a): S: S a _;`,
		`4 (from 2, EOI):`,
	}},
	// The input is followed by EOI, so state 2 cannot reduce M without looking at the next token.
	{`S -> a; S -> SMb; M ->`, []string{
		`0: a -> 1; S -> 2;`,
		`1 (from 0, a): S: a _;`,
		`2 (from 0, S, LA): S: S _ M b; EOI -> 5; M -> 3; reduce M [b]; resolved: EOI->shift b->{M:};`,
		`3 (from 2, M): S: S M _ b; b -> 4;`,
		`4 (from 3, b): S: S M b _;`,
		`5 (from 2, EOI):`,
	}},
	// Only the first S is followed by EOI. The S after b needs a c.
	{`S -> a; S -> bT; S -> Td; T -> Sc`, []string{
		`0: a -> 1; b -> 2; S -> 3; T -> 4;`,
		`1 (from 0, a): S: a _;`,
		`2 (from 0, b): S: b _ T; a -> 1; b -> 2; S -> 8; T -> 5;`,
		`3 (from 0, S): T: S _ c; EOI -> 9; c -> 6;`,
		`4 (from 0, T): S: T _ d; d -> 7;`,
		`5 (from 2, T, LA): S: b T _; S: T _ d; d -> 7; reduce S [EOI,c]; resolved: d->shift EOI->{S: b T} c->{S: b T};`,
		`6 (from 3, c): T: S c _;`,
		`7 (from 4, d): S: T d _;`,
		`8 (from 2, S): T: S _ c; c -> 6;`,
		`9 (from 3, EOI):`,
	}},
	// States 3 and 8 have the same conflict, it is reported once.
	{`S -> a; S -> bT; S -> Tc; T -> S; T -> Sc`, []string{
		`0: a -> 1; b -> 2; S -> 3; T -> 4;`,
		`1 (from 0, a): S: a _;`,
		`2 (from 0, b): S: b _ T; a -> 1; b -> 2; S -> 8; T -> 5;`,
		`3 (from 0, S, LA): T: S _; T: S _ c; EOI -> 9; c -> 6; reduce T [c]; resolved: EOI->shift c->shift;`,
		`4 (from 0, T): S: T _ c; c -> 7;`,
		`5 (from 2, T, LA): S: b T _; S: T _ c; c -> 7; reduce S [EOI,c]; resolved: c->shift EOI->{S: b T};`,
		`6 (from 3, c): T: S c _;`,
		`7 (from 4, c): S: T c _;`,
		`8 (from 2, S, LA): T: S _; T: S _ c; c -> 6; reduce T [EOI,c]; resolved: c->shift EOI->{T: S};`,
		`9 (from 3, EOI):`,

		`input:3:0: input: S`,
		`shift/reduce conflict (next: c)`,
		`    T : S`,
		`        followed by: S: T c _`,
		``,
		`input:1:0: input: b T`,
		`shift/reduce conflict (next: c)`,
		`    S : b T`,
		`        followed by: S: T c _`,
		`        followed by: T: S c _`,
		``,
		`input:0:0: conflicts: 2 shift/reduce and 0 reduce/reduce`,
	}},
	// The same rules cause two different conflicts in states 3 and 7, because S is not followed by
	// EOI after b.
	{`S -> a; S -> bT; S -> T; S -> U; T -> S; U -> S`, []string{
		`0: a -> 1; b -> 2; S -> 3; T -> 4; U -> 5;`,
		`1 (from 0, a): S: a _;`,
		`2 (from 0, b): S: b _ T; a -> 1; b -> 2; S -> 7; T -> 6; U -> 5;`,
		`3 (from 0, S, LA): T: S _; U: S _; EOI -> 8; reduce T [EOI]; reduce U [EOI]; resolved: EOI->shift;`,
		`4 (from 0, T): S: T _;`,
		`5 (from 0, U): S: U _;`,
		`6 (from 2, T, LA): S: b T _; S: T _; reduce S [EOI]; reduce S [EOI]; resolved: EOI->{S: b T};`,
		`7 (from 2, S, LA): T: S _; U: S _; reduce T [EOI]; reduce U [EOI]; resolved: EOI->{T: S};`,
		`8 (from 3, EOI):`,

		`input:4:0: input: S`,
		`shift/reduce conflict (next: EOI)`,
		`    T : S`,
		`    U : S`,
		``,
		`input:5:0: input: S`,
		`shift/reduce conflict (next: EOI)`,
		`    T : S`,
		`    U : S`,
		``,
		`input:2:0: input: b T`,
		`reduce/reduce conflict (next: EOI)`,
		`    S : T`,
		`    S : b T`,
		``,
		`input:1:0: input: b T`,
		`reduce/reduce conflict (next: EOI)`,
		`    S : T`,
		`    S : b T`,
		``,
		`input:5:0: input: b S`,
		`reduce/reduce conflict (next: EOI)`,
		`    U : S`,
		`    T : S`,
		``,
		`input:4:0: input: b S`,
		`reduce/reduce conflict (next: EOI)`,
		`    U : S`,
		`    T : S`,
		``,
		`input:0:0: conflicts: 1 shift/reduce and 2 reduce/reduce`,
	}},
	{`S -> A; S -> B; A -> ab; B -> ac`, []string{
		`0: a -> 1; S -> 6; A -> 2; B -> 3;`,
		`1 (from 0, a): A: a _ b; B: a _ c; b -> 4; c -> 5;`,
		`2 (from 0, A): S: A _;`,
		`3 (from 0, B): S: B _;`,
		`4 (from 1, b): A: a b _;`,
		`5 (from 1, c): B: a c _;`,
		`6 (from 0, S): EOI -> 7;`,
		`7 (from 6, EOI):`,
	}},
	{`S -> SA; S -> A; A -> a; A -> b`, []string{
		`0: a -> 1; b -> 2; S -> 3; A -> 4;`,
		`1 (from 0, a): A: a _;`,
		`2 (from 0, b): A: b _;`,
		`3 (from 0, S): S: S _ A; EOI -> 6; a -> 1; b -> 2; A -> 5;`,
		`4 (from 0, A): S: A _;`,
		`5 (from 3, A): S: S A _;`,
		`6 (from 3, EOI):`,
	}},
	{`S -> SA; S -> ; A -> B; B -> Ca; B -> CAp; C -> c; C ->`, []string{
		`0: S -> 1; reduce S;`,
		`1 (from 0, S, LA): S: S _ A; EOI -> 9; c -> 2; A -> 3; B -> 4; C -> 5; reduce C [a,c]; resolved: EOI->shift c->shift a->{C:};`,
		`2 (from 1, c): C: c _;`,
		`3 (from 1, A): S: S A _;`,
		`4 (from 1, B): A: B _;`,
		`5 (from 1, C, LA): B: C _ a; B: C _ A p; a -> 6; c -> 2; A -> 7; B -> 4; C -> 5; reduce C [a,c]; resolved: a->shift c->shift;`,
		`6 (from 5, a): B: C a _;`,
		`7 (from 5, A): B: C A _ p; p -> 8;`,
		`8 (from 7, p): B: C A p _;`,
		`9 (from 1, EOI):`,

		// Both conflicts are resolved as shifts (see above).
		`input:6:0: input: S`,
		`shift/reduce conflict (next: c)`,
		`    C :`,
		`        followed by: C: c _`,
		``,
		`input:6:0: input: S C`,
		`shift/reduce conflict (next: a, c)`,
		`    C :`,
		`        followed by: B: C a _`,
		`        followed by: C: c _`,
		``,
		`input:0:0: conflicts: 3 shift/reduce and 0 reduce/reduce`,
	}},
	{`S -> A; A -> Bb; B -> Aa; B ->`, []string{
		`0: S -> 5; A -> 1; B -> 2; reduce B;`,
		`1 (from 0, A, LA): S: A _; B: A _ a; a -> 3; reduce S [EOI]; resolved: a->shift EOI->{S: A};`,
		`2 (from 0, B): A: B _ b; b -> 4;`,
		`3 (from 1, a): B: A a _;`,
		`4 (from 2, b): A: B b _;`,
		`5 (from 0, S): EOI -> 6;`,
		`6 (from 5, EOI):`,
	}},

	// No-eoi (S - normal input; N - no-eoi)
	{`S -> N; N -> xNy; N -> a; N -> b`, []string{
		`0: x -> 2; a -> 3; b -> 4; S -> 8; N -> 5;`,
		`1: x -> 2; a -> 3; b -> 4; N -> 9;`,
		`2 (from 0, x): N: x _ N y; x -> 2; a -> 3; b -> 4; N -> 6;`,
		`3 (from 0, a): N: a _;`,
		`4 (from 0, b): N: b _;`,
		`5 (from 0, N): S: N _;`,
		`6 (from 2, N): N: x N _ y; y -> 7;`,
		`7 (from 6, y): N: x N y _;`,
		`8 (from 0, S): EOI -> 10;`,
		`9 (from 1, N):`,    // final state for N
		`10 (from 8, EOI):`, // final state for S
	}},

	// Simple lookahead.
	{`S -> Ca; S -> Bb; C -> a; B -> a`, []string{
		`0: a -> 1; S -> 6; C -> 2; B -> 3;`,
		`1 (from 0, a, LA): C: a _; B: a _; reduce C [a]; reduce B [b]; resolved: a->{C: a} b->{B: a};`,
		`2 (from 0, C): S: C _ a; a -> 4;`,
		`3 (from 0, B): S: B _ b; b -> 5;`,
		`4 (from 2, a): S: C a _;`,
		`5 (from 3, b): S: B b _;`,
		`6 (from 0, S): EOI -> 7;`,
		`7 (from 6, EOI):`,
	}},
	{`S -> A; S -> B; A -> a; A -> Aa; B -> ab`, []string{
		`0: a -> 1; S -> 6; A -> 2; B -> 3;`,
		`1 (from 0, a, LA): A: a _; B: a _ b; b -> 4; reduce A [EOI,a]; resolved: b->shift EOI->{A: a} a->{A: a};`,
		`2 (from 0, A, LA): S: A _; A: A _ a; a -> 5; reduce S [EOI]; resolved: a->shift EOI->{S: A};`,
		`3 (from 0, B): S: B _;`,
		`4 (from 1, b): B: a b _;`,
		`5 (from 2, a): A: A a _;`,
		`6 (from 0, S): EOI -> 7;`,
		`7 (from 6, EOI):`,
	}},

	// Several conflicting rules: we pick the first one.
	{`S -> A; S -> B; S -> C; A -> a; B -> a; C -> a %P b`, []string{
		`0: a -> 1; S -> 5; A -> 2; B -> 3; C -> 4;`,
		`1 (from 0, a, LA): A: a _; B: a _; C: a _; reduce A [EOI]; reduce B [EOI]; reduce C [EOI]; resolved: EOI->{A: a};`,
		`2 (from 0, A): S: A _;`,
		`3 (from 0, B): S: B _;`,
		`4 (from 0, C): S: C _;`,
		`5 (from 0, S): EOI -> 6;`,
		`6 (from 5, EOI):`,

		// Errors resolved as reduce first.
		// Note: all rules are reported as having problems.
		`input:4:0: input: a`,
		`reduce/reduce conflict (next: EOI)`,
		`    B : a`,
		`    A : a`,
		`    C : a %prec b`,
		``,
		`input:3:0: input: a`,
		`reduce/reduce conflict (next: EOI)`,
		`    B : a`,
		`    A : a`,
		`    C : a %prec b`,
		``,
		`input:5:0: input: a`,
		`reduce/reduce conflict (next: EOI)`,
		`    B : a`,
		`    A : a`,
		`    C : a %prec b`,
		``,
		`input:0:0: conflicts: 0 shift/reduce and 1 reduce/reduce`,
	}},

	// Associativity.
	{`S -> E; E -> c; E -> EaE; E -> EbE`, []string{
		`0: c -> 1; S -> 7; E -> 2;`,
		`1 (from 0, c): E: c _;`,
		`2 (from 0, E, LA): S: E _; E: E _ a E; E: E _ b E; a -> 3; b -> 4; reduce S [EOI]; resolved: a->shift b->shift EOI->{S: E};`,
		`3 (from 2, a): E: E a _ E; c -> 1; E -> 5;`,
		`4 (from 2, b): E: E b _ E; c -> 1; E -> 6;`,
		`5 (from 3, E, LA): E: E _ a E; E: E a E _; E: E _ b E; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->shift b->shift EOI->{E: E a E};`,
		`6 (from 4, E, LA): E: E _ a E; E: E _ b E; E: E b E _; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->shift b->shift EOI->{E: E b E};`,
		`7 (from 0, S): EOI -> 8;`,
		`8 (from 7, EOI):`,

		// Errors resolved as shifts.
		`input:2:0: input: E a E`,
		`shift/reduce conflict (next: a, b)`,
		`    E : E a E`,
		`        followed by: E: E a _ E`,
		`        followed by: E: E b _ E`,
		``,
		`input:3:0: input: E b E`,
		`shift/reduce conflict (next: a, b)`,
		`    E : E b E`,
		`        followed by: E: E a _ E`,
		`        followed by: E: E b _ E`,
		``,
		`input:0:0: conflicts: 4 shift/reduce and 0 reduce/reduce`,
	}},
	{`%L ab; S -> E; E -> c; E -> EaE; E -> EbE`, []string{
		`0: c -> 1; S -> 7; E -> 2;`,
		`1 (from 0, c): E: c _;`,
		`2 (from 0, E, LA): S: E _; E: E _ a E; E: E _ b E; a -> 3; b -> 4; reduce S [EOI]; resolved: a->shift b->shift EOI->{S: E};`,
		`3 (from 2, a): E: E a _ E; c -> 1; E -> 5;`,
		`4 (from 2, b): E: E b _ E; c -> 1; E -> 6;`,
		`5 (from 3, E, LA): E: E _ a E; E: E a E _; E: E _ b E; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E a E} b->{E: E a E} EOI->{E: E a E};`,
		`6 (from 4, E, LA): E: E _ a E; E: E _ b E; E: E b E _; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E b E} b->{E: E b E} EOI->{E: E b E};`,
		`7 (from 0, S): EOI -> 8;`,
		`8 (from 7, EOI):`,
	}},
	{`%NA ab; S -> E; E -> c; E -> EaE; E -> EbE`, []string{
		`0: c -> 1; S -> 7; E -> 2;`,
		`1 (from 0, c): E: c _;`,
		`2 (from 0, E, LA): S: E _; E: E _ a E; E: E _ b E; a -> 3; b -> 4; reduce S [EOI]; resolved: a->shift b->shift EOI->{S: E};`,
		`3 (from 2, a): E: E a _ E; c -> 1; E -> 5;`,
		`4 (from 2, b): E: E b _ E; c -> 1; E -> 6;`,
		`5 (from 3, E, LA): E: E _ a E; E: E a E _; E: E _ b E; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->err b->err EOI->{E: E a E};`,
		`6 (from 4, E, LA): E: E _ a E; E: E _ b E; E: E b E _; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->err b->err EOI->{E: E b E};`,
		`7 (from 0, S): EOI -> 8;`,
		`8 (from 7, EOI):`,
	}},
	{`%L a; %L b; S -> E; E -> c; E -> EaE; E -> EbE`, []string{
		`0: c -> 1; S -> 7; E -> 2;`,
		`1 (from 0, c): E: c _;`,
		`2 (from 0, E, LA): S: E _; E: E _ a E; E: E _ b E; a -> 3; b -> 4; reduce S [EOI]; resolved: a->shift b->shift EOI->{S: E};`,
		`3 (from 2, a): E: E a _ E; c -> 1; E -> 5;`,
		`4 (from 2, b): E: E b _ E; c -> 1; E -> 6;`,
		`5 (from 3, E, LA): E: E _ a E; E: E a E _; E: E _ b E; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E a E} b->shift EOI->{E: E a E};`,
		`6 (from 4, E, LA): E: E _ a E; E: E _ b E; E: E b E _; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E b E} b->{E: E b E} EOI->{E: E b E};`,
		`7 (from 0, S): EOI -> 8;`,
		`8 (from 7, EOI):`,
	}},
	{`%L a; %R b; S -> E; E -> c; E -> EaE; E -> EbE`, []string{
		`0: c -> 1; S -> 7; E -> 2;`,
		`1 (from 0, c): E: c _;`,
		`2 (from 0, E, LA): S: E _; E: E _ a E; E: E _ b E; a -> 3; b -> 4; reduce S [EOI]; resolved: a->shift b->shift EOI->{S: E};`,
		`3 (from 2, a): E: E a _ E; c -> 1; E -> 5;`,
		`4 (from 2, b): E: E b _ E; c -> 1; E -> 6;`,
		`5 (from 3, E, LA): E: E _ a E; E: E a E _; E: E _ b E; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E a E} b->shift EOI->{E: E a E};`,
		`6 (from 4, E, LA): E: E _ a E; E: E _ b E; E: E b E _; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E b E} b->shift EOI->{E: E b E};`,
		`7 (from 0, S): EOI -> 8;`,
		`8 (from 7, EOI):`,
	}},
	// Simulating unary minus via precedence.
	{`%L ab; %L c; %NA p; S -> E; E -> f; E -> EaE; E -> EbE; E -> EcE; E -> bE %P p`, []string{
		`0: b -> 1; f -> 2; S -> 11; E -> 3;`,
		`1 (from 0, b): E: b _ E; b -> 1; f -> 2; E -> 4;`,
		`2 (from 0, f): E: f _;`,
		`3 (from 0, E, LA): S: E _; E: E _ a E; E: E _ b E; E: E _ c E; a -> 5; b -> 6; c -> 7; reduce S [EOI]; resolved: a->shift b->shift c->shift EOI->{S: E};`,
		`4 (from 1, E, LA): E: E _ a E; E: E _ b E; E: E _ c E; E: b E _; a -> 5; b -> 6; c -> 7; reduce E [EOI,a,b,c]; resolved: a->{E: b E} b->{E: b E} c->{E: b E} EOI->{E: b E};`, // reduce E: bE on [a,b,c]
		`5 (from 3, a): E: E a _ E; b -> 1; f -> 2; E -> 8;`,
		`6 (from 3, b): E: E b _ E; b -> 1; f -> 2; E -> 9;`,
		`7 (from 3, c): E: E c _ E; b -> 1; f -> 2; E -> 10;`,
		`8 (from 5, E, LA): E: E _ a E; E: E a E _; E: E _ b E; E: E _ c E; a -> 5; b -> 6; c -> 7; reduce E [EOI,a,b,c]; resolved: a->{E: E a E} b->{E: E a E} c->shift EOI->{E: E a E};`,
		`9 (from 6, E, LA): E: E _ a E; E: E _ b E; E: E b E _; E: E _ c E; a -> 5; b -> 6; c -> 7; reduce E [EOI,a,b,c]; resolved: a->{E: E b E} b->{E: E b E} c->shift EOI->{E: E b E};`,
		`10 (from 7, E, LA): E: E _ a E; E: E _ b E; E: E _ c E; E: E c E _; a -> 5; b -> 6; c -> 7; reduce E [EOI,a,b,c]; resolved: a->{E: E c E} b->{E: E c E} c->{E: E c E} EOI->{E: E c E};`,
		`11 (from 0, S): EOI -> 12;`,
		`12 (from 11, EOI):`,
	}},
	// Explicit %shift and %reduce.
	{`S -> E; E -> c; E -> EaE %R a %S b; E -> EbE %R ab`, []string{
		`0: c -> 1; S -> 7; E -> 2;`,
		`1 (from 0, c): E: c _;`,
		`2 (from 0, E, LA): S: E _; E: E _ a E; E: E _ b E; a -> 3; b -> 4; reduce S [EOI]; resolved: a->shift b->shift EOI->{S: E};`,
		`3 (from 2, a): E: E a _ E; c -> 1; E -> 5;`,
		`4 (from 2, b): E: E b _ E; c -> 1; E -> 6;`,
		`5 (from 3, E, LA): E: E _ a E; E: E a E _; E: E _ b E; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E a E} b->shift EOI->{E: E a E};`,
		`6 (from 4, E, LA): E: E _ a E; E: E _ b E; E: E b E _; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E b E} b->{E: E b E} EOI->{E: E b E};`,
		`7 (from 0, S): EOI -> 8;`,
		`8 (from 7, EOI):`,
	}},
	// %shift is fail-closed: unlisted terminals still report conflicts.
	{`S -> E; E -> c; E -> EaE %S b; E -> EbE %R ab`, []string{
		`0: c -> 1; S -> 7; E -> 2;`,
		`1 (from 0, c): E: c _;`,
		`2 (from 0, E, LA): S: E _; E: E _ a E; E: E _ b E; a -> 3; b -> 4; reduce S [EOI]; resolved: a->shift b->shift EOI->{S: E};`,
		`3 (from 2, a): E: E a _ E; c -> 1; E -> 5;`,
		`4 (from 2, b): E: E b _ E; c -> 1; E -> 6;`,
		`5 (from 3, E, LA): E: E _ a E; E: E a E _; E: E _ b E; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->shift b->shift EOI->{E: E a E};`,
		`6 (from 4, E, LA): E: E _ a E; E: E _ b E; E: E b E _; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E b E} b->{E: E b E} EOI->{E: E b E};`,
		`7 (from 0, S): EOI -> 8;`,
		`8 (from 7, EOI):`,

		`input:2:0: input: E a E`,
		`shift/reduce conflict (next: a)`,
		`    E : E a E %shift b`,
		`        followed by: E: E a _ E`,
		``,
		`input:0:0: conflicts: 1 shift/reduce and 0 reduce/reduce`,
	}},
	// %shift and %reduce override operator precedence.
	{`%L a; %R b; S -> E; E -> c; E -> EaE %S a; E -> EbE %R b`, []string{
		`0: c -> 1; S -> 7; E -> 2;`,
		`1 (from 0, c): E: c _;`,
		`2 (from 0, E, LA): S: E _; E: E _ a E; E: E _ b E; a -> 3; b -> 4; reduce S [EOI]; resolved: a->shift b->shift EOI->{S: E};`,
		`3 (from 2, a): E: E a _ E; c -> 1; E -> 5;`,
		`4 (from 2, b): E: E b _ E; c -> 1; E -> 6;`,
		`5 (from 3, E, LA): E: E _ a E; E: E a E _; E: E _ b E; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->shift b->shift EOI->{E: E a E};`,
		`6 (from 4, E, LA): E: E _ a E; E: E _ b E; E: E b E _; a -> 3; b -> 4; reduce E [EOI,a,b]; resolved: a->{E: E b E} b->{E: E b E} EOI->{E: E b E};`,
		`7 (from 0, S): EOI -> 8;`,
		`8 (from 7, EOI):`,
	}},
	// B wins over the shift but then competes with A. It is mentioned once.
	{`S -> Aa; S -> Ba; S -> xa; B -> x %R a; A -> x`, []string{
		`0: x -> 1; S -> 7; A -> 2; B -> 3;`,
		`1 (from 0, x, LA): S: x _ a; B: x _; A: x _; a -> 4; reduce B [a]; reduce A [a]; resolved: a->{B: x};`,
		`2 (from 0, A): S: A _ a; a -> 5;`,
		`3 (from 0, B): S: B _ a; a -> 6;`,
		`4 (from 1, a): S: x a _;`,
		`5 (from 2, a): S: A a _;`,
		`6 (from 3, a): S: B a _;`,
		`7 (from 0, S): EOI -> 8;`,
		`8 (from 7, EOI):`,
		`input:3:0: input: x`,
		`shift/reduce conflict (next: a)`,
		`    B : x %reduce a`,
		`        followed by: S: B a _`,
		`    A : x`,
		`        followed by: S: A a _`,
		``,
		`input:4:0: input: x`,
		`shift/reduce conflict (next: a)`,
		`    B : x %reduce a`,
		`        followed by: S: B a _`,
		`    A : x`,
		`        followed by: S: A a _`,
		``,
		`input:0:0: conflicts: 1 shift/reduce and 0 reduce/reduce`,
	}},
	// Conflicts on EOI are never resolved.
	{`S -> a; S -> T; T -> S %R $`, []string{
		`0: a -> 1; S -> 2; T -> 3;`,
		`1 (from 0, a): S: a _;`,
		`2 (from 0, S, LA): T: S _; EOI -> 4; reduce T [EOI]; resolved: EOI->shift;`,
		`3 (from 0, T): S: T _;`,
		`4 (from 2, EOI):`,

		`input:2:0: input: S`,
		`shift/reduce conflict (next: EOI)`,
		`    T : S %reduce EOI`,
		``,
		`input:0:0: conflicts: 1 shift/reduce and 0 reduce/reduce`,
	}},
	{`S -> a; S -> T; T -> S %S $`, []string{
		`0: a -> 1; S -> 2; T -> 3;`,
		`1 (from 0, a): S: a _;`,
		`2 (from 0, S, LA): T: S _; EOI -> 4; reduce T [EOI]; resolved: EOI->shift;`,
		`3 (from 0, T): S: T _;`,
		`4 (from 2, EOI):`,

		`input:2:0: input: S`,
		`shift/reduce conflict (next: EOI)`,
		`    T : S %shift EOI`,
		``,
		`input:0:0: conflicts: 1 shift/reduce and 0 reduce/reduce`,
	}},
}

// The "^" character stands for the .greedy marker.
var greedyTests = []struct {
	input string
	want  []string
}{
	// The second rule is dropped after a.
	{`S -> a^bC; S -> ab; C -> c; C ->`, []string{
		`0: a -> 1; S -> 5;`,
		`1 (from 0, a): S: a .greedy _ b C; b -> 2;`,
		`2 (from 1, b, LA): S: a .greedy b _ C; c -> 3; C -> 4; reduce C [EOI]; resolved: c->shift EOI->{C:};`,
		`3 (from 2, c): C: c _;`,
		`4 (from 2, C): S: a .greedy b C _;`,
		`5 (from 0, S): EOI -> 6;`,
		`6 (from 5, EOI):`,
	}},
	// Only b can follow X. C cannot be empty, because its first rule is dropped after B, and so A
	// cannot be empty either.
	{`S -> Uc; U -> XA; X -> a; X -> ac; A -> C; C -> B; C -> B^b; B ->`, []string{
		`0: a -> 1; S -> 10; U -> 2; X -> 3;`,
		`1 (from 0, a, LA): X: a _; X: a _ c; c -> 4; reduce X [b]; resolved: c->shift b->{X: a};`,
		`2 (from 0, U): S: U _ c; c -> 5;`,
		`3 (from 0, X): U: X _ A; A -> 6; C -> 7; B -> 8;`,
		`4 (from 1, c): X: a c _;`,
		`5 (from 2, c): S: U c _;`,
		`6 (from 3, A): U: X A _;`,
		`7 (from 3, C): A: C _;`,
		`8 (from 3, B): C: B .greedy _ b; b -> 9;`,
		`9 (from 8, b): C: B .greedy b _;`,
		`10 (from 0, S): EOI -> 11;`,
		`11 (from 10, EOI):`,
	}},
	// A cannot be empty after X, but it can be empty after Y. Only Y has a conflict.
	{`S -> aXAc; S -> aXB^b; S -> bYAc; A -> B; B ->; X -> d; X -> dc; Y -> d; Y -> dc`, []string{
		`0: a -> 1; b -> 2; S -> 16;`,
		`1 (from 0, a): S: a _ X A c; S: a _ X B .greedy b; d -> 3; X -> 4;`,
		`2 (from 0, b): S: b _ Y A c; d -> 5; Y -> 6;`,
		`3 (from 1, d, LA): X: d _; X: d _ c; c -> 7; reduce X [b]; resolved: c->shift b->{X: d};`,
		`4 (from 1, X): S: a X _ A c; S: a X _ B .greedy b; A -> 8; B -> 9;`,
		`5 (from 2, d, LA): Y: d _; Y: d _ c; c -> 10; reduce Y [c]; resolved: c->shift;`,
		`6 (from 2, Y): S: b Y _ A c; A -> 11; B -> 12;`,
		`7 (from 3, c): X: d c _;`,
		`8 (from 4, A): S: a X A _ c; c -> 13;`,
		`9 (from 4, B): S: a X B .greedy _ b; b -> 14;`,
		`10 (from 5, c): Y: d c _;`,
		`11 (from 6, A): S: b Y A _ c; c -> 15;`,
		`12 (from 6, B): A: B _;`,
		`13 (from 8, c): S: a X A c _;`,
		`14 (from 9, b): S: a X B .greedy b _;`,
		`15 (from 11, c): S: b Y A c _;`,
		`16 (from 0, S): EOI -> 17;`,
		`17 (from 16, EOI):`,
		`input:7:0: input: b d`,
		`shift/reduce conflict (next: c)`,
		`    Y : d`,
		`        followed by: S: b Y A c _`,
		``,
		`input:0:0: conflicts: 1 shift/reduce and 0 reduce/reduce`,
	}},
}

func TestStates(t *testing.T) {
	for _, tc := range slices.Concat(stateTests, greedyTests) {
		g, err := parseGrammar(tc.input)
		if err != nil {
			t.Errorf("parseGrammar(%v) failed with %v", tc.input, err)
			continue
		}
		c := &compiler{
			grammar: g,
			out: &Tables{
				DefaultEnc: &DefaultEnc{},
			},
			empty: container.NewBitSet(len(g.Symbols)),
		}
		c.init()
		c.computeEmpty()
		c.computeSets()
		c.computeStates()
		c.computeNonEmpty()

		c.initLalr()
		c.buildLA(false /*useTransitions*/, true /*stats*/)

		c.populateTables(true /*debugConflicts*/)
		c.reportConflicts(true /*verbose*/, false /*includeResolved*/)

		var buf strings.Builder
		seen := container.NewBitSet(c.grammar.Terminals)
		for i, state := range c.states {
			if state.sourceState >= 0 {
				var suffix string
				if !state.lr0 {
					suffix = ", LA"
				}
				fmt.Fprintf(&buf, "%v (from %v, %v%v):", state.index, state.sourceState, g.Symbols[state.symbol], suffix)
			} else if !state.lr0 {
				fmt.Fprintf(&buf, "%v (LA):", state.index)
			} else {
				fmt.Fprintf(&buf, "%v:", state.index)
			}
			for _, item := range state.core {
				buf.WriteByte(' ')
				c.writeItem(item, &buf)
				buf.WriteByte(';')
			}
			for _, target := range state.shifts {
				state := c.states[target]
				fmt.Fprintf(&buf, " %v -> %v;", c.grammar.Symbols[state.symbol], state.index)
			}
			if i < len(g.Inputs) || !state.lr0 {
				for i, rule := range state.reduce {
					fmt.Fprintf(&buf, " reduce %v", c.grammar.Symbols[g.Rules[rule].LHS])
					if !state.lr0 {
						la := c.reduceLA(state, i, seen, nil /*reuse*/)
						if len(la) > 0 {
							buf.WriteString(" [")
							for i, term := range la {
								if i > 0 {
									buf.WriteByte(',')
								}
								buf.WriteString(c.grammar.Symbols[term])
							}
							buf.WriteString("]")
						}
					}
					buf.WriteByte(';')
				}
			}
			if !state.lr0 {
				action := c.out.Action[state.index]
				if action > -3 {
					t.Errorf("non-LR0 state %v requires disambiguation (in %q)", state.index, tc.input)
				}
				buf.WriteString(" resolved:")
				for i := -3 - action; c.out.Lalr[i] >= 0; i += 2 {
					buf.WriteString(" ")
					buf.WriteString(g.Symbols[c.out.Lalr[i]])
					buf.WriteString("->")
					switch action := c.out.Lalr[i+1]; {
					case action == -1:
						buf.WriteString("shift")
					case action == -2:
						buf.WriteString("err")
					case action >= 0:
						buf.WriteString("{")
						c.writeRule(action, &buf)
						buf.WriteString("}")
					default:
						// Internal error.
						buf.WriteString("FAILURE")
					}
				}
				buf.WriteString(";")
			}
			buf.WriteByte('\n')
		}
		for _, e := range c.s {
			buf.WriteString(e.Error())
			buf.WriteString("\n")
		}
		got := strings.TrimRight(buf.String(), "\n")
		if diff := diff.LineDiff(strings.Join(tc.want, "\n"), got); diff != "" {
			t.Errorf("states(%v) output differs from the expected one.\n--- want\n+++ got\n%v\n", tc.input, diff)
		}
	}
}

func TestUsedMarkers(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
	}{
		{`S -> E; E -> c; E -> EaE %R a %S b; E -> EbE %R ab`, "E->EaE:shift E->EaE:reduce E->EbE:reduce"},
		// It is enough if one of the tokens has a conflict.
		{`S -> Ac; S -> Ab; A -> a %S abc; A -> ab`, "A->a:shift"},
		{`S -> Ac; S -> Ab; A -> a %R a %S c; A -> ab`, ""},
		// The conflict is not resolved because of A.
		{`S -> Aa; S -> Ba; S -> xa; A -> x; B -> x %S a`, "B->x:shift"},
		{`S -> Aa; S -> Ba; S -> xa; A -> x %R a; B -> x %R a`, "A->x:reduce B->x:reduce"},
		// Markers do nothing for reduce/reduce conflicts and never resolve conflicts on EOI.
		{`S -> Aa; S -> Ba; A -> x %R a; B -> x %S a`, ""},
		{`S -> a; S -> T; T -> S %R $`, ""},
		{`S -> a; S -> T; T -> S %S $`, ""},
	} {
		g, err := parseGrammar(tc.input)
		if err != nil {
			t.Errorf("parseGrammar(%v) failed with %v", tc.input, err)
			continue
		}
		tables, _ := Compile(g, Options{})
		var got []string
		for i, rule := range g.Rules {
			text := g.Symbols[rule.LHS] + "->"
			for _, sym := range rule.RHS {
				text += g.Symbols[sym]
			}
			if tables.UsedShift.Get(i) {
				got = append(got, text+":shift")
			}
			if tables.UsedReduce.Get(i) {
				got = append(got, text+":reduce")
			}
		}
		if got := strings.Join(got, " "); got != tc.want {
			t.Errorf("used markers in %v = %q, want: %q", tc.input, got, tc.want)
		}
	}
}

// TestCountConflicts checks that all different conflicts in the copies of one state are counted, no
// matter in which order we find them.
func TestCountConflicts(t *testing.T) {
	tests := []struct {
		copies [3]string // each state has a conflict: kind, rules, terminals
		want   string
	}{
		{[3]string{"rr xy a", "rr yx a", "rr xy a"}, "0 1: rr xy a"},
		{[3]string{"rr xy ab", "rr xyz a", "rr xy bc"}, "0 3: rr xy b, rr xy c, rr xyz a"},
		{[3]string{"rr xy a", "rr yz a", "rr zu a"}, "0 3: rr uz a, rr xy a, rr yz a"},
		{[3]string{"sr x ab", "sr xy a", "rr xy a"}, "2 1: rr xy a, sr x b, sr xy a"},
	}
	for _, tc := range tests {
		for _, perm := range [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
			orig := &state{index: 0}
			c := &compiler{states: []*state{orig, {index: 1, copyOf: orig}, {index: 2, copyOf: orig}}}
			for state, i := range perm {
				parts := strings.Fields(tc.copies[i])
				conflict := &Conflict{State: state, Kind: parts[0], CanShift: parts[0] == "sr"}
				for _, rule := range parts[1] {
					conflict.Rules = append(conflict.Rules, int(rule))
				}
				for _, term := range parts[2] {
					conflict.Next = append(conflict.Next, Sym(term))
				}
				c.conflicts = append(c.conflicts, conflict)
			}
			c.countConflicts()

			var list []string
			for _, conflict := range c.conflicts {
				slices.Sort(conflict.Rules)
				var rules strings.Builder
				for _, rule := range conflict.Rules {
					rules.WriteRune(rune(rule))
				}
				for _, term := range conflict.Next {
					list = append(list, fmt.Sprintf("%v %v %c", conflict.Kind, rules.String(), term))
				}
			}
			slices.Sort(list)
			if got := fmt.Sprintf("%v %v: %v", c.sr, c.rr, strings.Join(list, ", ")); got != tc.want {
				t.Errorf("countConflicts(%v, order=%v) = %v, want: %v", tc.copies, perm, got, tc.want)
			}
		}
	}
}

var ruleRE = regexp.MustCompile(`^([A-Z])\s+->(?:\s+([a-zA-Z^]*))?(?:\s+%P\s+([a-z]))?(?:\s+%R\s+([a-z$]+))?(?:\s+%S\s+([a-z$]+))?$`)
var precRE = regexp.MustCompile(`^%(L|R|NA)\s+([a-z]+)$`)

type node int

func (n node) SourceRange() status.SourceRange {
	return status.SourceRange{Filename: "input", Line: int(n)}
}

func parseGrammar(input string) (*Grammar, error) {
	index := make(map[rune]Sym)
	var symbols []string
	index[0] = EOI
	symbols = append(symbols, "EOI")
	sym := func(r rune) Sym {
		if r == '$' {
			return EOI
		}
		if _, ok := index[r]; !ok {
			index[r] = Sym(len(index))
			symbols = append(symbols, fmt.Sprintf("%c", r))
		}
		return index[r]
	}
	for _, c := range input {
		if c >= 'a' && c <= 'z' {
			sym(c)
		}
	}

	scanner := bufio.NewScanner(bytes.NewReader([]byte(strings.Replace(input, ";", "\n", -1))))
	ret := &Grammar{
		Terminals: len(index),
		Inputs:    []Input{{Nonterminal: sym('S'), Eoi: true}},
		Origin:    node(0),
	}
	var action int
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if match := ruleRE.FindStringSubmatch(line); match != nil {
			rule := Rule{
				LHS:    sym(rune(match[1][0])),
				Action: action,
				Origin: node(action),
			}
			action++
			for _, r := range match[2] {
				if r == '^' {
					ret.Markers = []string{"greedy"}
					rule.RHS = append(rule.RHS, Marker(0))
					continue
				}
				rule.RHS = append(rule.RHS, sym(r))
			}
			for _, r := range match[3] {
				rule.Precedence = sym(r)
			}
			for _, r := range match[4] {
				rule.Reduce = append(rule.Reduce, sym(r))
			}
			for _, r := range match[5] {
				rule.Shift = append(rule.Shift, sym(r))
			}
			ret.Rules = append(ret.Rules, rule)
			continue
		}
		if match := precRE.FindStringSubmatch(line); match != nil {
			var term []Sym
			for _, r := range match[2] {
				term = append(term, sym(r))
			}
			switch match[1] {
			case "NA":
				ret.Precedence = append(ret.Precedence, Precedence{Associativity: NonAssoc, Terminals: term})
				continue
			case "L":
				ret.Precedence = append(ret.Precedence, Precedence{Associativity: Left, Terminals: term})
				continue
			case "R":
				ret.Precedence = append(ret.Precedence, Precedence{Associativity: Right, Terminals: term})
				continue
			}
		}
		return nil, fmt.Errorf("cannot parse `%v`", line)
	}
	if sym, ok := index['N']; ok {
		ret.Inputs = append(ret.Inputs, Input{Nonterminal: sym, Eoi: false})
	}
	ret.Symbols = symbols
	return ret, nil
}
