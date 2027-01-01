package gen_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/gen"
)

// Token streams have to report injected tokens even if none of them are (space) tokens. The values of
// tokens and the current line come from the lexer behind the stream.
const streamGrammar = `language s(%v);

%v
eventBased = true
tokenStream = true
tokenLine = false

:: lexer

WS: /[ \t\r\n]+/ (space)
Num {%v}: /[0-9]+/
';': /;/
invalid_token:

:: parser

%%inject Num -> Num;

input {%[3]v} -> Input :
    Num ';' ;
`

func TestTokenStream(t *testing.T) {
	tests := []struct {
		lang, opts, typ string
		want            []string
	}{
		{"go", `package = "example.com/s"`, "int", []string{
			"value: stream.value(),",
			"func (s *TokenStream) value() any {",
			"stream.flush(p.next)",
			"if uint32(sym.symbol) >= uint32(len(tmReportedTokens)) || !tmReportedTokens[sym.symbol] {",
			"\ttoken.NUM: true,\n",
			"\tcase token.NUM:\n\t\ts.listener(Num, sym.offset, sym.endoffset)\n",
		}},
		{"ts", ``, "number", []string{
			"value: stream.value(),",
			"value() : any {",
			"stream.flush(this._next);",
			"  flush(sym: common.Symbol) : void {\n    if (this._listener === null) {\n      return;\n    }\n    switch (sym.symbol) {\n      case TokenType.NUM:\n        this._listener(listener.NodeType.Num, sym.offset, sym.endoffset);",
		}},
	}
	for _, tc := range tests {
		code := generate(t, fmt.Sprintf(streamGrammar, tc.lang, tc.opts, tc.typ))
		if strings.Contains(code, "line() ") {
			t.Errorf("%v: the token stream returns a line that the lexer does not know", tc.lang)
		}
		for _, want := range tc.want {
			if !strings.Contains(code, want) {
				t.Errorf("%v: the generated code does not contain %q", tc.lang, want)
			}
		}
	}
}

const nestedLookaheadsGrammar = `language s(%v);

%v
eventBased = true
tokenStream = true
recursiveLookaheads = true

:: lexer

WS: /[ \t\r\n]+/ (space)
Id: /[a-z]+/
'(': /\(/
')': /\)/
'=': /=/
'=>': /=>/
invalid_token:

:: parser

input -> Input :
    Expr ;

Expr -> Expr :
    Id
  | (?= StartOfArrow) '(' Id '=' Expr ')' '=>' Expr
  | (?= !StartOfArrow) '(' Expr ')'
;

StartOfArrow :
    '(' Id '=' Expr ')' '=>' ;
`

func TestTokenStreamStack(t *testing.T) {
	tests := []struct {
		lang, opts    string
		next, noStack string
	}{
		{"go", `package = "example.com/s"`, "stream.next(", "stream.next(nil"},
		{"ts", ``, "stream.next(", "stream.next(null"},
		{"rust", ``, "stream.next(Some(", "stream.next(None"},
	}
	for _, tc := range tests {
		code := generate(t, fmt.Sprintf(nestedLookaheadsGrammar, tc.lang, tc.opts))
		// The stack is missing during error recovery only, which this parser does not have.
		if !strings.Contains(code, tc.next) || strings.Contains(code, tc.noStack) {
			t.Errorf("%v: the token stream does not get the stack", tc.lang)
		}
	}
}

func TestRustLookaheadKey(t *testing.T) {
	grammar := fmt.Sprintf(nestedLookaheadsGrammar, "rust", "")
	for _, tc := range []struct{ grammar, want string }{
		// Note: unused_mut is a warning in Rust.
		{grammar, "let key = (offset as u64) | ((end as u64) << 40);\n"},
		{grammar + "\n%%\n\n{{define \"onLookaheadKey\"}}        key |= 1 << 63;\n{{end}}\n",
			"let mut key = (offset as u64) | ((end as u64) << 40);\n        key |= 1 << 63;\n"},
	} {
		if code := generate(t, tc.grammar); !strings.Contains(code, tc.want) {
			t.Errorf("the generated code does not contain %q", tc.want)
		}
	}
}

// generate returns the content of all files generated for a grammar.
func generate(t *testing.T, grammar string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.tm")
	if err := os.WriteFile(path, []byte(grammar), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &mapWriter{content: make(map[string]string)}
	if _, err := gen.GenerateFile(context.Background(), path, w, gen.Options{}); err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, content := range w.content {
		all.WriteString(content)
	}
	return all.String()
}
