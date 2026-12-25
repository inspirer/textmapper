package js

import (
	"regexp"
	"testing"

	"github.com/inspirer/textmapper/parsers/js/token"
)

func TestTokenRanges(t *testing.T) {
	keywordRE := regexp.MustCompile("^[a-z]+$")
	punctRE := regexp.MustCompile("^[^a-zA-Z\x00-\x1f]+$")
	for tok := token.EOI; tok < token.NumTokens; tok++ {
		val := tok.String()
		if keywordRE.MatchString(val) != (tok >= keywordStart && tok < keywordEnd) {
			t.Errorf("All keywords must be in the range [keywordStart, keywordEnd): %d, %s", tok, val)
		}
		if punctRE.MatchString(val) != (tok >= punctuationStart && tok < punctuationEnd) {
			t.Errorf("All punctuation tokens must be in the range [punctuationStart, punctuationEnd): %d, %s", tok, val)
		}
	}
}

func TestStateValues(t *testing.T) {
	if StateDiv&^1 != StateInitial || StateTemplateDiv&^1 != StateTemplate || StateTemplateExprDiv&^1 != StateTemplateExpr {
		t.Error("div states must be odd and one greater than non-div states")
	}
}

func TestTokenStreamNilStack(t *testing.T) {
	// lookahead() calls stream.next(ctx, nil, end) with a non-negative endState when entered
	// without a buffered token; stream.next must not panic when probing the parser stack.
	ctx := t.Context()
	cases := []struct {
		dialect Dialect
		src     string
		setup   func(*TokenStream)
	}{
		{Javascript, ") /a/", func(s *TokenStream) { s.next(ctx, nil, -1) }},
		{TypescriptJsx, ") <a/>", func(s *TokenStream) { s.next(ctx, nil, -1) }},
		{TypescriptJsx, "<a/>", nil},
		{Typescript, ">>", nil},
	}
	for _, tc := range cases {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("next(ctx, nil, 100) on %q panicked: %v", tc.src, r)
				}
			}()
			var s TokenStream
			s.Init(tc.src, nil)
			s.SetDialect(tc.dialect)
			if tc.setup != nil {
				tc.setup(&s)
			}
			_ = s.next(ctx, nil, 100)
		}()
	}
}
