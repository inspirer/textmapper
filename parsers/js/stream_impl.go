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
	lastEndLine := s.lastEndLine
	if lastToken == token.LT && s.lexer.Dialect == Javascript && len(stack) > 0 && stack[len(stack)-1].state == typeArgumentsStartState {
		// JavaScript has no type arguments in expressions: "a < b > (c)" is a comparison.
		return symbol{eoiToken, lastEnd, lastEnd}
	}
	if lastToken == token.ASSIGNGT && s.colonCheck && len(stack) > 0 && endState != -1 && afterReturnTypeStates[int(stack[len(stack)-1].state)] {
		// The lookahead for an arrow function started at an expression followed by a colon: an
		// arrow function with a return type must be followed by that colon. (The body is scanned
		// after checkColon, against the stack that expects it.)
		return symbol{int32(token.CHECKCOLON), lastEnd, lastEnd}
	}
restart:
	lexState, lexStack := s.lexer.State, len(s.lexer.Stack)
	tok := s.lexer.Next()
	if (tok == token.LT || tok == token.MINUSMINUS) && s.script && s.lexer.Dialect == Javascript && lexState <= StateTemplateExprDiv {
		if commentEnd := s.htmlComment(tok, lastToken, lastEnd, lastEndLine); commentEnd >= 0 {
			start, _ := s.lexer.Pos()
			s.lexer.rewind(commentEnd)
			s.lexer.State = lexState
			s.lexer.Stack = s.lexer.Stack[:lexStack]
			s.lexer.token = lastToken
			s.lexer.lastEnd = lastEnd
			s.pending = append(s.pending, symbol{int32(token.SINGLELINECOMMENT), start, commentEnd})
			goto restart
		}
	}
	if len(stack) > 0 && endState != -1 && lexState <= StateTemplateExprDiv && s.ambiguous(tok, lastToken) {
		// The lexer guesses from the previous token alone whether an operator or an operand
		// comes next, that is whether a slash starts a regular expression and whether '<'
		// starts a JSX element. After ')', '}', '>', '!', '++', '--', await, yield, default
		// and of, both are possible: the parser knows.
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
		split := false
		if _, success := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(tok), endState); !success {
			// Split '<<' into two '<' tokens only in type contexts (e.g. "Foo<<T>() => T>"),
			// not at expression start (e.g. "<<T>() => T>x").
			if _, isExpr := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.REGULAREXPRESSIONLITERAL), endState); !isExpr {
				_, split = reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.LT), endState)
			}
		} else if s.lexer.Dialect != Javascript {
			// After an operand, '<<' can be a shift or '<' followed by type arguments starting
			// with type parameters: "f<<T>(x: T) => T>(g)". Type arguments win when they can.
			split = s.startsTypeArguments(ctx)
		}
		if split {
			tok = token.LT
			s.lexer.rewind(s.lexer.tokenOffset + 1)
			s.lexer.token = tok
			s.lexer.lastEnd = s.lexer.offset
		}
	}
	start, end := s.lexer.Pos()
	ret := symbol{int32(tok), start, end}
	line := s.lexer.Line()

	// Note: multi-line tokens (templates, strings with line continuations) end on a later line
	// than they start.
	newLine := line != lastEndLine
	if !newLine && start > lastEnd {
		// Lines are counted by '\n' only; CR, LS and PS (on their own, or in comments) also
		// separate lines for semicolon insertion.
		newLine = hasLineTerminator(s.lexer.source[lastEnd:start])
	}
	s.lastToken = tok
	s.lastEnd = end
	s.lastLine = line
	s.lastEndLine = s.lexer.line

	if tok == token.COLON && s.colonCheck && s.lexer.Dialect == Javascript && len(stack) > 0 && beforeReturnTypeStates[int(stack[len(stack)-1].state)] {
		// The lookahead for an arrow function started at an expression followed by a colon:
		// JavaScript has no return types, so this colon ends the expression.
		return symbol{eoiToken, lastEnd, lastEnd}
	}
	switch lastToken {
	case token.QUEST, token.CASE, token.COLON, token.ASSIGNGT, token.ASSIGN, token.PLUSASSIGN,
		token.MINUSASSIGN, token.MULTASSIGN, token.DIVASSIGN, token.REMASSIGN, token.LTLTASSIGN,
		token.GTGTASSIGN, token.GTGTGTASSIGN, token.ANDASSIGN, token.ORASSIGN, token.XORASSIGN,
		token.MULTMULTASSIGN, token.QUESTQUESTASSIGN, token.ORORASSIGN, token.ANDANDASSIGN,
		token.COMMA, token.YIELD, token.MULT:
		if len(stack) == 0 || endState == -1 {
			s.colonDepths = nil
		} else if s.beforeColon(stack) {
			s.colonAt = start
		}
	case token.ASYNC:
		if s.colonAt == lastEnd-len("async") {
			// The lookahead for an async arrow function starts after async.
			s.colonAt = start
		}
	}

	if !(newLine || tok == token.RBRACE || tok == token.EOI || lastToken == token.RPAREN) || lastToken == token.SEMICOLON {
		return ret
	}

	insertSC := func() symbol {
		sym, _ := s.insertSC(ret, stack, endState, lastEnd, lastEndLine, lexState, lexStack)
		return sym
	}
	// A restricted production needs a semicolon before tok: where none can be inserted (in the
	// header of a for statement), tok is an error.
	restrictedSC := func() symbol {
		if sym, ok := s.insertSC(ret, stack, endState, lastEnd, lastEndLine, lexState, lexStack); ok {
			return sym
		}
		return symbol{int32(token.INVALID_TOKEN), ret.offset, ret.endoffset}
	}

	if s.recoveryMode {
		// When recovering from a syntax error, we cannot rely on the current state
		// of the stack and assume that the next token won't be accepted by the
		// parser, so in general we insert more semicolons than needed. This is
		// exactly what we want.
		if newLine || tok == token.RBRACE || tok == token.EOI {
			return insertSC()
		}
		return ret
	}
	if len(stack) == 0 {
		// The first token of a lookahead. Lookaheads insert semicolons too (without reporting
		// them), but not before their first token.
		return ret
	}
	if newLine && stack[len(stack)-1].state == afterTypeArgumentsState {
		switch tok {
		case token.PLUS, token.MINUS, token.LT, token.GT, token.GTGT, token.GTGTGT, token.GTASSIGN,
			token.GTGTASSIGN, token.GTGTGTASSIGN:
			// Type arguments are never followed by '<', '>', '+' or '-' (a unary operator), not
			// even on the next line: "f<T>\n+1" is a comparison.
			return ret
		}
	}

	// Automatic semicolon insertion (ECMA-262): insert ';' before an offending token after a line
	// terminator, before '}' or end of input, or when a line terminator breaks a restricted production.
	if newLine {
		// All but one of the restricted productions can be detected by looking
		// at the last and current tokens.
		restricted := false
		switch lastToken {
		case token.CONTINUE, token.BREAK, token.RETURN, token.THROW:
			// Only a token that could start the label or the operand is restricted:
			// "return\n;" is a single return statement. (As names, as in "a.return\n(1)", these
			// keywords have no rule.)
			restricted = tok != token.SEMICOLON && restrictedOperandStates[int(stack[len(stack)-1].state)]
		case token.YIELD:
			// Only a token that could start '*' or an operand is restricted:
			// "(yield\n)", "[yield\n, 1]", and "yield\n;" do not insert a semicolon.
			switch tok {
			case token.SEMICOLON, token.RPAREN, token.RBRACK, token.RBRACE, token.COMMA, token.COLON, token.EOI,
				token.TEMPLATEMIDDLE, token.TEMPLATETAIL:
			default:
				restricted = afterYieldStates[int(stack[len(stack)-1].state)]
			}
		case token.ASYNC:
			if afterAsyncStates[int(stack[len(stack)-1].state)] {
				switch {
				case tok == token.LPAREN || tok == token.LT || s.forOfTarget(tok, stack, endState):
					// "async\n(1)" is a call, and "for await (async\nof x)" is a loop, while
					// "async\n(a) => 1" and "for (async\nof => 1;;)" cannot be async arrows.
					// (After an operator, as in "a ? !async\n(b) : c => d", no arrow function can
					// start.) Lookaheads skip this check: it only matters for invalid code, and
					// these lookaheads would nest.
					if s.listener != nil && startOfAsyncArrowStates[int(stack[len(stack)-1].state)] {
						restricted, _ = AtStartOfAsyncArrowFunction(ctx, s, ret, s.session())
					}
				case startsName(tok):
					restricted = true
				case startsMemberName(tok) || tok == token.IN || tok == token.INSTANCEOF:
					_, canExpr := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.DOT), endState)
					restricted = !canExpr
				}
			}
		case token.USING:
			// "using\nx" is two statements, but "using\n.x" or "using\nin x" is one.
			if startsName(tok) && !s.forOfTarget(tok, stack, endState) {
				restricted = afterUsingStates[int(stack[len(stack)-1].state)]
			}
		case token.ABSTRACT, token.ACCESSOR, token.DECLARE, token.OVERRIDE, token.PRIVATE,
			token.PROTECTED, token.PUBLIC, token.READONLY, token.INTERFACE, token.TYPE,
			token.MODULE, token.NAMESPACE:
			// A line break ends these modifiers and declaration keywords: "abstract\nclass A {}"
			// is an expression statement followed by a class, and so does a decorator. Inside
			// class/interface bodies (where '.' cannot continue an expression),
			// computed/private/numeric/generator members and in/instanceof names also end the
			// modifier (type is none: "export type\n* from 'm'" is one statement).
			if afterModifierStates[int(stack[len(stack)-1].state)] {
				if (startsName(tok) || tok == token.STRINGLITERAL || tok == token.ATSIGN) && !s.forOfTarget(tok, stack, endState) {
					restricted = true
				} else if lastToken != token.TYPE && (startsMemberName(tok) || tok == token.IN || tok == token.INSTANCEOF) {
					_, canExpr := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.DOT), endState)
					restricted = !canExpr
				}
			}
		case token.STATIC:
			// "static\nclass A {}" is two statements as well. In class bodies, only a decorator
			// starts another member: the name of a static member can be on the next line.
			if afterModifierStates[int(stack[len(stack)-1].state)] {
				switch {
				case tok == token.ATSIGN:
					restricted = true
				case startsName(tok) && !s.forOfTarget(tok, stack, endState):
					_, restricted = reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.DOT), endState)
				}
			}
		case token.ASSERTS:
			// "asserts\nx" is a type named asserts followed by x.
			restricted = startsName(tok) && afterAssertsStates[int(stack[len(stack)-1].state)] && !s.forOfTarget(tok, stack, endState)
		case token.GT:
			// In TypeScript, JSX elements are unary expressions: "x = <a/>\n(b)" is two statements.
			// (The lexer expects an operator after an element, and an operand after any other '>'.)
			switch tok {
			case token.LPAREN, token.LBRACK, token.NOSUBSTITUTIONTEMPLATE, token.TEMPLATEHEAD:
				restricted = s.lexer.Dialect == TypescriptJsx && lexState <= StateTemplateExprDiv && lexState&1 == 1
			}
		case token.STRINGLITERAL:
			// Assert clauses should appear on the same line.
			restricted = tok == token.ASSERT && noLineBreakStates[int(stack[len(stack)-1].state)]
		}

		if restricted {
			return restrictedSC()
		}
	}

	// Simulate all pending reductions and check if the current next token
	// will be accepted by the parser.
	state, success := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, ret.symbol, endState)

	if newLine && success && (tok == token.PLUSPLUS || tok == token.MINUSMINUS || tok == token.AS ||
		tok == token.SATISFIES || tok == token.EXCL || tok == token.ASSIGNGT || tok == token.EXTENDS ||
		tok == token.IS) {
		if noLineBreakStates[int(state)] {
			return restrictedSC()
		}
	}
	if newLine && success && (tok == token.LT || tok == token.LBRACK || tok == token.QUEST) && sameLineInTypeStates[int(state)] {
		// Type arguments, the brackets of array and indexed access types, and the '?' of
		// optional tuple elements start on the same line.
		return restrictedSC()
	}

	if success {
		return ret
	}

	if tok == token.RBRACE {
		// Not all closing braces require a semicolon. Double checking.
		if _, success = reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.SEMICOLON), endState); success || lastToken == token.DOT {
			// We always insert a semicolon between a dot and a closing brace.
			return insertSC()
		}
		return ret
	}

	if newLine || tok == token.EOI {
		return insertSC()
	}

	if lastToken == token.RPAREN && doWhileStates[int(gotoState(state, int32(token.SEMICOLON)))] {
		return insertSC()
	}
	return ret
}

// insertSC inserts and reports a semicolon before next, unless there is an overriding rule
// forbidding insertion in this particular location (then it returns next and false).
func (s *TokenStream) insertSC(next symbol, stack []stackEntry, endState int16, offset, prevEndLine, lexState, lexStack int) (symbol, bool) {
	if !s.recoveryMode && len(stack) > 0 {
		if stack[len(stack)-1].state == noInsertedSemicolonState {
			// Only a real semicolon ends "using of;" (a lookahead).
			return next, false
		}
		// Note: the reductions before the semicolon can differ from those before the next token.
		if state, ok := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.SEMICOLON), endState); ok {
			stateAfterSC := gotoState(state, int32(token.SEMICOLON))
			if stateAfterSC == emptyStatementState || forSCStates[int(stateAfterSC)] {
				// ".. a semicolon is never inserted automatically if the semicolon would
				// then be parsed as an empty statement or if that semicolon would become
				// one of the two semicolons in the header of a for statement."
				return next, false
			}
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
		s.lastLine = prevEndLine
		s.lastEndLine = prevEndLine
	} else {
		s.delayed = next
	}
	ret := symbol{int32(token.SEMICOLON), offset, offset}
	if s.listener != nil {
		// Note: lookaheads do not report inserted semicolons.
		s.listener(InsertedSemicolon, offset, offset)
	}
	return ret, true
}

// beforeColon reports whether an expression starting after the top of the stack can end at a
// colon of a conditional or case clause, so that a typed arrow function starting there must be
// followed by a colon (see StartOfArrowFunction). This holds for the true branch of a conditional,
// a case expression, and any nested false branch, assigned value, comma operand, yield operand, or
// arrow body of an expression starting at such a position.
//
// It must be called at every marker of colonRoles: it remembers the positions before a colon that
// are still on the stack, and so knows the answer for the enclosing expression.
func (s *TokenStream) beforeColon(stack []stackEntry) bool {
	role := int(colonRoles[stack[len(stack)-1].state])
	start := len(stack) - max(role, 1) // of the enclosing expression, for positive roles
	depths := s.colonDepths
	for len(depths) > 0 && depths[len(depths)-1] > start {
		depths = depths[:len(depths)-1]
	}
	ret := role < 0
	if role > 0 && len(depths) > 0 && depths[len(depths)-1] == start {
		// If start is still at a marker, it is the remembered one: all markers pass through here.
		ret = colonRoles[stack[start-1].state] != 0
	}
	if ret {
		depths = append(depths, len(stack))
	}
	s.colonDepths = depths
	return ret
}

// colonRoles maps the parser states of the markers that beforeColon looks at to -1 for positions
// before a colon, and to the number of symbols before the marker for the others.
var colonRoles = func() []int8 {
	roles := make([]int8, len(tmAction))
	for _, m := range []struct {
		states map[int]bool
		role   int8
	}{
		{beforeColonStates, -1},
		{checkedBodyStates, -1},
		{yieldValueStates, 1},     // 'yield'
		{arrowBodyStates, 2},      // BindingIdentifier '=>'
		{assignedValueStates, 2},  // LeftHandSideExpression '=' (or AssignmentOperator)
		{nextOperandStates, 2},    // Expression ','
		{delegatedValueStates, 2}, // 'yield' '*'
		{parenArrowBodyStates, 3}, // (?= StartOfArrowFunction) FormalParameters '=>'
		{asyncArrowBodyStates, 4}, // 'async' (?= StartOfAsyncArrowFunction) ArrowParameters '=>'
		{falseBranchStates, 4},    // BinaryExpression '?' AssignmentExpression ':'
	} {
		for state := range m.states {
			if roles[state] != 0 {
				panic("a state with two colon markers")
			}
			roles[state] = m.role
		}
	}
	return roles
}()

// forOfTarget reports whether tok is the of of a for-of loop whose target is the previous token,
// as in "for (using\nof x)".
func (s *TokenStream) forOfTarget(tok token.Type, stack []stackEntry, endState int16) bool {
	if tok != token.OF {
		return false
	}
	state, ok := reduceAll(stack[:len(stack)-1], stack[len(stack)-1].state, int32(token.OF), endState)
	return ok && forOfTargetStates[int(state)]
}

// session returns the session for the lookaheads that the stream starts. (They are rare, so it is
// allocated on first use; the parser keeps its own session on the stack.)
//
// All copies of the stream must share it, since the stream also starts lookaheads in lookaheads, and
// those overlap: running the nested ones again each time would take exponential time.
func (s *TokenStream) session() *session {
	if s.laSession == nil {
		s.laSession = &session{}
	}
	return s.laSession
}

// startsTypeArguments reports whether the '<<' token just scanned is '<' followed by type
// arguments of a call or an instantiation expression.
func (s *TokenStream) startsTypeArguments(ctx context.Context) bool {
	start := s.lexer.tokenOffset
	session := s.session() // before the copy, which shares it
	la := s.Copy()
	la.lexer.rewind(start + 1)
	la.lexer.token = token.LT
	la.lexer.lastEnd = start + 1
	la.lastToken = token.LT
	la.lastEnd = start + 1
	la.lastLine = s.lexer.Line()
	la.lastEndLine = la.lastLine
	ok, _ := AtStartOfParametrizedCall(ctx, &la, symbol{int32(token.LT), start, start + 1}, session)
	return ok
}

// htmlComment returns the end of an HTML-like comment (Annex B) that starts with the token just
// scanned, or -1. In scripts, "<!--" starts a comment anywhere, and "-->" as the first token of a
// line (or of the input). Both extend to the end of the line.
func (s *TokenStream) htmlComment(tok, lastToken token.Type, lastEnd, lastEndLine int) int {
	start, end := s.lexer.Pos()
	src := s.lexer.source
	switch tok {
	case token.LT:
		if !strings.HasPrefix(src[end:], "!--") {
			return -1
		}
	case token.MINUSMINUS:
		if end >= len(src) || src[end] != '>' {
			return -1
		}
		if lastToken != token.UNAVAILABLE && s.lexer.Line() == lastEndLine && !hasLineTerminator(src[lastEnd:start]) {
			return -1
		}
	default:
		return -1
	}
	for i := end; i < len(src); i++ {
		switch src[i] {
		case '\n', '\r':
			return i
		case 0xe2: // LS and PS are e2 80 a8 and e2 80 a9 in UTF-8.
			if i+2 < len(src) && src[i+1] == 0x80 && (src[i+2] == 0xa8 || src[i+2] == 0xa9) {
				return i
			}
		}
	}
	return len(src)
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
	case token.RPAREN, token.RBRACE, token.GT, token.AWAIT, token.YIELD, token.DEFAULT, token.OF,
		token.EXCL, token.PLUSPLUS, token.MINUSMINUS:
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
