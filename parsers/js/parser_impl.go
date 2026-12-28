package js

import (
	"context"
	"fmt"

	"github.com/inspirer/textmapper/parsers/js/token"
)

// Parser is a table-driven LALR parser for Javascript.
type Parser struct {
	eh       ErrorHandler
	listener Listener
	next     symbol
}

func (p *Parser) Init(eh ErrorHandler, l Listener) {
	p.eh = eh
	p.listener = l
}

// lookaheadCacheSize is the number of memoized lookahead results kept in a
// direct-mapped cache inside the session (i.e. on the stack).
//
// Results that can still be requested (at or after the start of the outermost
// running lookahead) are never dropped: on collision, they spill into a lazily
// allocated map. Otherwise, deeply nested lookaheads keep re-evaluating evicted
// results, which takes exponential time. Results before that offset are safe to
// overwrite since the parser never goes back.
const lookaheadCacheSize = 128

type lookaheadCacheEntry struct {
	key   uint64 // zero for empty entries
	value bool
}

type session struct {
	shiftCounter int32
	laDepth      int32 // the number of running lookaheads
	laFloor      int   // start offset of the outermost running lookahead
	spillMax     int   // max offset of entries in spill
	spill        map[uint64]bool
	cache        [lookaheadCacheSize]lookaheadCacheEntry
}

func (s *session) cacheGet(key uint64) (value, ok bool) {
	e := &s.cache[(key*0x9e3779b97f4a7c15)>>(64-7)]
	if e.key == key {
		return e.value, true
	}
	if len(s.spill) > 0 {
		value, ok = s.spill[key]
	}
	return value, ok
}

func (s *session) cachePut(key uint64, value bool) {
	e := &s.cache[(key*0x9e3779b97f4a7c15)>>(64-7)]
	if e.key != key && e.key != 0 {
		if offset := int(e.key & (1<<40 - 1)); offset >= s.laFloor {
			// Do not lose live entries.
			if s.spill == nil {
				s.spill = make(map[uint64]bool)
			}
			s.spill[e.key] = e.value
			s.spillMax = max(s.spillMax, offset)
		}
	}
	e.key, e.value = key, value
}

func (s *session) enterLookahead(offset int) {
	if s.laDepth == 0 {
		s.laFloor = offset
		if s.spillMax < offset && len(s.spill) > 0 {
			clear(s.spill)
		}
	}
	s.laDepth++
}

func (p *Parser) parse(ctx context.Context, start, end int16, stream *TokenStream) error {
	var s session
	stream.script = start == scriptStartState

	state := start
	var lastErr SyntaxError
	recovering := 0

	var alloc [startStackSize]stackEntry
	stack := append(alloc[:0], stackEntry{state: state})
	p.next = stream.next(ctx, stack, end)

	for state != end {
		action := tmAction[state]
		if action > tmActionBase {
			// Lookahead is needed.
			if p.next.symbol == noToken {
				p.next = stream.next(ctx, stack, end)
			}
			pos := action + p.next.symbol
			if pos >= 0 && pos < tmTableLen && int32(tmCheck[pos]) == p.next.symbol {
				action = int32(tmTable[pos])
			} else {
				action = tmDefAct[state]
			}
		} else {
			action = tmDefAct[state]
		}

		if action >= 0 {
			// Reduce.
			rule := action
			ln := int(tmRuleLen[rule])

			var entry stackEntry
			entry.sym.symbol = tmRuleSymbol[rule]
			rhs := stack[len(stack)-ln:]
			stack = stack[:len(stack)-ln]
			// Note: trimming trailing empty symbols via a shrinking slice (rather than
			// an index) lets the compiler drop the bounds checks below.
			nonEmpty := rhs
			for len(nonEmpty) > 0 && nonEmpty[len(nonEmpty)-1].sym.offset == nonEmpty[len(nonEmpty)-1].sym.endoffset {
				nonEmpty = nonEmpty[:len(nonEmpty)-1]
			}
			if len(nonEmpty) == 0 {
				if p.next.symbol == noToken {
					p.next = stream.next(ctx, stack, end)
				}
				entry.sym.offset, entry.sym.endoffset = p.next.offset, p.next.offset
			} else {
				entry.sym.offset = nonEmpty[0].sym.offset
				entry.sym.endoffset = nonEmpty[len(nonEmpty)-1].sym.endoffset
			}
			if act := tmRuleAction[rule]; act != 0 {
				if act > 0 {
					p.listener(NodeType(act), entry.sym.offset, entry.sym.endoffset)
				} else if err := p.applyRule(ctx, rule, &entry, rhs, stream, &s); err != nil {
					return err
				}
			}
			if debugSyntax {
				fmt.Printf("reduced to: %v\n", symbolName(entry.sym.symbol))
			}
			state = gotoNT(stack[len(stack)-1].state, entry.sym.symbol)
			entry.state = state
			stack = append(stack, entry)

		} else if action < -1 {
			if s.shiftCounter++; s.shiftCounter&0x1ff == 0 {
				// Note: checking for context cancellation is expensive so we do it from time to time.
				select {
				case <-ctx.Done():
					return ctx.Err()
				default:
				}
			}

			// Shift.
			state = int16(-2 - action)
			stack = append(stack, stackEntry{
				sym:   p.next,
				state: state,
			})
			if debugSyntax {
				fmt.Printf("shift: %v (%s)\n", symbolName(p.next.symbol), stream.text(p.next))
			}
			stream.flush(ctx, p.next)
			if p.next.symbol != eoiToken {
				p.next.symbol = noToken
			}
			if recovering > 0 {
				recovering--
			}
		}

		if action == -1 || state == -1 {
			if err := ctx.Err(); err != nil {
				// Lookaheads give up (reporting false) once ctx is done, which can cause bogus syntax errors.
				return err
			}
			stream.recoveryMode = true
			if recovering == 0 {
				if p.next.symbol == noToken {
					p.next = stream.next(ctx, stack, end)
				}
				lastErr = SyntaxError{
					Line:      stream.line(),
					Offset:    p.next.offset,
					Endoffset: p.next.endoffset,
				}
				if !p.eh(lastErr) {
					stream.flush(ctx, p.next)
					return lastErr
				}
			}
			stack = p.recoverFromError(ctx, stream, stack, end)
			if stack == nil {
				stream.flush(ctx, p.next)
				return lastErr
			}
			stream.recoveryMode = false
			state = stack[len(stack)-1].state
			recovering = 4
		}
	}

	// Lookaheads give up (reporting false) once ctx is done, so the result is unreliable.
	return ctx.Err()
}

func (p *Parser) skipBrokenCode(ctx context.Context, stream *TokenStream, canRecover func(symbol int32) bool) int {
	var e int
	var scopes []token.Type
	// Note: we need to skip the content of all kinds of brackets to avoid cascading failures.
	for p.next.symbol != eoiToken && (len(scopes) > 0 || !canRecover(p.next.symbol)) {
		if debugSyntax {
			fmt.Printf("skipped while recovering: %v (%s)\n", symbolName(p.next.symbol), stream.text(p.next))
		}
		t := token.Type(p.next.symbol)
		switch t {
		case token.LBRACE:
			scopes = append(scopes, token.RBRACE)
		case token.LBRACK:
			scopes = append(scopes, token.RBRACK)
		case token.LPAREN:
			scopes = append(scopes, token.RPAREN)
		case token.RPAREN, token.RBRACK, token.RBRACE:
			// The following code tries to ignore unmatching brackets (both opening and closing).
			for last := len(scopes) - 1; last >= 0; last-- {
				stop := scopes[last] == t
				scopes = scopes[:last]
				if stop {
					break
				}
			}
		}
		stream.flush(ctx, p.next)
		e = p.next.endoffset
		p.next = stream.next(ctx, nil, -1)
	}
	return e
}

func (p *Parser) recoverFromError(ctx context.Context, stream *TokenStream, stack []stackEntry, endState int16) []stackEntry {
	var recoverSyms [1 + token.NumTokens/8]uint8
	var recoverPos []int

	if debugSyntax {
		fmt.Printf("broke at %v\n", symbolName(p.next.symbol))
	}
	for size := len(stack); size > 0; size-- {
		if gotoState(stack[size-1].state, errSymbol) == -1 {
			continue
		}
		recoverPos = append(recoverPos, size)
		if recoveryScopeStates[int(stack[size-1].state)] {
			break
		}
	}
	if len(recoverPos) == 0 {
		return nil
	}

	for _, v := range afterErr {
		recoverSyms[v/8] |= 1 << uint32(v%8)
	}
	canRecover := func(symbol int32) bool {
		return recoverSyms[symbol/8]&(1<<uint32(symbol%8)) != 0
	}
	if p.next.symbol == noToken {
		p.next = stream.next(ctx, stack, endState)
	}
	// By default, insert 'error' in front of the next token.
	s := p.next.offset
	e := s
	for _, tok := range stream.pending {
		// Try to cover all nearby invalid tokens.
		if token.Type(tok.symbol) == token.INVALID_TOKEN {
			if s > tok.offset {
				s = tok.offset
			}
			e = tok.endoffset
		}
	}
	for {
		if endoffset := p.skipBrokenCode(ctx, stream, canRecover); endoffset > e {
			e = endoffset
		}

		var matchingPos int
		if debugSyntax {
			fmt.Printf("trying to recover on %v\n", symbolName(p.next.symbol))
		}
		for _, pos := range recoverPos {
			errState := gotoState(stack[pos-1].state, errSymbol)
			if _, ok := reduceAll(stack[:pos], gotoState(stack[pos-1].state, errSymbol), p.next.symbol, endState); ok {
				matchingPos = pos
				break
			}
			// Semicolon insertion is not reliable on broken input, try to look behind the semicolon.
			if stream.delayed.symbol != noToken {
				if _, ok := reduceAll(stack[:pos], errState, stream.delayed.symbol, endState); ok {
					// Note: semicolons get inserted right after the previous
					// token, so we don't need to flush pending tokens.
					p.next = stream.next(ctx, stack, endState)
					matchingPos = pos
					break
				}
			}
		}
		if matchingPos == 0 {
			if p.next.symbol == eoiToken {
				return nil
			}
			recoverSyms[p.next.symbol/8] &^= 1 << uint32(p.next.symbol%8)
			continue
		}

		if matchingPos < len(stack) {
			if s == e {
				// Avoid producing syntax problems covering trailing whitespace.
				e = stack[len(stack)-1].sym.endoffset
			}
			s = stack[matchingPos].sym.offset
		}
		if s != e {
			// Try to cover all trailing invalid tokens.
			for _, tok := range stream.pending {
				if token.Type(tok.symbol) == token.INVALID_TOKEN && tok.endoffset > e {
					e = tok.endoffset
				}
			}
		}
		if debugSyntax {
			for i := len(stack) - 1; i >= matchingPos; i-- {
				fmt.Printf("dropped from stack: %v\n", symbolName(stack[i].sym.symbol))
			}
			fmt.Println("recovered")
		}
		stream.flush(ctx, symbol{errSymbol, s, e})
		stack = append(stack[:matchingPos], stackEntry{
			sym:   symbol{errSymbol, s, e},
			state: gotoState(stack[matchingPos-1].state, errSymbol),
		})
		return stack
	}
}
