package gen_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/gen"
)

func TestTypeScriptLexerWithoutBacktracking(t *testing.T) {
	const grammar = `language t(ts);

:: lexer

WS: /[ \t\r\n]+/ (space)
Id: /[a-z]+/

:: parser

input : Id+ ;
`
	path := filepath.Join(t.TempDir(), "t.tm")
	if err := os.WriteFile(path, []byte(grammar), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &mapWriter{content: make(map[string]string)}
	if _, err := gen.GenerateFile(context.Background(), path, w, gen.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"if (this._offset === this._tokenOffset) {",
		"return tok;",
	} {
		if !strings.Contains(w.content["lexer.ts"], want) {
			t.Errorf("lexer.ts does not contain %q", want)
		}
	}
}
