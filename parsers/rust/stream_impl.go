package rust

import (
	"strings"

	"github.com/inspirer/textmapper/parsers/rust/token"
)

// next transforms the lexer stream into a stream of symbols for the parser.
//
// It hides regular comments, turns `::` in front of `<` or `(` into TURBOFISH, and
// splits glued operators (`>>`, `&&`, `+=`...) and floats (`0.1` in `x.0.1`) when the
// parser cannot accept them in the current state. In the 2015 edition, it also turns `dyn`
// back into an identifier where the parser cannot accept a trait object. The parts of a split token are handed out
// one by one and are never glued to the tokens that follow.
//
// Note: "stack" and "endState" are nil and -1 respectively during error recovery, when no
// tokens are split.
func (s *TokenStream) next(stack []stackEntry, endState int16) symbol {
	var sym symbol
	switch {
	case s.queued > 0:
		// The parts of a split token are on the line of the token.
		s.queued--
		sym = s.queue[s.queued]
	case s.ahead.symbol != noToken:
		sym = s.ahead
		s.ahead.symbol = noToken
		s.lastLine = s.aheadLine
	default:
		sym = s.lex()
		s.lastLine = s.lexer.tokenLine
	}

	if sym.symbol == int32(token.COLON2) {
		if s.queued == 0 && s.ahead.symbol == noToken {
			s.ahead = s.lex()
			s.aheadLine = s.lexer.tokenLine
		}
		if s.queued == 0 {
			if t := token.Type(s.ahead.symbol); t == token.L_ANGLE || t == token.SHL || t == token.L_PAREN {
				sym.symbol = int32(token.TURBOFISH)
			}
		}
	}

	if stack == nil {
		return sym
	}
	if sym.symbol == int32(token.DYN_KW) && s.lexer.Edition < Edition2018 {
		// In 2015, `dyn` is an identifier outside of types: `fn dyn() {}`, `dyn(x)`.
		if _, ok := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, sym.symbol, endState); !ok {
			sym.symbol = int32(token.IDENT)
		}
		return sym
	}
	return s.split(sym, stack, endState)
}

// line returns the line of the last token handed out by next. The lexer may have read further
// ahead.
func (s *TokenStream) line() int {
	return s.lastLine
}

// lex returns the next token of the lexer that is not a comment.
func (s *TokenStream) lex() symbol {
	for {
		tok := s.lexer.Next()
		if tok == token.COMMENT {
			continue
		}
		start, end := s.lexer.Pos()
		return symbol{int32(tok), start, end}
	}
}

// split returns the first part of sym and queues the rest if sym is not what the parser
// expects:
//
//   - `&&` that starts an operand is two borrows, even after an optional operand, where it
//     could be an operator: `return &&x` returns a double borrow;
//   - other tokens are split when the parser cannot accept them as a whole, except operators
//     right after an operand, which are errors rather than two operators: in
//     `if let x = y || z {}`, `||` cannot follow the scrutinee, and splitting it would turn
//     its first half into a bitwise or.
func (s *TokenStream) split(sym symbol, stack []stackEntry, endState int16) symbol {
	var parts []symbol
	switch token.Type(sym.symbol) {
	case token.SHR, token.GTEQ, token.SHREQ:
		parts = s.splitOperator(sym, token.R_ANGLE)
	case token.SHL, token.SHLEQ:
		parts = s.splitOperator(sym, token.L_ANGLE)
	case token.PLUSEQ:
		parts = s.splitOperator(sym, token.PLUS)
	case token.AMP2:
		parts = s.splitOperator(sym, token.AMP)
	case token.PIPE2:
		parts = s.splitOperator(sym, token.PIPE)
	case token.FLOAT_NUMBER:
		parts = s.splitFloat(sym)
	}
	if parts == nil {
		return sym
	}
	accepts := func(tok token.Type) bool {
		_, ok := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(tok), endState)
		return ok
	}
	switch tok := token.Type(sym.symbol); {
	case tok == token.AMP2 && accepts(token.IDENT):
		// Split.
	case accepts(tok):
		return sym
	case tok != token.FLOAT_NUMBER && accepts(token.SLASH):
		return sym
	}
	for i := len(parts) - 1; i > 0; i-- {
		s.queue[s.queued] = parts[i]
		s.queued++
	}
	return parts[0]
}

// splitOperator splits off the first character of an operator.
func (s *TokenStream) splitOperator(sym symbol, first token.Type) []symbol {
	var rest token.Type
	switch s.text(sym)[1:] {
	case ">":
		rest = token.R_ANGLE
	case "=":
		rest = token.EQ
	case ">=":
		rest = token.GTEQ
	case "<":
		rest = token.L_ANGLE
	case "<=":
		rest = token.LTEQ
	case "&":
		rest = token.AMP
	case "|":
		rest = token.PIPE
	default:
		return nil
	}
	return []symbol{
		{int32(first), sym.offset, sym.offset + 1},
		{int32(rest), sym.offset + 1, sym.endoffset},
	}
}

// splitFloat splits a float without an exponent or suffix into an integer, a dot and
// possibly another integer, so that `x.0.1` accesses nested tuple fields.
func (s *TokenStream) splitFloat(sym symbol) []symbol {
	text := s.text(sym)
	dot := strings.IndexByte(text, '.')
	if dot < 0 || !decimalDigits(text[:dot]) || dot+1 < len(text) && !decimalDigits(text[dot+1:]) {
		return nil
	}
	dotOffset := sym.offset + dot
	parts := []symbol{
		{int32(token.INT_NUMBER), sym.offset, dotOffset},
		{int32(token.DOT), dotOffset, dotOffset + 1},
	}
	if dotOffset+1 < sym.endoffset {
		parts = append(parts, symbol{int32(token.INT_NUMBER), dotOffset + 1, sym.endoffset})
	}
	return parts
}

func decimalDigits(s string) bool {
	if s == "" || s[0] < '0' || s[0] > '9' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if (s[i] < '0' || s[i] > '9') && s[i] != '_' {
			return false
		}
	}
	return true
}

// SetEdition selects the edition of the Rust language to parse (Edition2024 by default).
func (s *TokenStream) SetEdition(edition Edition) {
	s.lexer.Edition = edition
}
