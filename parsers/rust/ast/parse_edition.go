package ast

import (
	"context"

	"github.com/inspirer/textmapper/parsers/rust"
)

// ParseEdition parses content written in the given edition of Rust into an AST. Parse uses the
// 2024 edition.
func ParseEdition(ctx context.Context, path, content string, edition rust.Edition, eh rust.ErrorHandler) (*Tree, error) {
	b := newBuilder(path, content)
	var s rust.TokenStream
	s.Init(content, b.addNode)
	s.SetEdition(edition)
	var p rust.Parser
	p.Init(eh, b.addNode)
	if err := p.Parse(ctx, &s); err != nil {
		return nil, err
	}
	return b.build()
}
