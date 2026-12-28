package js

import (
	"context"
	"strings"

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
// Note: "stack" can be nil (during error recovery or lookahead entry), and
// "endState" is -1 during error recovery.
func (s *TokenStream) next(ctx context.Context, stack []stackEntry, endState int16) symbol {
	if s.delayed.symbol != noToken {
		ret := s.delayed
		s.delayed.symbol = noToken
		return ret
	}

	lastToken := s.lastToken
	lastEnd := s.lastEnd
	lastLine := s.lastLine
restart:
	lexState, lexStack := s.lexer.State, len(s.lexer.Stack)
	tok := s.lexer.Next()
	if len(stack) > 0 && endState != -1 && lexState <= StateTemplateExprDiv && s.ambiguous(tok, lastToken) {
		// The lexer guesses from the previous token alone whether an operator or an operand
		// comes next, that is whether a slash starts a regular expression and whether '<'
		// starts a JSX element. After ')', '}', '>', await, yield, default and of, both are
		// possible: the parser knows.
		_, wantOperator := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.DIV), endState)
		if wantOperator != (lexState&1 == 1) {
			s.lexer.rewind(s.lexer.tokenOffset)
			s.lexer.State = lexState ^ 1
			s.lexer.Stack = s.lexer.Stack[:lexStack]
			s.lexer.token = lastToken
			s.lexer.lastEnd = lastEnd
			tok = s.lexer.Next()
		}
	}
	if len(stack) > 0 && endState != -1 && tok == token.LT && s.lexer.State == StateJsxTag && lexState <= StateTemplateExprDiv {
		// JSX elements are expressions: in types, as in "x as (<T>() => T)" or "import('a')<T>",
		// '<' starts type parameters or type arguments.
		// (A regular expression starts any primary expression and never a type.)
		if _, ok := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.REGULAREXPRESSIONLITERAL), endState); !ok {
			s.lexer.rewind(s.lexer.tokenOffset)
			s.lexer.State = lexState | 1
			s.lexer.Stack = s.lexer.Stack[:lexStack]
			s.lexer.token = lastToken
			s.lexer.lastEnd = lastEnd
			tok = s.lexer.Next()
		}
	}
	switch tok {
	case token.MULTILINECOMMENT, token.SINGLELINECOMMENT, token.INVALID_TOKEN:
		start, end := s.lexer.Pos()
		tok := symbol{int32(tok), start, end}
		s.pending = append(s.pending, tok)
		goto restart
	case token.GTGT, token.GTGTGT, token.GTASSIGN, token.GTGTASSIGN, token.GTGTGTASSIGN:
		if len(stack) == 0 || endState == -1 {
			// If we are error recovering, we cannot rely on the current state of the parser.
			break
		}
		if _, success := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(tok), endState); !success {
			// In types, '>' is scanned on its own: "A<B<C>>" and "let x: A<B>= 1". In expressions,
			// "f<T>= 1" is a comparison, like in tsc.
			state, ok := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.GT), endState)
			if ok && (tok == token.GTGT || tok == token.GTGTGT || state != typeArgumentsEndState) {
				tok = token.GT
				s.lexer.rewind(s.lexer.tokenOffset + 1)
				s.lexer.token = tok
				s.lexer.lastEnd = s.lexer.offset
			}
		}
	case token.LTLT:
		if len(stack) == 0 || endState == -1 {
			break
		}
		if _, success := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(tok), endState); !success {
			// Split '<<' into two '<' tokens only in type contexts (e.g. "Foo<<T>() => T>"),
			// not at expression start (e.g. "<<T>() => T>x").
			if _, isExpr := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.REGULAREXPRESSIONLITERAL), endState); !isExpr {
				if _, ok := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.LT), endState); ok {
					tok = token.LT
					s.lexer.rewind(s.lexer.tokenOffset + 1)
					s.lexer.token = tok
					s.lexer.lastEnd = s.lexer.offset
				}
			}
		}
	}
	start, end := s.lexer.Pos()
	ret := symbol{int32(tok), start, end}
	line := s.lexer.Line()

	newLine := line != s.lastLine
	if !newLine && s.listener != nil && start > lastEnd {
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

	insertSC := func(state int16) symbol {
		return s.insertSC(ret, state, lastEnd, lastLine, lexState, lexStack)
	}

	if s.recoveryMode {
		// When recovering from a syntax error, we cannot rely on the current state
		// of the stack and assume that the next token won't be accepted by the
		// parser, so in general we insert more semicolons than needed. This is
		// exactly what we want.
		if newLine || tok == token.RBRACE || tok == token.EOI {
			return insertSC(-1 /* no state */)
		}
		return ret
	}

	// We might need to insert a semicolon.
	// See 12.9.1 Rules of Automatic Semicolon Insertion
	if newLine {
		// All but one of the restricted productions can be detected by looking
		// at the last and current tokens.
		restricted := false
		switch lastToken {
		case token.CONTINUE, token.BREAK, token.RETURN, token.THROW:
			// Only a token that could start the label or the operand is restricted:
			// "return\n;" is a single return statement.
			restricted = tok != token.SEMICOLON
		case token.YIELD:
			// Only a token that could start '*' or an operand is restricted:
			// "(yield\n)", "[yield\n, 1]", and "yield\n;" do not insert a semicolon.
			switch tok {
			case token.SEMICOLON, token.RPAREN, token.RBRACK, token.RBRACE, token.COMMA, token.COLON, token.EOI:
			default:
				restricted = afterYieldStates[int(stack[len(stack)-1].state)]
			}
		case token.ASYNC:
			if afterAsyncStates[int(stack[len(stack)-1].state)] {
				switch {
				case startsName(tok):
					restricted = true
				case tok == token.LPAREN || tok == token.LT:
					// "async\n(1)" is a call, while "async\n(a) => 1" cannot be an async arrow.
					if s.laSession == nil {
						s.laSession = &session{}
					}
					restricted, _ = AtStartOfArrowFunction(ctx, s, ret, s.laSession)
				case startsMemberName(tok):
					_, canExpr := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.DOT), endState)
					restricted = !canExpr
				}
			}
		case token.USING:
			// "using\nx" is two statements, but "using\n.x" or "using\nin x" is one.
			if startsName(tok) {
				restricted = afterUsingStates[int(stack[len(stack)-1].state)]
			}
		case token.ABSTRACT, token.ACCESSOR, token.DECLARE, token.OVERRIDE, token.PRIVATE,
			token.PROTECTED, token.PUBLIC, token.READONLY, token.INTERFACE, token.TYPE,
			token.MODULE, token.NAMESPACE:
			// A line break ends these modifiers and declaration keywords: "abstract\nclass A {}"
			// is an expression statement followed by a class. Inside class/interface bodies
			// (where '.' cannot continue an expression), computed/private/numeric/generator
			// members and in/instanceof names also end the modifier.
			if afterModifierStates[int(stack[len(stack)-1].state)] {
				if startsName(tok) || tok == token.STRINGLITERAL {
					restricted = true
				} else if startsMemberName(tok) || tok == token.IN || tok == token.INSTANCEOF {
					_, canExpr := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.DOT), endState)
					restricted = !canExpr
				}
			}
		case token.STRINGLITERAL:
			// Assert clauses should appear on the same line.
			restricted = tok == token.ASSERT && noLineBreakStates[int(stack[len(stack)-1].state)]
		}

		if restricted {
			return insertSC(stack[len(stack)-1].state)
		}
	}

	// Simulate all pending reductions and check if the current next token
	// will be accepted by the parser.
	state, success := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, ret.symbol, endState)

	if newLine && success && (tok == token.PLUSPLUS || tok == token.MINUSMINUS || tok == token.AS ||
		tok == token.SATISFIES || tok == token.EXCL || tok == token.ASSIGNGT) {
		if noLineBreakStates[int(state)] {
			return insertSC(state)
		}
	}
	if newLine && success && (tok == token.LT || tok == token.LBRACK) && sameLineInTypeStates[int(state)] {
		// Type arguments, and the brackets of array and indexed access types, start on the
		// same line.
		return insertSC(state)
	}

	if success {
		return ret
	}

	if tok == token.RBRACE {
		// Not all closing braces require a semicolon. Double checking.
		if _, success = reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.SEMICOLON), endState); success || lastToken == token.DOT {
			// We always insert a semicolon between a dot and a closing brace.
			return insertSC(state)
		}
		return ret
	}

	if newLine || tok == token.EOI {
		return insertSC(state)
	}

	if lastToken == token.RPAREN && doWhileStates[int(gotoState(state, int32(token.SEMICOLON)))] {
		return insertSC(state)
	}
	return ret
}

// insertSC inserts and reports a semicolon, unless there is a overriding rule
// forbidding insertion in this particular location.
func (s *TokenStream) insertSC(next symbol, state int16, offset, prevLine, lexState, lexStack int) symbol {
	if !s.recoveryMode {
		stateAfterSC := gotoState(state, int32(token.SEMICOLON))
		if stateAfterSC == emptyStatementState || forSCStates[int(stateAfterSC)] {
			// ".. a semicolon is never inserted automatically if the semicolon would
			// then be parsed as an empty statement or if that semicolon would become
			// one of the two semicolons in the header of a for statement."
			return next
		}
	}

	// If next could be a regular expression or JSX tag after the inserted semicolon,
	// rewind so the next call rescans it in operand mode against the new parser stack.
	tok := token.Type(next.symbol)
	if lexState <= StateTemplateExprDiv &&
		(tok == token.DIV || tok == token.DIVASSIGN || tok == token.LT && s.lexer.Dialect != Typescript) {
		s.lexer.rewind(next.offset)
		s.lexer.State = lexState &^ 1
		s.lexer.Stack = s.lexer.Stack[:lexStack]
		s.lexer.token = token.SEMICOLON
		s.lexer.lastEnd = offset
		s.lastToken = token.SEMICOLON
		s.lastEnd = offset
		s.lastLine = prevLine
	} else {
		s.delayed = next
	}
	ret := symbol{int32(token.SEMICOLON), offset, offset}
	s.listener(InsertedSemicolon, offset, offset)
	return ret
}

// ambiguous reports whether tok follows a token after which both an operator and an operand
// can come, and the lexer would scan it differently in each case.
func (s *TokenStream) ambiguous(tok, lastToken token.Type) bool {
	switch tok {
	case token.DIV, token.DIVASSIGN, token.REGULAREXPRESSIONLITERAL:
	case token.LT:
		if s.lexer.Dialect == Typescript || lastToken == token.GT {
			return false
		}
	case token.INVALID_TOKEN:
		start, _ := s.lexer.Pos()
		if s.lexer.source[start] != '/' {
			return false
		}
	default:
		return false
	}
	switch lastToken {
	case token.RPAREN, token.RBRACE, token.GT, token.AWAIT, token.YIELD, token.DEFAULT, token.OF:
		return true
	}
	return false
}

// hasLineBreak reports whether s contains a line terminator: LF, CR, LS (U+2028) or PS (U+2029).
func hasLineBreak(s string) bool {
	return strings.IndexByte(s, '\n') >= 0 || hasLineTerminator(s)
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
// expression across a line break).
func startsName(tok token.Type) bool {
	return tok == token.IDENTIFIER || tok >= keywordStart && tok < keywordEnd &&
		tok != token.IN && tok != token.INSTANCEOF
}

// startsMemberName reports whether tok can start a non-identifier class or interface member.
func startsMemberName(tok token.Type) bool {
	switch tok {
	case token.LBRACK, token.PRIVATEIDENTIFIER, token.NUMERICLITERAL, token.MULT, token.STRINGLITERAL:
		return true
	}
	return false
}
