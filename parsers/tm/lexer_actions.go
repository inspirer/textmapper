package tm

import (
	"strings"
	"unicode/utf8"

	"github.com/inspirer/textmapper/parsers/tm/token"
)

// trackHeader follows the tokens of the grammar header ("language name(target);") to find out
// the target language of the semantic actions.
func (l *Lexer) trackHeader(tok token.Type) {
	switch {
	case tok == token.COMMENT || tok == token.MULTILINECOMMENT:
	case l.header == 0 && tok == token.LANGUAGE:
		l.header = 1
	case l.header == 1:
		l.header = 2 // the name of the language
	case l.header == 2 && tok == token.LPAREN:
		l.header = 3
	case l.header == 3:
		l.rustCode = l.Text() == "rust"
		l.header = 4
	default:
		l.header = 4
	}
}

// rustCharLiteral reports whether a quote followed by s starts a character literal in Rust code.
// Otherwise, the quote starts a lifetime or a label, such as 'a.
func rustCharLiteral(s string) bool {
	if strings.HasPrefix(s, `\`) {
		return true
	}
	_, w := utf8.DecodeRuneInString(s)
	return w < len(s) && s[w] == '\''
}

func (l *Lexer) skipAction() bool {
	open := 1
	var openQuote rune
	for open > 0 {
		var skipNext bool
		switch l.ch {
		case -1:
			return false
		case '{':
			if openQuote == 0 {
				open++
			}
		case '}':
			if openQuote == 0 {
				open--
			}
		case '\'', '"':
			if openQuote == 0 {
				if l.ch == '\'' && l.rustCode && !rustCharLiteral(l.source[l.scanOffset:]) {
					break // a lifetime or a label
				}
				openQuote = l.ch
			} else if l.ch == openQuote {
				openQuote = 0
			}
		case '\\':
			skipNext = openQuote != 0
		case '/':
			if openQuote != 0 || l.scanOffset >= len(l.source) {
				break
			}
			switch l.source[l.scanOffset] {
			case '*':
				end := strings.Index(l.source[l.scanOffset+1:], "*/")
				if end >= 0 {
					end += l.scanOffset + 3
					l.rewind(end)
					continue
				}
			case '/':
				end := strings.Index(l.source[l.scanOffset+1:], "\n")
				if end >= 0 {
					end += l.scanOffset + 2
					l.rewind(end)
					continue
				}
			}
		case '\n':
			l.line++
		}

		// Scan the next character.
		// Note: the following code is inlined to avoid performance implications.
	next:
		l.offset = l.scanOffset
		if l.offset < len(l.source) {
			r, w := rune(l.source[l.offset]), 1
			if r >= 0x80 {
				// not ASCII
				r, w = utf8.DecodeRuneInString(l.source[l.offset:])
			}
			l.scanOffset += w
			l.ch = r
			if skipNext {
				skipNext = false
				goto next
			}
		} else {
			l.ch = -1 // EOI
		}

	}
	return true
}
