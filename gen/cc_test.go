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

func TestCCMultipleSpaceRulesAndMarkers(t *testing.T) {
	const grammar = `language multi(cc);

namespace = "multi"

:: lexer

WS: /[ \t\r\n]+/ (space)
Comment: /\/\/[^\n]*/ (space)
Id: /[a-z]+/
';': /;/

:: parser

input:
    (.mark Id ';')+
  | .mark ';' ;

%generate Full = set(first input);
%generate Empty = set(first input & WS);
`
	path := filepath.Join(t.TempDir(), "multi.tm")
	if err := os.WriteFile(path, []byte(grammar), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &mapWriter{content: make(map[string]string)}
	if _, err := gen.GenerateFile(context.Background(), path, w, gen.Options{}); err != nil {
		t.Fatal(err)
	}

	lexerCC := w.content["lexer.cc"]
	if strings.Contains(lexerCC, ", Token(") {
		t.Errorf("lexer.cc uses Go-style comma-separated case labels:\n%s", lexerCC)
	}
	if !strings.Contains(lexerCC, "case Token(2):\n  case Token(3):\n    goto restart;") {
		t.Errorf("lexer.cc does not emit separate case labels for space rules:\n%s", lexerCC)
	}

	parserH := w.content["parser.h"]
	if !strings.Contains(parserH, "state_ = -1;") {
		t.Errorf("parser.h does not initialize state_ to -1")
	}

	parserCC := w.content["parser.cc"]
	for _, want := range []string{
		"static const std::unordered_set<int8_t>& markStates()",
		"new std::unordered_set<int8_t>(",
		"return markStates().count(state_) != 0;",
		"constexpr Token Full[] = {static_cast<Token>(4), static_cast<Token>(5)};\n",
		"constexpr absl::Span<const Token> Empty = {};\n",
	} {
		if !strings.Contains(parserCC, want) {
			t.Errorf("parser.cc does not contain %q", want)
		}
	}
}

func TestCCWithoutTokenLine(t *testing.T) {
	const grammar = `language noline(cc);

namespace = "noline"
tokenLine = false

:: lexer

WS: /[ \t\r\n]+/ (space)
Id: /[a-z]+/
error:

:: parser

input : Id | error ;
`
	code := generate(t, grammar)
	if !strings.Contains(code, `return os << "noline::Lexer location "`) {
		t.Errorf("the generated lexer cannot be printed")
	}
	if strings.Contains(code, "LastTokenLine") {
		t.Errorf("the generated code uses the current line, which the lexer does not know")
	}
}

func TestCCRecoveryScope(t *testing.T) {
	const grammar = `language scope(cc);

namespace = "scope"

:: lexer

Id: /[a-z]+/
'{': /\{/
'}': /\}/
'(': /\(/
')': /\)/
';': /;/
error:

:: parser

input:
    '{' .recoveryScope (Elem ';')+ '}'
  | '(' %v (Elem ';')+ ')'
;

Elem: Id | input | error ;
`
	for _, tc := range []struct{ marker, decl, use string }{
		{"", "constexpr int8_t recoveryScopeState = ", "if (recoveryScopeState == stack[size-1].state) {"},
		{".recoveryScope", "std::unordered_set<int8_t>& recoveryScopeStates() {", "if (recoveryScopeStates().count(stack[size-1].state) != 0) {"},
	} {
		code := generate(t, fmt.Sprintf(grammar, tc.marker))
		for _, want := range []string{tc.decl, tc.use} {
			if !strings.Contains(code, want) {
				t.Errorf("the generated code does not contain %q", want)
			}
		}
	}
}
