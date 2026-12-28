package js

import "strings"

// Copy forks the lexer in its current state.
func (l *Lexer) Copy() Lexer {
	ret := *l
	// Note: empty stack is okay for lookahead purposes, since the stack is
	// used for JSX tags and not within TS/JS code.
	ret.Stack = nil
	return ret
}

// lineBreakBefore reports whether a line terminator separates the last token from the token
// before it (comments in between do not count as tokens, but their line breaks do).
func (l *Lexer) lineBreakBefore() bool {
	// Note: splits and rewinds keep lastEnd at or before tokenOffset; the check is defensive.
	return l.lastEnd < l.tokenOffset && hasLineBreak(l.source[l.lastEnd:l.tokenOffset])
}

// atStart reports whether the last token starts the input (after an optional byte order mark).
func (l *Lexer) atStart() bool {
	return l.tokenOffset == 0 || l.tokenOffset == len(bomSeq) && strings.HasPrefix(l.source, bomSeq)
}
