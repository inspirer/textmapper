package js

import (
	"github.com/inspirer/textmapper/parsers/js/token"
)

func (s *TokenStream) line() int {
	return int(s.lastLine)
}

// next transforms the lexer stream into a stream of symbols for the parser.
//
// This function also takes care of semicolons by implementing the "Automatic
// Semicolon Insertion" rules.
//
// Note: "stack" and "endState" are nil and -1 respectively during lookaheads
// and error recovery.
func (s *TokenStream) next(stack []stackEntry, endState int16) symbol {
	if s.delayed.symbol != noToken {
		ret := s.delayed
		s.delayed.symbol = noToken
		return ret
	}

	lastToken := s.lastToken
	lastEnd := s.lastEnd
restart:
	lexState, lexStack := s.lexer.State, len(s.lexer.Stack)
	tok := s.lexer.Next()
	if endState != -1 && lexState <= StateTemplateExprDiv && s.ambiguous(tok, lastToken) {
		// The lexer guesses from the previous token alone whether an operator or an operand
		// comes next, that is whether a slash starts a regular expression and whether '<'
		// starts a JSX element. After ')', '}', await and yield, both are possible: the
		// parser knows.
		_, wantOperator := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.DIV), endState)
		if wantOperator != (lexState&1 == 1) {
			s.lexer.rewind(s.lexer.tokenOffset)
			s.lexer.State = lexState ^ 1
			s.lexer.Stack = s.lexer.Stack[:lexStack]
			s.lexer.token = lastToken
			tok = s.lexer.Next()
		}
	} else if endState != -1 && tok == token.LT && s.lexer.State == StateJsxTag && lexState <= StateTemplateExprDiv {
		// JSX elements are expressions: in types, as in "x as (<T>() => T)", '<' starts type
		// parameters.
		// ('!' starts an expression, never a type.)
		if _, ok := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.EXCL), endState); !ok {
			s.lexer.rewind(s.lexer.tokenOffset)
			s.lexer.State = lexState | 1
			s.lexer.Stack = s.lexer.Stack[:lexStack]
			s.lexer.token = lastToken
			tok = s.lexer.Next()
		}
	}
	switch tok {
	case token.MULTILINECOMMENT, token.SINGLELINECOMMENT, token.INVALID_TOKEN:
		start, end := s.lexer.Pos()
		tok := symbol{int32(tok), start, end}
		s.pending = append(s.pending, tok)
		goto restart
	case token.GTGT, token.GTGTGT:
		if endState == -1 {
			// If we are error recovering, we cannot rely on the current state of the parser.
			break
		}
		if _, success := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(tok), endState); !success {
			tok = token.GT
			s.lexer.offset = s.lexer.tokenOffset + 1
			s.lexer.scanOffset = s.lexer.offset + 1
			s.lexer.ch = '>'
			s.lexer.token = tok
		}
	}
	start, end := s.lexer.Pos()
	ret := symbol{int32(tok), start, end}
	line := s.lexer.Line()

	newLine := line != s.lastLine
	if !newLine && start > lastEnd {
		// Lines are counted by '\n' only; CR, LS and PS (on their own, or in comments) also
		// separate lines for semicolon insertion.
		newLine = hasLineTerminator(s.lexer.source[lastEnd:start])
	}
	s.lastToken = tok
	s.lastEnd = end
	s.lastLine = line

	if !(newLine || tok == token.RBRACE || tok == token.EOI || lastToken == token.RPAREN) || lastToken == token.SEMICOLON || s.listener == nil {
		// Note: no semicolon insertion during lookaheads or error recovery.
		return ret
	}

	if s.recoveryMode {
		// When recovering from a syntax error, we cannot rely on the current state
		// of the stack and assume that the next token won't be accepted by the
		// parser, so in general we insert more semicolons than needed. This is
		// exactly what we want.
		if newLine || tok == token.RBRACE || tok == token.EOI {
			return s.insertSC(ret, -1 /* no state */, lastEnd)
		}
		return ret
	}

	// We might need to insert a semicolon.
	// See 12.9.1 Rules of Automatic Semicolon Insertion
	if newLine {
		// All but one of the restricted productions can be detected by looking
		// at the last and current tokens.
		restricted := tok == token.ASSIGNGT
		switch lastToken {
		case token.CONTINUE, token.BREAK, token.RETURN, token.THROW:
			// Only a token that could start the label or the operand is restricted:
			// "return\n;" is a single return statement.
			restricted = tok != token.SEMICOLON
		case token.YIELD:
			// No reduce actions are expected, so we can take a shortcut and check
			// the current state.
			restricted = afterYieldStates[int(stack[len(stack)-1].state)]
		case token.ASYNC:
			// No reduce actions are expected, so we can take a shortcut and check
			// the current state.
			restricted = afterAsyncStates[int(stack[len(stack)-1].state)]
		case token.USING:
			// "using\nx" is two statements, but "using\n.x" or "using\nin x" is one.
			if startsName(tok) {
				restricted = afterUsingStates[int(stack[len(stack)-1].state)]
			}
		case token.ABSTRACT, token.ACCESSOR, token.DECLARE, token.OVERRIDE, token.PRIVATE,
			token.PROTECTED, token.PUBLIC, token.READONLY, token.INTERFACE, token.TYPE,
			token.MODULE, token.NAMESPACE:
			// A line break ends these modifiers and declaration keywords: "abstract\nclass A {}"
			// is an expression statement followed by a class.
			if startsName(tok) || tok == token.STRINGLITERAL {
				restricted = afterModifierStates[int(stack[len(stack)-1].state)]
			}
		case token.STRINGLITERAL:
			// Assert clauses should appear on the same line.
			restricted = tok == token.ASSERT && noLineBreakStates[int(stack[len(stack)-1].state)]
		}

		if restricted {
			return s.insertSC(ret, stack[len(stack)-1].state, lastEnd)
		}
	}

	// Simulate all pending reductions and check if the current next token
	// will be accepted by the parser.
	state, success := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, ret.symbol, endState)

	if newLine && success && (tok == token.PLUSPLUS || tok == token.MINUSMINUS || tok == token.AS || tok == token.EXCL) {
		if noLineBreakStates[int(state)] {
			return s.insertSC(ret, state, lastEnd)
		}
	}
	if newLine && success && (tok == token.LT || tok == token.LBRACK) && sameLineInTypeStates[int(state)] {
		// Type arguments, and the brackets of array and indexed access types, start on the
		// same line.
		return s.insertSC(ret, state, lastEnd)
	}

	if success {
		return ret
	}

	if tok == token.RBRACE {
		// Not all closing braces require a semicolon. Double checking.
		if _, success = reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.SEMICOLON), endState); success || lastToken == token.DOT {
			// We always insert a semicolon between a dot and a closing brace.
			return s.insertSC(ret, state, lastEnd)
		}
		return ret
	}

	if newLine || tok == token.EOI {
		return s.insertSC(ret, state, lastEnd)
	}

	if lastToken == token.RPAREN && doWhileStates[int(gotoState(state, int32(token.SEMICOLON)))] {
		return s.insertSC(ret, state, lastEnd)
	}
	return ret
}

// insertSC inserts and reports a semicolon, unless there is a overriding rule
// forbidding insertion in this particular location.
func (s *TokenStream) insertSC(next symbol, state int16, offset int) symbol {
	if !s.recoveryMode {
		stateAfterSC := gotoState(state, int32(token.SEMICOLON))
		if stateAfterSC == emptyStatementState || forSCStates[int(stateAfterSC)] {
			// ".. a semicolon is never inserted automatically if the semicolon would
			// then be parsed as an empty statement or if that semicolon would become
			// one of the two semicolons in the header of a for statement."
			return next
		}
	}

	s.delayed = next
	ret := symbol{int32(token.SEMICOLON), offset, offset}
	s.listener(InsertedSemicolon, offset, offset)
	return ret
}

// ambiguous reports whether tok follows a token after which both an operator and an operand
// can come, and the lexer would scan it differently in each case.
func (s *TokenStream) ambiguous(tok, lastToken token.Type) bool {
	switch lastToken {
	case token.RPAREN, token.RBRACE, token.AWAIT, token.YIELD:
	default:
		return false
	}
	switch tok {
	case token.DIV, token.DIVASSIGN, token.REGULAREXPRESSIONLITERAL:
		return true
	case token.LT:
		return s.lexer.Dialect != Typescript
	case token.INVALID_TOKEN:
		start, _ := s.lexer.Pos()
		return s.lexer.source[start] == '/'
	}
	return false
}

// hasLineTerminator reports whether s contains CR, LS (U+2028) or PS (U+2029).
func hasLineTerminator(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\r':
			return true
		case 0xe2: // LS and PS are e2 80 a8 and e2 80 a9 in UTF-8.
			if i+2 < len(s) && s[i+1] == 0x80 && (s[i+2] == 0xa8 || s[i+2] == 0xa9) {
				return true
			}
		}
	}
	return false
}

// startsName reports whether tok can start a name or a declaration (rather than continue an
// expression).
func startsName(tok token.Type) bool {
	return tok == token.IDENTIFIER || tok >= keywordStart && tok < keywordEnd &&
		tok != token.IN && tok != token.INSTANCEOF && tok != token.AS && tok != token.SATISFIES
}
