package syntax_test

import (
	"strings"
	"testing"

	"github.com/inspirer/textmapper/syntax"
	"github.com/inspirer/textmapper/util/dump"
)

var setTests = []struct {
	input string
	want  []string
}{
	{`%input A; Z: set(first A); A: ;`, []string{
		"%empty",
	}},
	{`%input A; Z: set(A); A: a b | c;`, []string{
		"a | b | c",
	}},
	{`%input A; Z: set(first A); A: b;`, []string{
		"b",
	}},
	{`%input A; Z: set(first A); A: a b;`, []string{
		"a",
	}},
	{`%input A; Z: set(first A); A: a? b;`, []string{
		"a | b",
	}},
	{`%input A; Z: set(first A); A: B; B: a | B c;`, []string{
		"a",
	}},
	{`%input A; Z: set(first A); A: B; B: a | B c | ;`, []string{
		"a | c",
	}},
	{`%input A; Z: set(last A); A: B; B: a | B c ;`, []string{
		"a | c",
	}},
	{`%input A; Z: set(last A); A: B; B: a | c B ;`, []string{
		"a",
	}},

	// precede and follow
	{`%input A; Z: set(precede a); A: B; B: c | B a ;`, []string{
		"a | c",
	}},
	{`%input A; Z: set(precede a); A: B; B: c d | B a ;`, []string{
		"a | d",
	}},
	{`%input A; Z: set(precede a); A: B; B: c d | a ;`, []string{
		"%empty",
	}},
	{`%input A; Z: set(precede a); A: B b; B: c d | A a ;`, []string{
		"b",
	}},
	{`%input A; Z: set(precede a); A: B b?; B: c d | A a ;`, []string{
		"a | b | d",
	}},

	// unions
	{`%input A; Z: set(B | C); A: B b C; B: c d | a ; C : x y;`, []string{
		"c | d | a | x | y",
	}},
	{`%input A; Z: set(last B | first C); A: B b C; B: c d | a ; C : x y;`, []string{
		"d | a | x",
	}},
	{`%input A; Z: set(last B | first C); A: B b C; B: c d | a ; C : x? y;`, []string{
		"d | a | x | y",
	}},

	// unused productions
	{`%input input; %generate follow_c = set(follow c); input: c foo d set(follow_c); foo: a; %generate first_of_bar = set(unused_bar); unused_bar: c b d;`, []string{
		"a",
		"",
		"a",
	}},

	// productions of other inputs
	{`%input A; %input B; %generate follow_d = set(follow d); A: a d b; B: Z; Z: set(first C); C: c d e;`, []string{
		"b | e",
		"c",
	}},
	{`%input A; %input B; %generate precede_b = set(precede b); Z: set(precede C); A: a b; B: x? C; C: y b;`, []string{
		"a | y",
		"x",
	}},
	{`%generate no_inputs = set(first A | follow a | b); A: a a;`, []string{
		"b",
	}},

	// productions mentioned in markers only
	{`%input A; %generate first_c = set(first C); %generate follow_b = set(follow b); A: a %shift set(first_c) | a b e; C: b d;`, []string{
		"b",
		"e",
	}},
	{`%input A; %generate first_c = set(first C); A: a %reduce set(first D); D: d %shift set(first_c) | d c; C: b | c;`, []string{
		"c | b",
	}},

	// intersection
	{`%input A; Z: set(B & C); A: B a C; B: c d | A; C: x y z;`, []string{
		"x | y | z",
	}},
	{`%input A; Z: set(B & C); A: B a C; B: c d | y z; C: x y z;`, []string{
		"y | z",
	}},
	// named sets
	{`%input A; %generate set_a = set(a | b); Z: set(set_a | c); A: a b c;`, []string{
		"a | b",
		"a | b | c",
	}},
	{`%input A; %generate first_c = set(first C); Z: set(first_c | e); A: B+ C; B: a; C: b | d;`, []string{
		"b | d",
		"e | b | d",
	}},
	{`%input A; %generate cycle = set(cycle | a); Z: set(cycle | b); A: a b;`, []string{
		"a",
		"a | b",
	}},

	{`%input A; %generate even = set(a | odd); %generate odd = set(first B | even); Z: set(even & ~a); A: a B; B: b;`, []string{
		"a | b",
		"a | b",
		"b",
	}},
	{`%flag F; %input A; %generate cycle = set(cycle | first B<F=true>); A: set(cycle | b) B<F=true>; B<F>: [F] a | [!F] c;`, []string{
		"a",
		"b | a",
	}},

	// complement
	{`%input A; Z: set(~(last B | first C)); A: B b C; B: c d | a ; C : x? y;`, []string{
		"EOI | b | c",
	}},
	{`%input A; Z: set(~(b | c)); A: a b c d e;`, []string{
		"EOI | a | d | e",
	}},
	{`%input A; A: a b c d e; %generate plain = set(~(d | e)); Z: set(plain & ~b);`, []string{
		"EOI | a | b | c",
		"EOI | a | c",
	}},
	{`%input A; Z: set(A); A: a set(~A) b;`, []string{
		"ERR: input:1:31: set complement cannot transitively depend on itself",
	}},

	// via lookaheads
	{`%input A; Z: set(B); A: (?= B) a | (?= !B) c; B: b;`, []string{
		"b",
	}},
}

func TestSets(t *testing.T) {
	for _, tc := range setTests {
		model, err := parse(tc.input)
		if err != nil {
			t.Errorf("cannot parse %q: %v", tc.input, err)
			continue
		}
		if err := syntax.Instantiate(model); err != nil {
			t.Errorf("cannot instantiate %q: %v", tc.input, err)
			continue
		}
		err = syntax.Expand(model, syntax.DefaultExpandOptions())
		if err != nil {
			t.Errorf("cannot expand %q: %v", tc.input, err)
			continue
		}

		var indices []int
		for i, nt := range model.Nonterms {
			if nt.Value.Kind == syntax.Set {
				indices = append(indices, i)
			}
		}

		parsedNamed := new(syntax.Model)
		initNamedSets(tc.input, parsedNamed, make(map[string]int))
		numNamedSets := len(parsedNamed.Sets)

		if len(indices) == 0 && numNamedSets == 0 {
			t.Errorf("no sets found in %q: %v", tc.input, model.Nonterms)
			continue
		}

		var got []string
		if err := syntax.ResolveSets(model); err != nil {
			got = append(got, "ERR: "+err.Error())
		} else {
			for i := 0; i < numNamedSets; i++ {
				got = append(got, model.Sets[i].String(model))
			}
			for _, i := range indices {
				got = append(got, model.Nonterms[i].Value.String())
			}
		}

		if diff := dump.Diff(tc.want, got); diff != "" {
			t.Errorf("ResolveSets(%v) produced diff (-want +got):\n%s", tc.input, diff)
		}
	}
}

// TestLongSets checks that names and descriptions of sets have a reasonable length. They repeat a
// named set every time it is mentioned, and would otherwise grow exponentially.
func TestLongSets(t *testing.T) {
	a, b := &syntax.TokenSet{Symbol: 1}, &syntax.TokenSet{Symbol: 2}
	set := func(kind syntax.SetOp, sub ...*syntax.TokenSet) *syntax.TokenSet {
		return &syntax.TokenSet{Kind: kind, Sub: sub}
	}
	flat, union, intersection, mixed := set(syntax.Union), set(syntax.Union, a, b), set(syntax.Intersection, a, b), set(syntax.Union, a, b)
	for range 3_000 {
		flat.Sub = append(flat.Sub, a, b)
	}
	for range 15 {
		union = set(syntax.Union, union, union)
		intersection = set(syntax.Intersection, intersection, intersection)
		mixed = set(syntax.Intersection, mixed, set(syntax.Complement, mixed))
	}

	for i, ts := range []*syntax.TokenSet{flat, union, intersection, mixed} {
		model, err := parse(`%input Z; Z: a set(b) a;`)
		if err != nil {
			t.Fatalf("cannot parse the grammar: %v", err)
		}
		model.Sets[0] = ts
		text := ts.String(model)
		if err := syntax.Expand(model, syntax.DefaultExpandOptions()); err != nil {
			t.Fatalf("cannot expand the grammar: %v", err)
		}
		name := model.Nonterms[len(model.Nonterms)-1].Name

		if len(text) < 4_000 || len(text) > 50_000 {
			t.Errorf("#%v: the description has %v characters", i, len(text))
		}
		if !strings.Contains(text, "...") || strings.Contains(text, "... | ...") || strings.Contains(text, "... & ...") {
			t.Errorf("#%v: the description is not cut off properly: %v", i, text[len(text)-100:])
		}
		if len(name) < 4_000 || len(name) > 50_000 {
			t.Errorf("#%v: the name has %v characters", i, len(name))
		}
		if !strings.HasPrefix(name, "setof_a_") || strings.Contains(name, "__") || strings.HasSuffix(name, "_") {
			t.Errorf("#%v: the name is not cut off properly: %v", i, name[len(name)-100:])
		}
	}
}

func TestSetEqual(t *testing.T) {
	const input = `%flag F; %input A; A: a B<F=true>; B<F>: b;
		%generate s0 = set(a | first B<F=true>);
		%generate s1 = set(a | first B<F=true>);
		%generate s2 = set(a | first B<F=false>);
		%generate s3 = set(a | last B<F=true>);
		%generate s4 = set(a & first B<F=true>);
		%generate s5 = set(b | first B<F=true>);
		%generate s6 = set(a);
		%generate s7 = set(s7 | a);
		%generate s8 = set(s8 | a);
		%generate s9 = set(s9 | b);`
	model, err := parse(input)
	if err != nil {
		t.Fatalf("cannot parse %q: %v", input, err)
	}
	sets := model.Sets[:10]
	for i, a := range sets {
		for k, b := range sets {
			want := i == k || i+k == 1 || i+k == 15 && i > 6 && k > 6 // s0 = s1, s7 = s8
			if got := a.Equal(b); got != want {
				t.Errorf("s%v.Equal(s%v) = %v, want %v", i, k, got, want)
			}
		}
	}
}
