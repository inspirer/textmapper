package rust

import (
	"context"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/parsers/rust/token"
)

// TestRecoveryCancellation checks that a cancelled context stops the parser while it skips
// broken code: the parenthesis is never closed, so recovery would skip to the end of the input.
func TestRecoveryCancellation(t *testing.T) {
	src := "fn f() { (a " + strings.Repeat("b ", 100000) + "}"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var s TokenStream
	var p Parser
	s.Init(src, func(NodeType, int, int) {})
	p.Init(func(SyntaxError) bool { return true }, func(NodeType, int, int) {})
	if err := p.Parse(ctx, &s); err == nil {
		t.Fatal("Parse() succeeded, want an error")
	}
	if s.lexer.offset == len(src) {
		t.Error("the parser skipped to the end of the input after its context was cancelled")
	}
}

// TestTokenTreePreservesTokens checks that the token stream leaves tokens untouched inside a
// token tree: `&&` and `<<` are not split, `::` does not become TURBOFISH, and forced weak
// keywords, keyword lifetimes and suffixed literals keep their lexer token types.
func TestTokenTreePreservesTokens(t *testing.T) {
	end := int16(len(tmAction) - 1)
	var ttState int16 = -1
	for st := int16(0); st < end; st++ {
		if gotoState(st, int32(token.DOLLAR)) >= 0 {
			ttState = st
			break
		}
	}
	if ttState < 0 {
		t.Fatal("no parser state accepts DOLLAR")
	}

	src := `&&x a::<T> a::(u8) << 'fn 'static '_ k#union 1u8 "a"x`
	var s TokenStream
	s.Init(src, func(NodeType, int, int) {})
	stack := []stackEntry{{state: ttState}}

	want := []token.Type{
		token.AMP2, token.IDENT,
		token.IDENT, token.COLON2, token.L_ANGLE, token.IDENT, token.R_ANGLE,
		token.IDENT, token.COLON2, token.L_PAREN, token.IDENT, token.R_PAREN,
		token.SHL,
		token.LIFETIME_IDENT, token.LIFETIME_IDENT, token.LIFETIME_IDENT,
		token.UNION_KW, token.INT_NUMBER, token.STRING,
	}
	for i, w := range want {
		sym := s.next(stack, end)
		if got := token.Type(sym.symbol); got != w {
			t.Errorf("token %d (%q) = %v, want %v", i, s.text(sym), got, w)
		}
		if s.queued != 0 {
			t.Errorf("token %d (%q) split into queued tokens", i, s.text(sym))
		}
	}
}
