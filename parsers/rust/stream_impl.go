package rust

import (
	"strings"

	"github.com/inspirer/textmapper/parsers/rust/token"
)

// next transforms the lexer stream into a stream of symbols for the parser.
//
// Outside token trees, it hides regular comments, turns `::` in front of `<`, `<<` or `(` into
// TURBOFISH, separates forced weak keywords, keyword lifetimes and suffixed literals from their
// unsuffixed/unforced forms, and splits glued operators (`>>`, `&&`, `<<`, `+=`...) and floats
// (`0.1` in `x.0.1`, `0e1` in `x.0e1`) when required by the parser state. In the 2015 edition,
// it also turns `dyn` back into an identifier where the parser cannot accept a trait object. The
// parts of a split token are handed out one by one and are never glued to the tokens that follow.
//
// Note: "stack" and "endState" are nil and -1 respectively during error recovery, when no
// tokens are split or rewritten.
func (s *TokenStream) next(stack []stackEntry, endState int16) symbol {
	var sym symbol
	fromQueue := false
	switch {
	case s.queued > 0:
		// The parts of a split token are on the line of the token.
		s.queued--
		sym = s.queue[s.queued]
		fromQueue = true
	case s.ahead.symbol != noToken:
		sym = s.ahead
		s.ahead.symbol = noToken
		s.lastLine = s.aheadLine
	default:
		sym = s.lex()
		s.lastLine = s.lexer.tokenLine
	}

	if stack == nil {
		return sym
	}
	accepts := func(tok token.Type) bool {
		_, ok := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(tok), endState)
		return ok
	}

	// `$` is accepted only inside token trees, where tokens must be preserved verbatim.
	switch tok := token.Type(sym.symbol); tok {
	case token.COLON2:
		if accepts(token.DOLLAR) {
			return sym
		}
		if s.queued == 0 && s.ahead.symbol == noToken {
			s.ahead = s.lex()
			s.aheadLine = s.lexer.tokenLine
		}
		if s.queued == 0 {
			if t := token.Type(s.ahead.symbol); t == token.L_ANGLE || t == token.SHL || t == token.L_PAREN {
				sym.symbol = int32(token.TURBOFISH)
			}
		}
		return sym

	case token.DYN_KW:
		// In 2015, `dyn` is an identifier outside of types: `fn dyn() {}`, `dyn(x)`.
		if s.lexer.Edition < Edition2018 && !accepts(token.DOLLAR) && !accepts(tok) {
			sym.symbol = int32(token.IDENT)
		}
		return sym

	case token.AUTO_KW, token.BIKESHED_KW, token.DEFAULT_KW, token.MACRO_RULES_KW,
		token.PIN_KW, token.RAW_KW, token.REUSE_KW, token.SAFE_KW, token.UNION_KW, token.YEET_KW:
		// Forced weak keywords (`k#union`, `k#raw`...) are only valid in keyword positions,
		// never as identifiers.
		if strings.HasPrefix(s.text(sym), "k#") && !accepts(token.DOLLAR) {
			sym.symbol = int32(forcedWeakKeyword(tok))
		}
		return sym

	case token.LIFETIME_IDENT:
		// `'static` and `'_` are valid lifetimes but cannot be labels; other non-raw reserved
		// keywords cannot be lifetimes or labels.
		name := s.text(sym)[1:]
		if !strings.HasPrefix(name, "r#") {
			if name == "static" || name == "_" {
				if !accepts(token.DOLLAR) {
					sym.symbol = int32(token.LIFETIME_KW)
				}
			} else if kw, ok := keywords[name]; ok && isReservedKeyword(kw, s.lexer.Edition) && !accepts(token.DOLLAR) {
				sym.symbol = int32(token.INVALID_TOKEN)
			}
		}
		return sym

	case token.INT_NUMBER:
		if !fromQueue && hasIntSuffix(s.text(sym)) && !accepts(token.DOLLAR) {
			sym.symbol = int32(token.SUFFIXED_INT)
		}
		return sym

	case token.STRING:
		if text := s.text(sym); text[len(text)-1] != '"' && text[len(text)-1] != '#' && !accepts(token.DOLLAR) {
			sym.symbol = int32(token.SUFFIXED_STRING)
		}
		return sym

	case token.BECOME_KW, token.OFFSET_OF_KW:
		// `become` and `k#offset_of` do not start an optional operand (of `return`, `break`,
		// `yield`, `do yeet`, or a range). A block-like statement before a new statement also
		// accepts `.`, so `!accepts(FN_KW)` excludes statement starts; a struct spread
		// `S { ..expr }` is distinguished from a range by accepting `}` without `;` or `,`.
		if !accepts(token.DOLLAR) {
			top := token.Type(stack[len(stack)-1].sym.symbol)
			inOptJump := accepts(token.DOT) && !accepts(token.FN_KW)
			inRange := top == token.DOT2EQ || top == token.DOT2 && !(accepts(token.R_CURLY) && !accepts(token.SEMICOLON) && !accepts(token.COMMA))
			if inOptJump || inRange {
				sym.symbol = int32(token.INVALID_TOKEN)
			}
		}
		return sym

	case token.SHR, token.GTEQ, token.SHREQ, token.SHL, token.SHLEQ, token.PLUSEQ,
		token.AMP2, token.PIPE2, token.FLOAT_NUMBER:
		if accepts(token.DOLLAR) {
			return sym
		}
		return s.split(sym, accepts)
	}
	return sym
}

// forcedWeakKeyword returns the token of a forced weak keyword (`k#union`), or INVALID_TOKEN for
// the weak keywords that have no syntax here (`k#pin`, `k#reuse`).
func forcedWeakKeyword(tok token.Type) token.Type {
	switch tok {
	case token.AUTO_KW:
		return token.FORCED_AUTO_KW
	case token.BIKESHED_KW:
		return token.FORCED_BIKESHED_KW
	case token.DEFAULT_KW:
		return token.FORCED_DEFAULT_KW
	case token.MACRO_RULES_KW:
		return token.FORCED_MACRO_RULES_KW
	case token.RAW_KW:
		return token.FORCED_RAW_KW
	case token.SAFE_KW:
		return token.FORCED_SAFE_KW
	case token.UNION_KW:
		return token.FORCED_UNION_KW
	case token.YEET_KW:
		return token.FORCED_YEET_KW
	default:
		return token.INVALID_TOKEN
	}
}

// isReservedKeyword reports whether a keyword is reserved in the given edition. It relies on the
// order of the keywords in rust.tm: the strict keywords run from `Self` to `yield`, followed by
// the keywords of the 2018 edition (`async` to `try`) and `gen` (2024).
func isReservedKeyword(tok token.Type, ed Edition) bool {
	switch {
	case tok >= token.SELF_TYPE_KW && tok <= token.YIELD_KW:
		return true
	case tok >= token.ASYNC_KW && tok <= token.TRY_KW:
		return ed >= Edition2018
	case tok == token.GEN_KW:
		return ed >= Edition2024
	}
	return false
}

// hasIntSuffix reports whether an integer literal ends with a suffix, such as `u8` in `1u8`.
// Hexadecimal digits are not a suffix: `0x1f32` has none.
func hasIntSuffix(s string) bool {
	if len(s) >= 2 && s[0] == '0' {
		switch s[1] {
		case 'b':
			for i := 2; i < len(s); i++ {
				if s[i] != '0' && s[i] != '1' && s[i] != '_' {
					return true
				}
			}
			return false
		case 'o':
			for i := 2; i < len(s); i++ {
				if (s[i] < '0' || s[i] > '7') && s[i] != '_' {
					return true
				}
			}
			return false
		case 'x':
			for i := 2; i < len(s); i++ {
				if !isHex(s[i]) && s[i] != '_' {
					return true
				}
			}
			return false
		}
	}
	for i := 0; i < len(s); i++ {
		if (s[i] < '0' || s[i] > '9') && s[i] != '_' {
			return true
		}
	}
	return false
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
//   - `<<` that starts an operand (after an optional operand) or generic arguments of a type
//     path in a cast (`x as Box<<T as Tr>::A>`) is two `<` tokens, not a shift;
//   - other tokens are split when the parser cannot accept them as a whole, except operators
//     right after an operand, which are errors rather than two operators: in
//     `if let x = y || z {}`, `||` cannot follow the scrutinee, and splitting it would turn
//     its first half into a bitwise or.
//
// An operand can start where the parser accepts a literal. An identifier is not enough: after
// `union` at the start of a statement, it would name a union, while `union && x` is an operator.
func (s *TokenStream) split(sym symbol, accepts func(token.Type) bool) symbol {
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
		parts = s.splitFloat(sym, accepts)
	}
	if parts == nil {
		return sym
	}
	switch tok := token.Type(sym.symbol); {
	case tok == token.FLOAT_NUMBER:
		// splitFloat already checked that FLOAT_NUMBER is not accepted and INT_NUMBER is.
	case tok == token.AMP2 && accepts(token.INT_NUMBER):
		// Split.
	case tok == token.SHL && (accepts(token.INT_NUMBER) || accepts(token.TURBOFISH) && !accepts(token.DOT)):
		// Split.
	case accepts(tok):
		return sym
	case accepts(token.SLASH):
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

// splitFloat splits a float with no suffix or signed exponent into tuple-field indices when the
// parser expects a tuple index rather than a float (e.g. `x.0.1`, `x.0e1`, `x.0.1e1`). Struct
// field names (`S { 0e1: 1 }`) reject floats and are excluded via `accepts(R_CURLY)`.
func (s *TokenStream) splitFloat(sym symbol, accepts func(token.Type) bool) []symbol {
	if accepts(token.FLOAT_NUMBER) || !accepts(token.INT_NUMBER) || accepts(token.R_CURLY) {
		return nil
	}
	text := s.text(sym)
	dot := strings.IndexByte(text, '.')
	if dot < 0 {
		if !tupleIndexExp(text) {
			return nil
		}
		return []symbol{{int32(token.INT_NUMBER), sym.offset, sym.endoffset}}
	}
	if !decimalDigits(text[:dot]) || dot+1 < len(text) && !tupleIndexExp(text[dot+1:]) {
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

// tupleIndexExp reports whether s, a float or the part of a float after its dot, is a decimal
// integer with an optional unsigned exponent (`1`, `1e1`), which can be a tuple index.
func tupleIndexExp(s string) bool {
	if s == "" || s[0] < '0' || s[0] > '9' {
		return false
	}
	i := 1
	for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == '_') {
		i++
	}
	if i == len(s) {
		return true
	}
	if s[i] != 'e' && s[i] != 'E' {
		return false
	}
	i++
	hasDigit := false
	for ; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			hasDigit = true
		} else if s[i] != '_' {
			return false
		}
	}
	return hasDigit
}

// SetEdition selects the edition of the Rust language to parse (Edition2024 by default).
func (s *TokenStream) SetEdition(edition Edition) {
	s.lexer.Edition = edition
}
