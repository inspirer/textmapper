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

// Rules that end with nullable symbols need a fix of their locations in applyRule, even when no
// rule of the grammar has a semantic action. (C++ parsers do not support fixWhitespace.)
const fixWhitespaceGrammar = `language fixws(%v);

lang = "fixws"
%v
eventBased = true
fixWhitespace = true

:: lexer

WS: /[ \t\r\n]+/ (space)
Id: /[a-z]+/
';': /;/
',': /,/

:: parser

input -> Input :
    Stmt+ ;

Stmt -> Stmt :
    Id Opt ';' Opt ;

Opt :
    %%empty
  | ','
;
`

func TestTrailingWhitespaceFix(t *testing.T) {
	tests := []struct {
		lang, opts, call string
	}{
		{"go", `package = "example.com/fixws"`, "fixTrailingWS(lhs, stack[len(stack)-4:])"},
		{"ts", ``, "fixTrailingWS(lhs, stack.slice(stack.length - 4))"},
		{"rust", ``, "fix_trailing_ws(lhs, &stack[n - 4..]);"},
	}
	for _, tc := range tests {
		path := filepath.Join(t.TempDir(), "fixws.tm")
		if err := os.WriteFile(path, []byte(fmt.Sprintf(fixWhitespaceGrammar, tc.lang, tc.opts)), 0o644); err != nil {
			t.Fatal(err)
		}
		w := &mapWriter{content: make(map[string]string)}
		if _, err := gen.GenerateFile(context.Background(), path, w, gen.Options{}); err != nil {
			t.Fatalf("%v: %v", tc.lang, err)
		}
		var found bool
		for _, content := range w.content {
			found = found || strings.Contains(content, tc.call)
		}
		if !found {
			t.Errorf("%v: the generated parser does not call %q", tc.lang, tc.call)
		}
	}
}
