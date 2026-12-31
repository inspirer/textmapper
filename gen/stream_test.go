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
		path := filepath.Join(t.TempDir(), "s.tm")
		if err := os.WriteFile(path, []byte(fmt.Sprintf(streamGrammar, tc.lang, tc.opts, tc.typ)), 0o644); err != nil {
			t.Fatal(err)
		}
		w := &mapWriter{content: make(map[string]string)}
		if _, err := gen.GenerateFile(context.Background(), path, w, gen.Options{}); err != nil {
			t.Fatalf("%v: %v", tc.lang, err)
		}
		var all strings.Builder
		for _, content := range w.content {
			all.WriteString(content)
		}
		if strings.Contains(all.String(), "line() ") {
			t.Errorf("%v: the token stream returns a line that the lexer does not know", tc.lang)
		}
		for _, want := range tc.want {
			if !strings.Contains(all.String(), want) {
				t.Errorf("%v: the generated code does not contain %q", tc.lang, want)
			}
		}
	}
}
