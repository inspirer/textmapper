package rust

import (
	"context"
	"strings"
	"testing"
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
