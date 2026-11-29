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

// Flags can be set on mapped tokens only, and the listener still has to receive them.
const tokenFlagsGrammar = `language lf(%v);

%v
eventBased = true

:: lexer

WS: /[ \t\r\n]+/ (space)
Comment: /#[^\n]*/ (space)
Id: /[a-z]+/
';': /;/

:: parser

%%inject Comment -> Comment/Foo;

input -> Input :
    (Id ';' -> Stmt)+ ;
`

func TestTokenFlags(t *testing.T) {
	tests := []struct {
		lang, opts string
		want       []string
	}{
		{"go", `package = "example.com/lf"`, []string{
			"type Listener func(t NodeType, flags NodeFlags, offset, endoffset int)",
			"p.listener(t, flags, tok.offset, tok.endoffset)",
			"p.listener(nt, 0, lhs.sym.offset, lhs.sym.endoffset)",
		}},
		{"cc", `namespace = "lf"`, []string{
			"absl::FunctionRef<void(NodeType, NodeFlags, Lexer::Location)> listener_;",
			"listener_(t, flags, sym.location);",
			"listener_(nt, NodeFlags::None, lhs.sym.location);",
		}},
	}
	for _, tc := range tests {
		path := filepath.Join(t.TempDir(), "lf.tm")
		if err := os.WriteFile(path, []byte(fmt.Sprintf(tokenFlagsGrammar, tc.lang, tc.opts)), 0o644); err != nil {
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
		for _, want := range tc.want {
			if !strings.Contains(all.String(), want) {
				t.Errorf("%v: the generated code does not contain %q", tc.lang, want)
			}
		}
	}
}
