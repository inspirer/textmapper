package rust_test

import (
	"context"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/parsers/rust"
	"github.com/inspirer/textmapper/parsers/rust/token"
)

// seedInputs adds the inputs of the lexer and parser tests, without their markers, to a fuzz
// corpus.
func seedInputs(f *testing.F) {
	unmark := strings.NewReplacer("«", "", "»", "", "§", "")
	for _, tc := range lexerTests {
		for _, input := range tc.inputs {
			f.Add(unmark.Replace(input))
		}
	}
	for _, tc := range parseTests {
		for _, input := range tc.inputs {
			f.Add(unmark.Replace(input))
		}
	}
}

// FuzzLexer checks that the lexer covers any input with tokens in order.
func FuzzLexer(f *testing.F) {
	seedInputs(f)
	f.Fuzz(func(t *testing.T, src string) {
		for _, edition := range []rust.Edition{rust.Edition2015, rust.Edition2024} {
			var l rust.Lexer
			l.Init(src)
			l.Edition = edition
			var end int
			for tok := l.Next(); tok != token.EOI; tok = l.Next() {
				s, e := l.Pos()
				if s < end || e < s || e > len(src) || s == e {
					t.Fatalf("%v at %d..%d after a token ending at %d in %q", tok, s, e, end, src)
				}
				end = e
			}
		}
	})
}

// FuzzParser checks that the parser recovers from any input with nodes that cover at least one
// token each and are reported in post-order.
func FuzzParser(f *testing.F) {
	seedInputs(f)
	f.Fuzz(func(t *testing.T, src string) {
		var lastEnd int
		listener := func(nt rust.NodeType, offset, endoffset int) {
			switch {
			case offset < 0 || endoffset > len(src) || offset > endoffset:
				t.Fatalf("%v at %d..%d is out of bounds in %q", nt, offset, endoffset, src)
			case offset == endoffset && nt != rust.SourceFile:
				t.Fatalf("empty %v at %d in %q", nt, offset, src)
			case endoffset < lastEnd:
				t.Fatalf("%v at %d..%d is reported after a node ending at %d in %q", nt, offset, endoffset, lastEnd, src)
			}
			lastEnd = endoffset
		}
		var s rust.TokenStream
		var p rust.Parser
		s.Init(src, listener)
		p.Init(func(se rust.SyntaxError) bool {
			if se.Offset < 0 || se.Endoffset > len(src) || se.Offset > se.Endoffset {
				t.Fatalf("syntax error at %d..%d is out of bounds in %q", se.Offset, se.Endoffset, src)
			}
			return true
		}, listener)
		p.Parse(context.Background(), &s)
	})
}
