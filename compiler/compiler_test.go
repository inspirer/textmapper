package compiler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/grammar"
	"github.com/inspirer/textmapper/lalr"
	"github.com/inspirer/textmapper/parsers/parsertest"
	"github.com/inspirer/textmapper/parsers/tm"
	"github.com/inspirer/textmapper/parsers/tm/ast"
	"github.com/inspirer/textmapper/parsers/tm/selector"
	"github.com/inspirer/textmapper/status"
	"github.com/inspirer/textmapper/syntax"
	"github.com/inspirer/textmapper/util/diff"
	"github.com/inspirer/textmapper/util/dump"
)

var testFiles = []string{
	"lexer.tmerr",
	"opts.tmerr",
	"opts_ok.tmerr",
	"parser.tmerr",
	"parser_confl.tmerr",
	"noinput.tmerr",
	"inline_input.tmerr",
	"templ_input.tmerr",
	"badinput.tmerr",
	"backtrack.tmerr",
	"set.tmerr",
	"set2.tmerr",
	"conflict1.tmerr",
	"lr0.tmerr",
	"greedy.tmerr",
	"inject.tmerr",
	"flexmode.tmerr",
	"max_la.tmerr",
	"disabled_syntax.tmerr",
	"expansion_limit.tmerr",
	"shift_reduce.tmerr",
	"shift_reduce_tokens.tmerr",
	"shift_reduce_unused.tmerr",
	"nested_lookaheads.tmerr",
}

func TestErrors(t *testing.T) {
	ctx := context.Background()
	for _, file := range testFiles {
		content, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Errorf("cannot read %v: %v", file, err)
			continue
		}

		inp := string(content)
		pt := parsertest.New(t, file, inp)

		var want []string
		for _, line := range strings.Split(inp, "\n") {
			const prefix = "# err: "
			switch {
			case strings.HasPrefix(line, prefix):
				want = append(want, line[len(prefix):])
			case line == "# err:":
				want = append(want, "")
			}
		}

		var got []string
		_, err = Compile(ctx, file, pt.Source(), Params{})
		if err != nil {
			s := status.FromError(err)
			s.Sort()
			for _, e := range s {
				pt.Consume(t, e.Origin.Offset, e.Origin.EndOffset)
				got = append(got, e.Msg)
			}
		}
		pt.Done(t, nil)
		if diff := diff.LineDiff(strings.Join(want, "\n"), strings.Join(got, "\n")); diff != "" {
			t.Errorf("%v: errors diff\n--- want\n+++ got\n%v\n", file, diff)
			break
		}
	}
}

var modelFiles = []string{
	"model1.tm",
}

func TestSourceModel(t *testing.T) {
	ctx := context.Background()
	for _, file := range modelFiles {
		content, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Errorf("cannot read %v: %v", file, err)
			continue
		}

		tree, err := ast.Parse(ctx, file, string(content), tm.StopOnFirstError)
		if err != nil {
			t.Errorf("%v: parsing failed with %v", file, err)
			continue
		}
		file := ast.File{Node: tree.Root()}

		var s status.Status

		opts := newOptionsParser(&s)
		opts.parseFrom(file)

		resolver := newResolver(&s)

		lexer := newLexerCompiler(opts.out, resolver, &s)
		lexer.compile(file)

		c := newCompiler(file, opts.out, lexer.out, resolver, Params{}, &s)
		c.compileParser(file)

		if s.Err() != nil {
			t.Errorf("compilation failure %v", s.Err())
			continue
		}

		want := strings.TrimPrefix(tree.Root().Child(selector.Templates).Text(), "%%")
		var b strings.Builder
		b.WriteString("\n\n")
		for _, nt := range c.out.Parser.Nonterms {
			writeNonterm(nt, &b)
		}
		got := b.String()

		if diff := diff.LineDiff(want, got); diff != "" {
			t.Errorf("The in-file syntax model differs from the compiled one.\n--- %v\n+++ %v (compiled)\n%v", file, file, diff)
		}
	}
}

func writeNonterm(nt *syntax.Nonterm, b *strings.Builder) {
	b.WriteString(nt.Name)
	if len(nt.Params) > 0 {
		fmt.Fprintf(b, "<%v unsubstituted parameters>", len(nt.Params))
	}
	b.WriteString(" :\n")
	if nt.Value.Kind == syntax.Choice {
		for i, sub := range nt.Value.Sub {
			if i > 0 {
				fmt.Fprintf(b, "| %v\n", sub)
			} else {
				fmt.Fprintf(b, "  %v\n", sub)
			}
		}
		b.WriteString(";\n\n")
	} else {
		fmt.Fprintf(b, "  %v ;\n\n", nt.Value)
	}
}

var debugFiles = []struct {
	file   string
	params Params
}{
	{file: "debug.tm", params: Params{DebugTables: true}},
	{file: "debug_conflicts.tm", params: Params{DebugConflicts: true}},
}

func TestDebugInfo(t *testing.T) {
	ctx := context.Background()
	for _, tc := range debugFiles {
		file, params := tc.file, tc.params
		content, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Errorf("cannot read %v: %v", file, err)
			continue
		}

		tree, err := ast.Parse(ctx, file, string(content), tm.StopOnFirstError)
		if err != nil {
			t.Errorf("%v: parsing failed with %v", file, err)
			continue
		}

		g, err := Compile(ctx, file, string(content), params)
		if err != nil {
			t.Errorf("%v: compilation failed with %v", file, err)
			continue
		}

		want := strings.TrimPrefix(tree.Root().Child(selector.Templates).Text(), "%%")
		var b strings.Builder
		b.WriteString("\n\n")
		for _, info := range g.Parser.Tables.DebugInfo {
			if params.DebugTables {
				info = strings.ReplaceAll(info, "•", "_")
			}
			b.WriteString(info)
			b.WriteByte('\n')
		}
		got := b.String()

		if diff := diff.LineDiff(want, got); diff != "" {
			t.Errorf("The in-file debug info does not match the produced one.\n--- %v\n+++ %v (produced)\n%v", file, file, diff)
			if params.DebugTables {
				t.Logf("Run (cd compiler/testdata; go run ../../cmd/textmapper/*.go debug --tables %v >> %v) to regenerate.", file, file)
			}
		}
	}
}

func TestArgRef(t *testing.T) {
	header := `
		language medium(cc);

		namespace = "medium"

		:: lexer

		KW_A: /a/
		KW_B: /b/
		KW_C: /c/
		KW_D: /d/
		',': /,/

		:: parser

		%input Z;

		a {std::string}: KW_A;
		b {int}: KW_B;
		c {int*}: KW_C;
		d {double}: KW_D;
	`

	testCases := []struct {
		input string
		// If not provided, default to the start symbol "Z".
		symbol    string
		want      [][]string
		wantMulti [][][]string
	}{
		// Section: Optional.
		{
			input: "Z: a? {};",
			want:  [][]string{{`$1[a]?`}},
		},
		{
			input: `Z: c b?;`,
			// No arg refs are collected because there are no semantic actions.
			want: [][]string{},
		},
		{
			input: `Z: (a b)? {};`,
			want:  [][]string{{`$1[a]?`, `$2[b]?`}},
		},
		// Mid rule.
		{
			input: `Z: b? {} c;`,
			// Only b is collected because c is after the mid rule.
			want: [][]string{{`$1[b]?`}},
		},
		// Mid rule and semantic action.
		{
			input: `Z: b? {} c {};`,
			// For the mid rule, only b is collected; for the semantic action, both b and c are collected.
			want: [][]string{{`$1[b]?`}, {`$1[b]?`, `$2[c]`}},
		},
		// Duplicate symbol names.
		{
			input: `Z: (a a)? {};`,
			want:  [][]string{{`$1[a]?`, `$2[a]?`}},
		},
		// Duplicate symbol names.
		{
			input: `Z: a? a {};`,
			want:  [][]string{{`$1[a]?`, `$2[a]`}},
		},
		// Optional terminal.
		{
			input: `Z: KW_A? {};`,
			want:  [][]string{{`$1[KW_A]?`}},
		},
		// With state marker.
		{
			input: `Z: a? .my_state b {};`,
			want:  [][]string{{`$1[a]?`, `$2[b]`}},
		},
		// Section: List
		{
			input: `Z: a+ {};`,
			want:  [][]string{{`$1[a_list]`}},
		},
		{
			input: `Z: a* {};`,
			want:  [][]string{{`$1[a_optlist]`}},
		},
		// List with separator.
		{
			input: `Z: (a separator ',')+ {};`,
			want:  [][]string{{`$1[a_list_Comma_separated]`}},
		},
		// List with separator.
		{
			input: `Z: (a separator ',')* {};`,
			want:  [][]string{{`$1[a_list_Comma_separatedopt]`}},
		},
		// List of terminals.
		{
			input: `Z: KW_A+ {};`,
			want:  [][]string{{`$1[KWA_list]`}},
		},
		// Semantic action inside list.
		{
			input:  `Z: ( a {} )+ {};`,
			symbol: "a_list",
			want:   [][]string{{`$1[a]`}},
		},
		// Section: Alternating group.
		{
			input: `Z: (a | b) {};`,
			want:  [][]string{{`$1[a]?`, `$2[b]?`}},
		},
		{
			// Commands in alternating groups.
			// cmd1 only has access to b, and cmd2 only has access to c. cmd has access to all a, b, and
			// c.
			input: `Z: a ( b {cmd1} | c {cmd2} ) {cmd3};`,
			wantMulti: [][][]string{
				// cmd1
				{{`$2[b]?`}, {`$1[a]`, `$2[b]?`, `$3[c]?`}},
				// cmd2
				{{`$3[c]?`}, {`$1[a]`, `$2[b]?`, `$3[c]?`}},
			},
		},
		// Terminals in alternating group.
		{
			input: `Z: (KW_A | KW_B) {};`,
			want:  [][]string{{`$1[KW_A]?`, `$2[KW_B]?`}},
		},
		// Section: Nested syntax extensions.
		{
			input: `Z: (a? | b) {};`,
			want:  [][]string{{`$1[a]?`, `$2[b]?`}},
		},
		{
			input: `Z: (a+ | b*) {};`,
			want:  [][]string{{`$1[a_list]?`, `$2[b_optlist]?`}},
		},
		{
			// Nested choice inside a list
			input: `Z: ( a {cmd1} | b {cmd2} )+ {cmd3};`,
			want:  [][]string{{`$1[Z$1]`}},
		},
		{
			// List inside nested choice
			input: `Z: (a+ {cmd1} | (b{cmd2})* ) {};`,
			wantMulti: [][][]string{
				// (a+ {cmd1}) {};
				{{`$1[a_list]?`}, {`$1[a_list]?`, `$2[b_optlist]?`}},
				// b{cmd2}* {};
				{{`$1[a_list]?`, `$2[b_optlist]?`}},
			},
		},
		{
			input: `Z: (a? b)+ {};`,
			want:  [][]string{{`$1[Z$1]`}},
		},
		{
			input: `Z: (a | b)* {};`,
			want:  [][]string{{`$1[Z$1]`}},
		},
		// Section: Set.
		{
			input: `Z: set(KW_A | KW_B) {};`,
			want:  [][]string{{`$1[setof_KW_A_or_KW_B]`}},
		},
	}

	for _, tc := range testCases {
		input := header + tc.input
		parsed, err := parseToGrammar(input)

		if err != nil {
			t.Fatalf("cannot parse %q: %v", input, err)
		}

		nts := parsed.Parser.Nonterms

		var sym string
		if tc.symbol != "" {
			sym = tc.symbol
		} else {
			sym = "Z"
		}
		nt := getNt(nts, sym)
		if nt == nil {
			t.Fatalf("cannot find the start symbol Z")
		}
		rules := []*syntax.Expr{nt.Value}
		if nt.Value.Kind == syntax.Choice {
			rules = nt.Value.Sub
		}

		for i, rule := range rules {
			got := gotArgRefs(rule, parsed)
			var want string
			if tc.wantMulti != nil {
				want = fmt.Sprintf("%+v", tc.wantMulti[i])
			} else {
				want = fmt.Sprintf("%+v", tc.want)
			}
			if got != want {
				t.Errorf("got %v, want %v for input %q", got, want, tc.input)
			}
		}
	}
}

// TestArgRefTemplates checks that semantic actions refer to the instantiated nonterminals of
// templates, which have their own indices (and types).
func TestArgRefTemplates(t *testing.T) {
	input := `
		language medium(cc);

		namespace = "medium"

		:: lexer

		KW_A: /a/
		KW_B: /b/

		:: parser

		%input Z;

		%flag F;

		Z: T<+F> a b { } W<~F> W<+F> c? { } ;

		T<F> {double}: [F] KW_A | [!F] KW_B ;
		a {std::string}: KW_A ;
		b {int}: KW_B ;
		c {bool}: KW_A ;

		W<F> {char}: T a { } ;
	`
	g, err := parseToGrammar(input)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range g.Parser.Rules {
		act := g.Parser.Actions[r.Action]
		if act.Code == "" || act.Vars == nil {
			continue
		}
		var refs []string
		for pos := 1; pos < act.Vars.MaxPos; pos++ {
			ref, ok := act.Vars.ArgRefs[pos]
			if !ok {
				continue
			}
			refs = append(refs, fmt.Sprintf("$%v[%v %v]", pos, g.Syms[ref.Symbol].Name, act.Vars.Types[pos]))
		}
		got = append(got, fmt.Sprintf("%v => %v", g.RuleString(*r), strings.Join(refs, " ")))
	}
	want := []string{
		"Z : T_F a b Z$1 W W_F c => $1[T_F double] $2[a std::string] $3[b int] $4[W char] $5[W_F char] $6[c bool]",
		"Z : T_F a b Z$1 W W_F => $1[T_F double] $2[a std::string] $3[b int] $4[W char] $5[W_F char] $6[c bool]",
		"W : T a => $1[T double] $2[a std::string]",
		"W_F : T_F a => $1[T_F double] $2[a std::string]",
		"Z$1 : => $1[T_F double] $2[a std::string] $3[b int]",
	}
	if diff := diff.LineDiff(strings.Join(want, "\n"), strings.Join(got, "\n")); diff != "" {
		t.Errorf("ArgRefs mismatch (-want +got):\n%v", diff)
	}
}

func TestArgRefTemplatesWithConditionalList(t *testing.T) {
	input := `
		language notebook(go);

		package = "notebook"

		:: lexer

		Line: /a/
		Separator: /b/

		:: parser

		%input file;

		file: cell<~with_separator>? cell<+with_separator>* ;

		cell<flag with_separator>:
			([!with_separator] Line+ | [with_separator] Separator Line*) {
				_ = ${first().offset}
				_ = ${last().endoffset}
			} ;
	`
	if _, err := parseToGrammar(input); err != nil {
		t.Fatal(err)
	}
}

// TestArgRefTemplatesWithPrunedNonterm checks semantic actions that can see a nonterminal which
// has no instances at all because all the references to it were pruned by conditions.
func TestArgRefTemplatesWithPrunedNonterm(t *testing.T) {
	for _, header := range []string{`language medium(go); package = "medium"`, `language medium(cc); namespace = "medium"`} {
		input := header + `

			:: lexer

			KW_A: /a/
			KW_B: /b/

			:: parser

			%input Z;

			%flag F;

			Z {int}: T<+F> { } ;

			T<F> {int}: ([!F] X | [F] KW_A) { } ;

			X {char}: KW_B ;
		`
		g, err := parseToGrammar(input)
		if err != nil {
			t.Fatalf("%v: %v", header, err)
		}
		var got []string
		for _, r := range g.Parser.Rules {
			act := g.Parser.Actions[r.Action]
			if act.Vars == nil {
				continue
			}
			var refs []string
			for pos := 1; pos < act.Vars.MaxPos; pos++ {
				ref, ok := act.Vars.ArgRefs[pos]
				if !ok {
					continue
				}
				name := "-"
				if ref.Symbol >= 0 {
					name = g.Syms[ref.Symbol].Name
				}
				refs = append(refs, fmt.Sprintf("$%v[%v %v]", pos, name, act.Vars.Types[pos]))
			}
			got = append(got, fmt.Sprintf("%v => %v", g.RuleString(*r), strings.Join(refs, " ")))
		}
		want := []string{
			"Z : T_F => $1[T_F int]",
			"T_F : KW_A => $1[- ] $2[KW_A ]",
		}
		if diff := diff.LineDiff(strings.Join(want, "\n"), strings.Join(got, "\n")); diff != "" {
			t.Errorf("%v: ArgRefs mismatch (-want +got):\n%v", header, diff)
		}
	}
}

// A convenience function to parse a grammar string and return the corresponding model.
func parseToGrammar(content string) (*grammar.Grammar, error) {
	ctx := context.Background()
	filename := "test.tm"
	_, err := ast.Parse(ctx, filename, content, tm.StopOnFirstError)
	if err != nil {
		return nil, fmt.Errorf("%v: parsing failed with %v", filename, err)
	}

	return Compile(ctx, filename, content, Params{DebugTables: true})
}

func getNt(nts []*syntax.Nonterm, name string) *syntax.Nonterm {
	for _, nt := range nts {
		if nt.Name == name {
			return nt
		}
	}
	return nil
}

func serializeArgRef(ref syntax.ArgRef, grammar *grammar.Grammar) string {
	ret := fmt.Sprintf("$%v[%v]", ref.Pos, grammar.Syms[ref.Symbol].Name)
	if ref.Optional {
		ret += "?"
	}
	return ret
}

func serializeArgRefs(refs map[int]syntax.ArgRef, grammar *grammar.Grammar) string {
	var keys []int
	for k := range refs {
		keys = append(keys, k)
	}
	sort.Ints(keys)

	var ret []string
	for _, pos := range keys {
		ret = append(ret, serializeArgRef(refs[pos], grammar))
	}
	return "[" + strings.Join(ret, " ") + "]"
}

func gotArgRefs(e *syntax.Expr, grammar *grammar.Grammar) string {
	var collected []map[int]syntax.ArgRef
	e.ForEach(syntax.Command, func(e *syntax.Expr) {
		if e.CmdArgs != nil && e.CmdArgs.ArgRefs != nil {
			collected = append(collected, e.CmdArgs.ArgRefs)
		}
	})

	var ret []string
	for _, argRefs := range collected {
		ret = append(ret, serializeArgRefs(argRefs, grammar))
	}
	return "[" + strings.Join(ret, " ") + "]"
}

func TestNamedSets(t *testing.T) {
	const pre = `
language test(go);
:: lexer
'x': /x/
'y': /y/
'+': /\+/
error:
:: parser
`
	tests := []struct {
		grammar string
		want    []string
	}{
		{
			// Other names for a set, some of them are used before the set is declared.
			grammar: `
input : 'x' 'y' ;
%generate Early = set(Earlier);
%generate Earlier = set((Main));
%generate Main = set('x' | 'y');
%generate Late = set(Main);
%generate NotX = set(Early & ~'x');
%generate NotY = set(EarlyX & ~'y');
%generate EarlyX = set(OnlyX);
%generate OnlyX = set('x');
%generate Self = set(Self);
`,
			want: []string{
				"Early: set(CHAR_X | CHAR_Y) = 'x' 'y'",
				"Earlier: set(CHAR_X | CHAR_Y) = 'x' 'y'",
				"Main: set(CHAR_X | CHAR_Y) = 'x' 'y'",
				"Late: set(CHAR_X | CHAR_Y) = 'x' 'y'",
				"NotX: set((CHAR_X | CHAR_Y) & ~(CHAR_X)) = 'y'",
				"NotY: set(CHAR_X & ~(CHAR_Y)) = 'x'",
				"EarlyX: set(CHAR_X) = 'x'",
				"OnlyX: set(CHAR_X) = 'x'",
				"Self: set(EOI & ~EOI) =",
				"afterErr: set(follow ERROR) =",
			},
		},
		{
			// The rules of all inputs matter.
			grammar: `
%input list, sum;
%generate StartOfSum = set(first sum);
%generate AfterX = set(follow 'x');
list : 'x' 'y' | list 'x' 'y' ;
sum : set(first sign) 'x' '+' | error 'y' ;
sign : '+' 'y' ;
`,
			want: []string{
				"StartOfSum: set(first sum) = '+' error",
				"AfterX: set(follow CHAR_X) = 'y' '+'",
				"afterErr: set(follow ERROR) = 'y'",
			},
		},
		{
			// No input consumes the whole file.
			grammar: `
%input sum no-eoi;
%generate StartOfSum = set(first sum);
%generate AfterSign = set(follow sign);
sum : sign? 'x' | error 'y' ;
sign : '+' ;
`,
			want: []string{
				"StartOfSum: set(first sum) = 'x' '+' error",
				"AfterSign: set(follow sign) = 'x'",
				"afterErr: set(follow ERROR) = 'y'",
			},
		},
	}
	for _, tc := range tests {
		g, err := Compile(t.Context(), "test.tm", pre+tc.grammar, Params{})
		if err != nil {
			t.Errorf("Compile(%v) failed: %v", tc.grammar, err)
			continue
		}
		var got []string
		for _, set := range g.Sets {
			var sb strings.Builder
			fmt.Fprintf(&sb, "%v: %v =", set.Name, set.Expr)
			for _, sym := range set.Terminals {
				sb.WriteString(" " + g.Syms[sym].Name)
			}
			got = append(got, sb.String())
		}
		if diff := dump.Diff(tc.want, got); diff != "" {
			t.Errorf("Compile(%v) produced sets diff (-want +got):\n%v", tc.grammar, diff)
		}
	}
}

func TestIELR(t *testing.T) {
	const grammar = `
		language ielr(go);
		%s

		:: lexer

		'a': /a/
		'b': /b/
		'e': /e/

		:: parser

		%%input S;

		S : 'a' E 'a' | 'b' E 'b' | 'a' F 'b' | 'b' F 'a' ;
		E : 'e' ;
		F : 'e' ;
	`
	for _, tc := range []struct {
		option    string
		wantErr   string
		wantState string
	}{
		{"", "conflicts: 0 shift/reduce and 2 reduce/reduce", ""},
		{"ielr = false", "conflicts: 0 shift/reduce and 2 reduce/reduce", ""},
		{"ielr = 1", "bool is expected", ""},
		{"ielr = true", "", `state 14 (from 2 on 'e', copy of 3)
	E: 'e' _ { reduce to E lookahead ['b'] }
	F: 'e' _ { reduce to F lookahead ['a'] }
`},
	} {
		g, err := Compile(t.Context(), "ielr.tm", fmt.Sprintf(grammar, tc.option), Params{DebugTables: true})
		if tc.wantErr != "" {
			if !slices.ContainsFunc(status.FromError(err), func(e *status.Error) bool { return e.Msg == tc.wantErr }) {
				t.Errorf("Compile(%q) = %v, want: %v", tc.option, err, tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("Compile(%q) failed with %v", tc.option, err)
			continue
		}
		if got := strings.Join(g.Parser.Tables.DebugInfo, "\n"); !strings.Contains(got, tc.wantState) {
			t.Errorf("Compile(%q) produced:\n%v\nwant:\n%v", tc.option, got, tc.wantState)
		}
	}
}

func TestMinimizeDFA(t *testing.T) {
	// Helper to extract symbol names
	symbolNames := func(syms []grammar.Symbol) []string {
		var names []string
		for _, s := range syms {
			names = append(names, s.Name)
		}
		return names
	}

	printTransitions := func(name string, tables *lalr.Tables, symbols []string) string {
		var b strings.Builder
		fmt.Fprintf(&b, "Transitions for %s (States: %v):\n", name, tables.NumStates)
		for i := 0; i < len(tables.Goto)-1; i++ {
			min := tables.Goto[i]
			max := tables.Goto[i+1]
			symbolName := "UNKNOWN"
			if i < len(symbols) {
				symbolName = symbols[i]
			}
			for i := min; i < max; i += 2 {
				from := tables.FromTo[i]
				to := tables.FromTo[i+1]
				fmt.Fprintf(&b, "  State %d -> State %d on symbol '%s'\n", from, to, symbolName)
			}
		}
		return b.String()
	}

	testCases := []struct {
		name    string
		grammar string
		wantOff string
		wantOn  string
	}{
		{
			name: "grammarSet",
			grammar: `
language test_set(go);
%v
:: lexer

a: /a/
b: /b/
c: /c/
d: /d/

:: parser

input: a (set(~(d | eoi | invalid_token)))* d;
`,
			wantOff: `Transitions for grammarSet (minimize OFF) (States: 10):
  State 8 -> State 9 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 2 -> State 3 on symbol 'a'
  State 2 -> State 4 on symbol 'b'
  State 2 -> State 5 on symbol 'c'
  State 2 -> State 6 on symbol 'd'
  State 0 -> State 8 on symbol 'input'
  State 2 -> State 7 on symbol 'setof_not_D_or_EOI_or_INVALID_TOKEN'
  State 1 -> State 2 on symbol 'setof_not_D_or_EOI_or_INVALID_TOKEN_optlist'
`,
			wantOn: `Transitions for grammarSet (minimize ON) (States: 8):
  State 6 -> State 7 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 2 -> State 3 on symbol 'a'
  State 2 -> State 3 on symbol 'b'
  State 2 -> State 3 on symbol 'c'
  State 2 -> State 4 on symbol 'd'
  State 0 -> State 6 on symbol 'input'
  State 2 -> State 5 on symbol 'setof_not_D_or_EOI_or_INVALID_TOKEN'
  State 1 -> State 2 on symbol 'setof_not_D_or_EOI_or_INVALID_TOKEN_optlist'
`,
		},
		{
			name: "grammarChoice",
			grammar: `
language test_choice(go);
%v
:: lexer

a: /a/
b: /b/
c: /c/
d: /d/

:: parser

input: a c d | b c d;
`,
			wantOff: `Transitions for grammarChoice (minimize OFF) (States: 9):
  State 7 -> State 8 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 0 -> State 2 on symbol 'b'
  State 1 -> State 3 on symbol 'c'
  State 2 -> State 4 on symbol 'c'
  State 3 -> State 5 on symbol 'd'
  State 4 -> State 6 on symbol 'd'
  State 0 -> State 7 on symbol 'input'
`,
			wantOn: `Transitions for grammarChoice (minimize ON) (States: 6):
  State 4 -> State 5 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 0 -> State 1 on symbol 'b'
  State 1 -> State 2 on symbol 'c'
  State 2 -> State 3 on symbol 'd'
  State 0 -> State 4 on symbol 'input'
`,
		},
		{
			name: "lookaheadReduce",
			grammar: `
language lookahead_reduce(go);
%v
:: lexer
a: /a/
b: /b/
c: /c/
d: /d/
x: /x/
y: /y/

:: parser
input: a R1 c | a R2 d ;
R1: x y ;
R2: x y ;`,
			wantOff: `Transitions for lookaheadReduce (minimize OFF) (States: 10):
  State 8 -> State 9 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 3 -> State 6 on symbol 'c'
  State 4 -> State 7 on symbol 'd'
  State 1 -> State 2 on symbol 'x'
  State 2 -> State 5 on symbol 'y'
  State 0 -> State 8 on symbol 'input'
  State 1 -> State 3 on symbol 'R1'
  State 1 -> State 4 on symbol 'R2'
`,
			wantOn: `Transitions for lookaheadReduce (minimize ON) (States: 9):
  State 7 -> State 8 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 3 -> State 6 on symbol 'c'
  State 4 -> State 6 on symbol 'd'
  State 1 -> State 2 on symbol 'x'
  State 2 -> State 5 on symbol 'y'
  State 0 -> State 7 on symbol 'input'
  State 1 -> State 3 on symbol 'R1'
  State 1 -> State 4 on symbol 'R2'
`,
		},
		{
			name: "emptyGrammar",
			grammar: `
language test_empty(go);
%v
:: lexer
a: /a/

:: parser
input: ;
`,
			wantOff: `Transitions for emptyGrammar (minimize OFF) (States: 3):
  State 1 -> State 2 on symbol 'eoi'
  State 0 -> State 1 on symbol 'input'
`,
			wantOn: `Transitions for emptyGrammar (minimize ON) (States: 3):
  State 1 -> State 2 on symbol 'eoi'
  State 0 -> State 1 on symbol 'input'
`,
		},
		{
			name: "diffType",
			grammar: `
language diff_type(go);
eventBased = true
%v
:: lexer
a: /a/
b: /b/
:: parser
input: a -> Type1 | b -> Type2 ;
Type1: ;
Type2: ;
`,
			wantOff: `Transitions for diffType (minimize OFF) (States: 5):
  State 3 -> State 4 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 0 -> State 2 on symbol 'b'
  State 0 -> State 3 on symbol 'input'
`,
			wantOn: `Transitions for diffType (minimize ON) (States: 5):
  State 3 -> State 4 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 0 -> State 2 on symbol 'b'
  State 0 -> State 3 on symbol 'input'
`,
		},
		{
			name: "diffFlags",
			grammar: `
language diff_flags(go);
eventBased = true
%v
:: lexer
a: /a/
b: /b/
:: parser
input: a -> input/F1 | b -> input/F2 ;
`,
			wantOff: `Transitions for diffFlags (minimize OFF) (States: 5):
  State 3 -> State 4 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 0 -> State 2 on symbol 'b'
  State 0 -> State 3 on symbol 'input'
`,
			wantOn: `Transitions for diffFlags (minimize ON) (States: 5):
  State 3 -> State 4 on symbol 'eoi'
  State 0 -> State 1 on symbol 'a'
  State 0 -> State 2 on symbol 'b'
  State 0 -> State 3 on symbol 'input'
`,
		},
		{
			name: "lookaheadCollision",
			grammar: `
language lookahead_collision(go);
%v
maxLookahead = 2

:: lexer
a: /a/
b: /b/

:: parser
%%expect-rr 2;

input : a R1 | b R2 ;
R1 : (?= S1) | ;
R2 : (?= S2) | ;
S1 : a ;
S2 : a ;
`,
			wantOff: `Transitions for lookaheadCollision (minimize OFF) (States: 15):
  State 11 -> State 14 on symbol 'eoi'
  State 0 -> State 3 on symbol 'a'
  State 1 -> State 5 on symbol 'a'
  State 2 -> State 6 on symbol 'a'
  State 0 -> State 4 on symbol 'b'
  State 0 -> State 11 on symbol 'input'
  State 3 -> State 7 on symbol 'R1'
  State 3 -> State 8 on symbol 'lookahead_S1'
  State 4 -> State 9 on symbol 'R2'
  State 4 -> State 10 on symbol 'lookahead_S2'
  State 1 -> State 12 on symbol 'S1'
  State 2 -> State 13 on symbol 'S2'
`,
			wantOn: `Transitions for lookaheadCollision (minimize ON) (States: 14):
  State 10 -> State 13 on symbol 'eoi'
  State 0 -> State 3 on symbol 'a'
  State 1 -> State 5 on symbol 'a'
  State 2 -> State 6 on symbol 'a'
  State 0 -> State 4 on symbol 'b'
  State 0 -> State 10 on symbol 'input'
  State 3 -> State 7 on symbol 'R1'
  State 3 -> State 8 on symbol 'lookahead_S1'
  State 4 -> State 7 on symbol 'R2'
  State 4 -> State 9 on symbol 'lookahead_S2'
  State 1 -> State 11 on symbol 'S1'
  State 2 -> State 12 on symbol 'S2'
`,
		},
		{
			name: "castMerging",
			grammar: `
language cast_merging(go);
%v
:: lexer
'a': /a/
'b': /b/
'c': /c/
'x' {int}: /x/
'y' {float}: /y/

:: parser
input:
    'a' shared 'c'
  | 'b' shared 'c'
;

shared {float}:
    'x'
  | 'y'
;
`,
			wantOff: `Transitions for castMerging (minimize OFF) (States: 11):
  State 9 -> State 10 on symbol 'eoi'
  State 0 -> State 1 on symbol ''a''
  State 0 -> State 2 on symbol ''b''
  State 5 -> State 7 on symbol ''c''
  State 6 -> State 8 on symbol ''c''
  State 1 -> State 3 on symbol ''x''
  State 2 -> State 3 on symbol ''x''
  State 1 -> State 4 on symbol ''y''
  State 2 -> State 4 on symbol ''y''
  State 0 -> State 9 on symbol 'input'
  State 1 -> State 5 on symbol 'shared'
  State 2 -> State 6 on symbol 'shared'
`,
			wantOn: `Transitions for castMerging (minimize ON) (States: 8):
  State 6 -> State 7 on symbol 'eoi'
  State 0 -> State 1 on symbol ''a''
  State 0 -> State 1 on symbol ''b''
  State 4 -> State 5 on symbol ''c''
  State 1 -> State 2 on symbol ''x''
  State 1 -> State 3 on symbol ''y''
  State 0 -> State 6 on symbol 'input'
  State 1 -> State 4 on symbol 'shared'
`,
		},
		{
			name: "castMerging2",
			grammar: `
language cast_merging2(go);
%v
:: lexer
'a': /a/
'b': /b/
'c': /c/
'x' {int}: /x/

:: parser
input:
    'a' r1 'c'
  | 'b' r2 'c'
;

r1 {float}: 'x' ; // cast int -> float
r2 {float}: 'x' ; // same cast int -> float
`,
			wantOff: `Transitions for castMerging2 (minimize OFF) (States: 11):
  State 9 -> State 10 on symbol 'eoi'
  State 0 -> State 1 on symbol ''a''
  State 0 -> State 2 on symbol ''b''
  State 4 -> State 7 on symbol ''c''
  State 6 -> State 8 on symbol ''c''
  State 1 -> State 3 on symbol ''x''
  State 2 -> State 5 on symbol ''x''
  State 0 -> State 9 on symbol 'input'
  State 1 -> State 4 on symbol 'r1'
  State 2 -> State 6 on symbol 'r2'
`,
			wantOn: `Transitions for castMerging2 (minimize ON) (States: 9):
  State 7 -> State 8 on symbol 'eoi'
  State 0 -> State 1 on symbol ''a''
  State 0 -> State 2 on symbol ''b''
  State 4 -> State 6 on symbol ''c''
  State 1 -> State 3 on symbol ''x''
  State 2 -> State 5 on symbol ''x''
  State 0 -> State 7 on symbol 'input'
  State 1 -> State 4 on symbol 'r1'
  State 2 -> State 4 on symbol 'r2'
`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			compOn, err := Compile(t.Context(), fmt.Sprintf("%s.tm", tc.name), fmt.Sprintf(tc.grammar, "minimizeDFA = true"), Params{})
			if err != nil {
				t.Fatalf("Compile error with DFA minimization on: %v", err)
			}

			parserOn := compOn.Parser
			if parserOn == nil {
				t.Fatalf("Parser is nil")
			}

			compOff, err := Compile(t.Context(), fmt.Sprintf("%s.tm", tc.name), fmt.Sprintf(tc.grammar, "minimizeDFA = false"), Params{})
			if err != nil {
				t.Fatalf("Compile error with DFA minimization off: %v", err)
			}

			parserOff := compOff.Parser
			if parserOff == nil {
				t.Fatalf("Parser is nil")
			}

			var nameOff, nameOn string
			nameOff = tc.name + " (minimize OFF)"
			nameOn = tc.name + " (minimize ON)"

			offOutput := printTransitions(nameOff, parserOff.Tables, symbolNames(compOff.Syms))
			onOutput := printTransitions(nameOn, parserOn.Tables, symbolNames(compOn.Syms))

			if offOutput != tc.wantOff {
				t.Errorf("DFA minimization OFF mismatch:\n--- want\n+++ got\n%v\n%v", tc.wantOff, offOutput)
			}

			if onOutput != tc.wantOn {
				t.Errorf("DFA minimization ON mismatch:\n--- want\n+++ got\n%v\n%v", tc.wantOn, onOutput)
			}
		})
	}
}

func TestShiftReduce(t *testing.T) {
	tests := []struct {
		name      string
		grammar   string
		wantErr   string
		wantDebug []string
	}{
		{
			name: "token name",
			grammar: `
language test(go);
:: lexer
'i': /if/
'e': /else/
'x': /x/
:: parser
input : stmt ;
stmt : 'i' stmt %shift 'e'
     | 'i' stmt 'e' stmt
     | 'x' ;
`,
			wantDebug: []string{"resolved as shift conflict (next: 'e')"},
		},
		{
			name: "named token set and set expression",
			grammar: `
language test(go);
:: lexer
'x': /x/
'+': /\+/
'-': /-/
'*': /\*/
'/': /\//
:: parser
%generate addOps = set('+' | '-');
%generate mulOps = set('*' | '/');
input : expr ;
expr : 'x'
     | expr '+' expr %reduce addOps %shift mulOps
     | expr '-' expr %reduce addOps %shift set('*' | '/')
     | expr '*' expr %reduce set(addOps | mulOps)
     | expr '/' expr %reduce set(addOps | '*' | '/') ;
`,
			wantDebug: []string{
				"resolved as reduce conflict (next: '+', '-')",
				"resolved as shift conflict (next: '*', '/')",
				"resolved as reduce conflict (next: '+', '-', '*', '/')",
			},
		},
		{
			name: "set expression with first operator and soft keyword reduce",
			grammar: `
language test(go);
:: lexer
'a': /a/
'b': /b/
'c': /c/
:: parser
input : reduce tail? ;
reduce : 'a' %shift set(first tail)
       | 'a' tail ;
tail : 'b' | 'c' ;
`,
			wantDebug: []string{"resolved as shift conflict (next: 'b', 'c')"},
		},
		{
			name: "overrides operator precedence",
			grammar: `
language test(go);
:: lexer
'x': /x/
'+': /\+/
:: parser
%left '+';
input : expr ;
expr : 'x' | expr '+' expr %shift '+' ;
`,
			wantDebug: []string{"resolved as shift conflict (next: '+')"},
		},
		{
			name: "set of a nonterminal used only by the marker",
			grammar: `
language test(go);
:: lexer
'x': /x/
'+': /\+/
:: parser
%left '+';
input : expr ;
expr : 'x' | expr '+' expr %shift set(first tail) ;
tail : '+' expr ;
`,
			wantDebug: []string{"resolved as shift conflict (next: '+')"},
		},
		{
			name: "set in a no-eoi input",
			grammar: `
language test(go);
:: lexer
'x': /x/
'+': /\+/
:: parser
%input expr no-eoi;
%left '+';
expr : 'x' | expr '+' expr %shift set(first tail) | expr tail ;
tail : '+' '+' ;
`,
			wantDebug: []string{"resolved as shift conflict (next: '+')"},
		},
		{
			name: "named set inside another set",
			grammar: `
language test(go);
:: lexer
'x': /x/
'y': /y/
'+': /\+/
'-': /-/
:: parser
%left '+' '-';
%generate startOfTail = set(first tail);
input : 'y'+ expr tail? ;
expr : 'x' | expr '+' expr %shift set(startOfTail | '-') | expr '-' expr ;
tail : '+' ;
`,
			wantDebug: []string{"resolved as shift conflict (next: '+', '-')"},
		},
		{
			name: "equal markers on empty rules",
			grammar: `
language test(go);
:: lexer
'x': /x/
'y': /y/
'z': /z/
:: parser
input : opt 'z' ;
opt : 'x'? %shift set('x' | 'y')
    | 'y'? %shift set('x' | 'y') ;
`,
		},
		{
			name: "unused nonterminals",
			grammar: `
language test(go);
:: lexer
'a': /a/
'b': /b/
:: parser
input : 'a' ;
unused : 'a' %shift set(first helper) | 'a' 'b' | 'b' %shift 'a' ;
helper : 'b' ;
`,
		},
		{
			name: "eoi is never resolved",
			grammar: `
language test(go);
:: lexer
'a': /a/
'b': /b/
:: parser
input : 'a' | T ;
T : input %reduce set(~'a') ;
`,
			wantErr: "shift/reduce conflict (next: eoi)\n    T : input %reduce set(invalid_token | 'b')",
		},
		{
			name: "fail closed on unlisted token",
			grammar: `
language test(go);
:: lexer
'x': /x/
'+': /\+/
'*': /\*/
:: parser
input : expr ;
expr : 'x'
     | expr '+' expr %shift '*'
     | expr '*' expr %reduce set('+' | '*') ;
`,
			wantErr: "shift/reduce conflict (next: '+')",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g, err := Compile(t.Context(), tc.name+".tm", tc.grammar, Params{DebugConflicts: true})
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Compile failed: %v", err)
			}
			debug := strings.Join(g.Parser.Tables.DebugInfo, "\n")
			for _, want := range tc.wantDebug {
				if !strings.Contains(debug, want) {
					t.Errorf("expected debug conflicts to contain %q, got:\n%s", want, debug)
				}
			}
		})
	}
}

func TestNestedLookaheads(t *testing.T) {
	const input = `language test(%v);
recursiveLookaheads = %v
:: lexer
a: /a/
b: /b/
c: /c/
d: /d/
:: parser
input : (?= outer) a b c | (?= !outer) a b ;
outer : a (?= inner) b c | a (?= !inner) b d ;
inner : %v ;
`
	const nested = "test.tm:9:9: lookahead for outer needs a nested lookahead for inner after a, "
	const goOnly = "which is supported when targeting Go only"
	const endless = "test.tm:10:11: lookahead for inner needs its own result at the same position, so it never ends"
	for _, tc := range []struct {
		target    string
		recursive bool
		want      string
	}{
		{"go", true, "<nil>"},
		{"go", false, nested + "set recursiveLookaheads = true"},
		// C++ and TypeScript parsers do not compile with this option, and Rust ignores it.
		{"cc", true, nested + goOnly},
		{"cc", false, nested + goOnly},
		{"ts", true, nested + goOnly},
		{"ts", false, nested + goOnly},
		{"rust", true, nested + goOnly},
		{"rust", false, nested + goOnly},
	} {
		_, err := Compile(t.Context(), "test.tm", fmt.Sprintf(input, tc.target, tc.recursive, "b c"), Params{})
		if got := fmt.Sprint(err); got != tc.want {
			t.Errorf("Compile(%v, recursiveLookaheads = %v) = %v, want: %v", tc.target, tc.recursive, got, tc.want)
		}

		// The option does not help if a lookahead needs itself.
		_, err = Compile(t.Context(), "test.tm", fmt.Sprintf(input, tc.target, tc.recursive, "(?= inner) b c | (?= !inner) b d"), Params{})
		want := endless
		if tc.want != "<nil>" {
			want = tc.want + " (and 1 more error(s))"
		}
		if got := fmt.Sprint(err); got != want {
			t.Errorf("Compile(%v, recursiveLookaheads = %v) = %v, want: %v", tc.target, tc.recursive, got, want)
		}
	}
}

func TestMarkersInComments(t *testing.T) {
	const input = `
language test(go);
:: lexer
a: /a/
b: /b/
c: /c/
d: /d/
e: /e/
f: /f/
g: /g/
h: /h/
i: /i/
ws: / / (space)
:: parser
%left b;
input : (x | y) (a | b | c) | z c ;
x : a %shift b | a b ;
y : b %reduce set(b | c | ws) %prec b %shift set(eoi | a) | b a | b b ;
z : c? %shift set(~a) | c c ;
`
	g, err := Compile(t.Context(), "test.tm", input, Params{})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	var got []string
	for _, rule := range g.Parser.Rules {
		if markers := g.BisonMarkers(rule); markers != "" {
			got = append(got, g.RuleString(*rule), g.ExprString(rule.Value)+markers)
		}
	}
	want := []string{
		"x : a %shift b", "A /* %shift B */",
		"y : b %prec b %shift a %reduce set(b | c)", "B %prec B /* %shift A %reduce set(B | C) */",
		"z : c %shift set(invalid_token | b | c | d | e | f | g | h | ...)", "C /* %shift set(INVALID_TOKEN | B | C | D | E | F | G | H | ...) */",
		"z : %shift set(invalid_token | b | c | d | e | f | g | h | ...)", "%empty /* %shift set(INVALID_TOKEN | B | C | D | E | F | G | H | ...) */",
	}
	if diff := dump.Diff(want, got); diff != "" {
		t.Errorf("rules diff (-want +got):\n%v", diff)
	}
}
