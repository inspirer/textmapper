package rust

import (
	"context"
	"fmt"

	"github.com/inspirer/textmapper/parsers/rust/token"
)

// Error recovery assumes that parentheses, brackets and braces are balanced, as they usually are
// in code that is being edited. A syntax error is recovered from inside the innermost bracketed
// list that can hold a broken element (a block, an argument list, the fields of a struct...),
// which the grammar marks with .recoveryScope, and skipped tokens never end in the middle of a
// bracketed group.

// skipBrokenCode skips tokens until one that can follow a syntax error, skipping bracketed groups
// as a whole. It returns the end offset of the last skipped token, or 0 if nothing was skipped.
// It stops early if ctx is cancelled.
func (p *Parser) skipBrokenCode(ctx context.Context, stream *TokenStream, canRecover func(symbol int32) bool) int {
	var e int
	var closers []token.Type
	for n := 1; p.next.symbol != eoiToken && (len(closers) > 0 || !canRecover(p.next.symbol)); n++ {
		if n%1024 == 0 && ctx.Err() != nil {
			break
		}
		e = p.skipToken(stream, &closers)
	}
	return e
}

// isClosing reports whether the symbol closes a bracketed group.
func isClosing(symbol int32) bool {
	switch token.Type(symbol) {
	case token.R_PAREN, token.R_BRACK, token.R_CURLY:
		return true
	}
	return false
}

// skipToken skips the next token and keeps track of the groups it opens and closes.
func (p *Parser) skipToken(stream *TokenStream, closers *[]token.Type) int {
	if debugSyntax {
		fmt.Printf("skipped while recovering: %v (%s)\n", symbolName(p.next.symbol), stream.text(p.next))
	}
	switch t := token.Type(p.next.symbol); t {
	case token.L_PAREN:
		*closers = append(*closers, token.R_PAREN)
	case token.L_BRACK:
		*closers = append(*closers, token.R_BRACK)
	case token.L_CURLY:
		*closers = append(*closers, token.R_CURLY)
	case token.R_PAREN, token.R_BRACK, token.R_CURLY:
		// A closing bracket closes the innermost group it matches and the groups inside it.
		for i := len(*closers) - 1; i >= 0; i-- {
			if (*closers)[i] == t {
				*closers = (*closers)[:i]
				break
			}
		}
	}
	e := p.next.endoffset
	p.next = stream.next(nil, -1)
	return e
}

// recoverFromError replaces the broken part of the input with the error symbol. The part covers
// at least one token, and the parser resumes at the first token that can follow it in the
// innermost recovery scope. The recovery looks beyond the scope only at the end of the input,
// when the brackets turn out to be unbalanced, and when the scope's closing bracket comes before
// anything that could be reported inside it, as in `#[]`. If ctx is cancelled, the recovery
// fails, and the parser returns the last syntax error.
func (p *Parser) recoverFromError(ctx context.Context, stream *TokenStream, stack []stackEntry, endState int16) []stackEntry {
	var recoverSyms [1 + token.NumTokens/8]uint8
	var recoverPos []int

	if debugSyntax {
		fmt.Printf("broke at %v\n", symbolName(p.next.symbol))
	}
	inScope := -1 // the number of positions inside the innermost recovery scope
	for size := len(stack); size > 0; size-- {
		if gotoState(stack[size-1].state, errSymbol) == -1 {
			continue
		}
		recoverPos = append(recoverPos, size)
		if inScope < 0 && recoveryScopeStates[int(stack[size-1].state)] {
			inScope = len(recoverPos)
		}
	}
	if len(recoverPos) == 0 {
		return nil
	}
	if inScope < 0 {
		inScope = len(recoverPos)
	}

	for _, v := range afterErr {
		recoverSyms[v/8] |= 1 << uint32(v%8)
	}
	canRecover := func(symbol int32) bool {
		return recoverSyms[symbol/8]&(1<<uint32(symbol%8)) != 0
	}
	if p.next.symbol == noToken {
		p.next = stream.next(stack, endState)
	}
	// By default, insert 'error' in front of the next token.
	s := p.next.offset
	e := s
	for {
		if endoffset := p.skipBrokenCode(ctx, stream, canRecover); endoffset > e {
			e = endoffset
		}
		if ctx.Err() != nil {
			return nil
		}
		if debugSyntax {
			fmt.Printf("trying to recover on %v\n", symbolName(p.next.symbol))
		}

		// The range of the problem if the parser resumes at pos.
		problem := func(pos int) (start, end int) {
			start, end = s, e
			if pos < len(stack) {
				if start == end {
					// Avoid producing syntax problems covering trailing whitespace.
					end = stack[len(stack)-1].sym.endoffset
				}
				start = stack[pos].sym.offset
			}
			return start, end
		}
		positions := recoverPos[:inScope]
		if p.next.symbol == eoiToken {
			positions = recoverPos
		}
		var matchingPos, emptyPos int
		for _, pos := range positions {
			if _, ok := reduceAll(stack[:pos], gotoState(stack[pos-1].state, errSymbol), p.next.symbol, endState); !ok {
				continue
			}
			if start, end := problem(pos); start < end {
				matchingPos = pos
				break
			}
			if emptyPos == 0 {
				emptyPos = pos
				if !isClosing(p.next.symbol) {
					break
				}
			}
		}
		if matchingPos == 0 && emptyPos != 0 {
			switch {
			case p.next.symbol == eoiToken:
				matchingPos = emptyPos
			case !isClosing(p.next.symbol):
				// A problem covers at least one token, such as an extra separator.
				var closers []token.Type
				e = p.skipToken(stream, &closers)
				for len(closers) > 0 && p.next.symbol != eoiToken {
					e = p.skipToken(stream, &closers)
				}
				continue
			case inScope < len(recoverPos):
				// Nothing inside the brackets can be reported: the enclosing list reports them.
				inScope = len(recoverPos)
				continue
			}
		}
		if matchingPos == 0 {
			if p.next.symbol == eoiToken {
				return nil
			}
			recoverSyms[p.next.symbol/8] &^= 1 << uint32(p.next.symbol%8)
			continue
		}
		start, end := problem(matchingPos)
		if debugSyntax {
			for i := len(stack) - 1; i >= matchingPos; i-- {
				fmt.Printf("dropped from stack: %v\n", symbolName(stack[i].sym.symbol))
			}
			fmt.Println("recovered")
		}
		stack = append(stack[:matchingPos], stackEntry{
			sym:   symbol{errSymbol, start, end},
			state: gotoState(stack[matchingPos-1].state, errSymbol),
		})
		return stack
	}
}
