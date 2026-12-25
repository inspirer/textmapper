package rust

import (
	"strings"
	"unicode/utf8"

	"github.com/inspirer/textmapper/parsers/rust/token"
)

// Edition is an edition of the Rust language. Editions change the set of keywords and
// reserve some prefixed literals.
type Edition int

// Supported editions.
const (
	Edition2015 Edition = iota
	Edition2018
	Edition2021
	Edition2024
)

// Keywords occupy a contiguous range of token types, starting with `_`.
const (
	firstKeyword = token.UNDERSCORE
	lastKeyword  = token.WRAP_BINDER_KW
)

// afterNext applies the rules that depend on the edition and on the character that
// follows a token.
func (l *Lexer) afterNext(tok token.Type) token.Type {
	switch l.State {
	case StateSuffix:
		return tok
	case StateStart:
		if tok != token.SHEBANG {
			l.State = StateInitial
		}
	}
	if l.offset-l.tokenOffset > 2 && l.source[l.tokenOffset+1] == '#' && (tok == token.IDENT || tok >= firstKeyword && tok <= lastKeyword) {
		// Raw identifiers and forced keywords are taken literally.
		return tok
	}

	switch tok {
	case token.DYN_KW:
		// In 2015, `dyn` is a keyword only in front of a bound, and only in types. The token
		// stream checks the latter.
		if l.Edition < Edition2018 && !l.startsBound() {
			tok = token.IDENT
		}
	case token.ASYNC_KW, token.AWAIT_KW, token.TRY_KW:
		if l.Edition < Edition2018 {
			tok = token.IDENT
		}
	case token.GEN_KW:
		if l.Edition < Edition2024 {
			tok = token.IDENT
		}
	}

	// Since the 2021 edition, an identifier (or a keyword) immediately followed by `#`, `"`
	// or `'` is a reserved prefix, and so is a lifetime followed by `#` (raw lifetimes are
	// exempt).
	if l.Edition >= Edition2021 && (l.ch == '#' || l.ch == '"' || l.ch == '\'') {
		switch {
		case tok == token.IDENT || tok >= firstKeyword && tok <= lastKeyword:
			tok = token.INVALID_TOKEN
		case tok == token.LIFETIME_IDENT:
			if l.ch == '#' && !strings.HasPrefix(l.source[l.tokenOffset:l.offset], "'r#") {
				tok = token.INVALID_TOKEN
			}
		}
	}
	return tok
}

// startsBound reports whether the next token can start a trait bound: an identifier, a
// lifetime, `?`, `for` or `(`.
func (l *Lexer) startsBound() bool {
	c := *l
	// Peek under 2018 rules so a following `dyn` does not recurse back into startsBound().
	// Edition 2018 keywords (async/await/dyn/try) are identifiers in 2015 and can start a bound.
	c.Edition = Edition2018
	tok := c.Next()
	for tok == token.COMMENT {
		tok = c.Next()
	}
	switch tok {
	case token.IDENT, token.LIFETIME_IDENT, token.QUESTION, token.FOR_KW, token.L_PAREN,
		token.SELF_TYPE_KW, token.SUPER_KW, token.CRATE_KW, token.SELF_KW,
		token.ASYNC_KW, token.AWAIT_KW, token.DYN_KW, token.TRY_KW:
		return true
	}
	return tok >= token.AUTO_KW && tok <= token.YEET_KW
}

// atFileStart reports whether the current token starts the file (after a byte order mark).
func (l *Lexer) atFileStart() bool {
	return l.tokenOffset == 0 || l.tokenOffset == len(bomSeq) && strings.HasPrefix(l.source, bomSeq)
}

// shebang handles `#!` in the start state. It is a shebang line only at the beginning of
// the file and only if the next token (ignoring whitespace and regular comments) is not `[`.
func (l *Lexer) shebang() token.Type {
	if !l.atFileStart() || startsAttribute(l.source[l.offset:]) {
		l.rewind(l.tokenOffset + 1)
		return token.POUND
	}
	if i := strings.IndexByte(l.source[l.offset:], '\n'); i >= 0 {
		l.rewind(l.offset + i + 1)
	} else {
		l.rewind(len(l.source))
	}
	return token.SHEBANG
}

// startsAttribute reports whether s, after whitespace and comments that are not doc
// comments, starts with `[`.
func startsAttribute(s string) bool {
	for {
		s = strings.TrimLeftFunc(s, isWhitespace)
		switch {
		case strings.HasPrefix(s, "//") && !isLineDoc(s):
			i := strings.IndexByte(s, '\n')
			if i < 0 {
				return false
			}
			s = s[i:]
		case strings.HasPrefix(s, "/*") && !isBlockDoc(s):
			n, ok := blockCommentLen(s)
			if !ok {
				return false
			}
			s = s[n:]
		default:
			return strings.HasPrefix(s, "[")
		}
	}
}

func isWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0x200e, 0x200f, 0x2028, 0x2029:
		return true
	}
	return false
}

func isHorizontalWhitespace(c byte) bool {
	return c == ' ' || c == '\t'
}

// isLineDoc reports whether a line comment is a doc comment (`///` but not `////`, or `//!`).
func isLineDoc(s string) bool {
	return strings.HasPrefix(s, "//!") || strings.HasPrefix(s, "///") && !strings.HasPrefix(s, "////")
}

// isBlockDoc reports whether a block comment is a doc comment (`/**` except `/***` and
// `/**/`, or `/*!`).
func isBlockDoc(s string) bool {
	if strings.HasPrefix(s, "/*!") {
		return true
	}
	return strings.HasPrefix(s, "/**") && !strings.HasPrefix(s, "/***") && !strings.HasPrefix(s, "/**/")
}

// blockCommentLen returns the length of the (nested) block comment at the start of s, and
// false if it is not terminated.
func blockCommentLen(s string) (int, bool) {
	depth := 0
	for i := 0; i+1 < len(s); {
		switch {
		case s[i] == '/' && s[i+1] == '*':
			depth++
			i += 2
		case s[i] == '*' && s[i+1] == '/':
			depth--
			i += 2
			if depth == 0 {
				return i, true
			}
		default:
			i++
		}
	}
	return len(s), false
}

// blockComment consumes a block comment after its opening `/*`.
func (l *Lexer) blockComment() token.Type {
	n, ok := blockCommentLen(l.source[l.tokenOffset:])
	l.rewind(l.tokenOffset + n)
	text := l.source[l.tokenOffset:l.offset]
	switch {
	case !ok:
		return token.INVALID_TOKEN
	case !isBlockDoc(text):
		return token.COMMENT
	case hasBareCR(text):
		return token.INVALID_TOKEN
	case text[2] == '!':
		return token.INNER_DOC_COMMENT
	default:
		return token.OUTER_DOC_COMMENT
	}
}

// docComment rejects line doc comments containing carriage returns that do not end a line.
func (l *Lexer) docComment(tok token.Type) token.Type {
	text := l.source[l.tokenOffset:l.offset]
	if i := strings.IndexByte(text, '\r'); i >= 0 && (i != len(text)-1 || l.ch != '\n') {
		return token.INVALID_TOKEN
	}
	return tok
}

// hasBareCR reports whether s contains a carriage return that is not followed by a line feed.
func hasBareCR(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' && (i+1 == len(s) || s[i+1] != '\n') {
			return true
		}
	}
	return false
}

// frontmatter validates a frontmatter block once the blank lines in front of it and its opening
// line have been matched. The opening fence must start a line and have at most 255 dashes, the
// block must be closed by a line with the same number of dashes followed by optional horizontal
// whitespace, and every carriage return in between must be followed by a line feed. If any of
// this fails, the text is tokenized as regular Rust: the blank lines become whitespace and the
// dashes become minus signs.
func (l *Lexer) frontmatter(space *bool) token.Type {
	src := l.source
	start := l.tokenOffset
	fence := start + strings.IndexByte(src[start:l.offset], '-')
	n := strings.IndexFunc(src[fence:], func(r rune) bool { return r != '-' })

	end, ok := frontmatterEnd(src, fence, n, l.offset)
	if ok && (fence != start || l.atFileStart() || src[start-1] == '\n') {
		l.rewind(end)
		return token.FRONTMATTER
	}
	if fence != start {
		// Leading blank lines.
		l.rewind(fence)
		*space = true
		return token.WHITESPACE
	}
	l.rewind(start + 1)
	return token.MINUS
}

// frontmatterEnd returns the end of a frontmatter block opened by n dashes at offset fence,
// with the opening line ending at offset body.
func frontmatterEnd(src string, fence, n, body int) (int, bool) {
	if n > 255 {
		return 0, false
	}
	i := strings.Index(src[body-1:], "\n"+src[fence:fence+n])
	if i < 0 {
		return 0, false
	}
	closeStart := body + i
	if hasBareCR(src[body:closeStart]) {
		return 0, false
	}
	closeEnd := closeStart + n
	end := len(src)
	if nl := strings.IndexByte(src[closeEnd:], '\n'); nl >= 0 {
		end = closeEnd + nl + 1
	}
	rest := src[closeEnd:end]
	if strings.HasPrefix(rest, "-") {
		return 0, false // the closing fence is longer than the opening one
	}
	if strings.HasSuffix(rest, "\r\n") {
		rest = rest[:len(rest)-2]
	} else {
		rest = strings.TrimSuffix(rest, "\n")
	}
	for i := 0; i < len(rest); i++ {
		if !isHorizontalWhitespace(rest[i]) {
			return 0, false
		}
	}
	return end, true
}

// rawIdent rejects raw identifiers that cannot be raw.
func (l *Lexer) rawIdent() token.Type {
	if cannotBeRaw(l.source[l.tokenOffset+2 : l.offset]) {
		return token.INVALID_TOKEN
	}
	return token.IDENT
}

func cannotBeRaw(name string) bool {
	switch name {
	case "_", "crate", "self", "super", "Self":
		return true
	}
	return false
}

// rawLifetime handles `'r#name`, which is a raw lifetime since the 2021 edition, and the
// lifetime `'r` followed by `#name` before.
func (l *Lexer) rawLifetime() token.Type {
	if l.Edition < Edition2021 {
		l.rewind(l.tokenOffset + 2)
		return token.LIFETIME_IDENT
	}
	if l.ch == '\'' || cannotBeRaw(l.source[l.tokenOffset+3:l.offset]) {
		return token.INVALID_TOKEN
	}
	return token.LIFETIME_IDENT
}

// forcedKeyword handles `k#name`: a keyword token since the 2021 edition (or an error if
// name is not a keyword), and the identifier `k` followed by `#name` before.
func (l *Lexer) forcedKeyword() token.Type {
	if l.Edition < Edition2021 {
		l.rewind(l.tokenOffset + 1)
		return token.IDENT
	}
	if tok, ok := keywords[l.source[l.tokenOffset+2:l.offset]]; ok {
		return tok
	}
	return token.INVALID_TOKEN
}

// keywords maps all keywords (strict, edition-dependent, weak and forced-only) to their
// tokens.
var keywords = func() map[string]token.Type {
	m := make(map[string]token.Type)
	for tok := firstKeyword; tok <= lastKeyword; tok++ {
		name := tok.String()
		if strings.HasSuffix(name, "_KW") {
			// Forced-only keywords have no text of their own: OFFSET_OF_KW is "offset_of".
			name = strings.ToLower(strings.TrimSuffix(name, "_KW"))
		}
		m[name] = tok
	}
	return m
}()

// reservedPound handles `#"` and `##`, reserved since the 2024 edition.
func (l *Lexer) reservedPound() token.Type {
	if l.Edition < Edition2024 {
		l.rewind(l.tokenOffset + 1)
		return token.POUND
	}
	return token.INVALID_TOKEN
}

// intBeforeDot handles an integer that is directly followed by `..` or by `.` and an
// identifier: only the integer is consumed.
func (l *Lexer) intBeforeDot() token.Type {
	text := l.source[l.tokenOffset:l.offset]
	dot := strings.IndexByte(text, '.')
	l.rewind(l.tokenOffset + dot)
	text = text[:dot]
	if len(text) >= 2 && text[0] == '0' {
		var digits string
		switch text[1] {
		case 'b':
			digits = "01"
		case 'o':
			digits = "01234567"
		case 'x':
			digits = "0123456789abcdefABCDEF"
		default:
			return token.INT_NUMBER
		}
		body := strings.Trim(text[2:], "_")
		if body == "" || strings.Trim(body, digits+"_") != "" {
			return token.INVALID_TOKEN
		}
	}
	return token.INT_NUMBER
}

// literalSuffixEnd returns the end of the literal suffix (an identifier) starting at
// offset, or offset if there is none.
func (l *Lexer) literalSuffixEnd(offset int) int {
	c := *l
	c.rewind(offset)
	c.State = StateSuffix
	if tok := c.Next(); tok != token.INVALID_TOKEN && tok != token.EOI {
		return c.offset
	}
	return offset
}

// rawString consumes a raw string literal after its opening delimiter (r#*").
func (l *Lexer) rawString(tok token.Type) token.Type {
	open := l.source[l.tokenOffset:l.offset]
	if tok == token.C_STRING && l.Edition < Edition2021 {
		// Before 2021, `cr` is an identifier.
		l.rewind(l.tokenOffset + 2)
		return token.IDENT
	}
	hashes := strings.Count(open, "#")
	closing := `"` + open[strings.IndexByte(open, 'r')+1:len(open)-1]
	i := strings.Index(l.source[l.offset:], closing)
	if i < 0 {
		l.rewind(len(l.source))
		return token.INVALID_TOKEN
	}
	content := l.source[l.offset : l.offset+i]
	end := l.offset + i + len(closing)
	l.rewind(l.literalSuffixEnd(end))
	if hashes > 255 || hasBareCR(content) || l.source[end:l.offset] == "_" {
		return token.INVALID_TOKEN
	}
	switch tok {
	case token.BYTE_STRING:
		for i := 0; i < len(content); i++ {
			if content[i] >= 0x80 {
				return token.INVALID_TOKEN
			}
		}
	case token.C_STRING:
		if strings.IndexByte(content, 0) >= 0 {
			return token.INVALID_TOKEN
		}
	}
	return tok
}

// malformedRawString handles the opening delimiter of a raw string that is not followed by a
// quote. Before 2021, C strings do not exist, so `cr#x` is the identifier `cr` followed by `#`
// and `x`.
func (l *Lexer) malformedRawString() token.Type {
	if l.source[l.tokenOffset] == 'c' && l.Edition < Edition2021 {
		l.rewind(l.tokenOffset + 2)
		return token.IDENT
	}
	return token.INVALID_TOKEN
}

// escapeMode selects the rules for escapes and characters in a quoted literal.
type escapeMode int

const (
	modeChar escapeMode = iota
	modeByte
	modeStr
	modeByteStr
	modeCStr
)

// quoted validates a character, byte, string, byte string or C string literal (other than
// raw strings) once its boundaries are known: escapes must be valid, byte literals must be
// ASCII, C strings cannot contain NUL, and carriage returns must end lines.
func (l *Lexer) quoted(tok token.Type) token.Type {
	text := l.source[l.tokenOffset:l.offset]
	var mode escapeMode
	var q byte = '"'
	switch tok {
	case token.CHAR:
		mode, q = modeChar, '\''
	case token.BYTE:
		mode, q = modeByte, '\''
	case token.STRING:
		mode = modeStr
	case token.BYTE_STRING:
		mode = modeByteStr
	case token.C_STRING:
		if l.Edition < Edition2021 {
			// Before 2021, `c` is an identifier.
			l.rewind(l.tokenOffset + 1)
			return token.IDENT
		}
		mode = modeCStr
	}
	open := strings.IndexByte(text, q)
	close := strings.LastIndexByte(text, q)
	content, suffix := text[open+1:close], text[close+1:]
	if suffix == "_" {
		return token.INVALID_TOKEN
	}
	var ok bool
	if mode == modeChar || mode == modeByte {
		ok = validChar(content, mode)
	} else {
		ok = validString(content, mode)
	}
	if !ok {
		return token.INVALID_TOKEN
	}
	return tok
}

// validChar checks the content of a character or byte literal: exactly one character or
// one escape sequence.
func validChar(s string, mode escapeMode) bool {
	if s == "" {
		return false
	}
	if s[0] == '\\' {
		n, ok := escape(s, mode)
		return ok && n == len(s)
	}
	r, n := utf8.DecodeRuneInString(s)
	switch {
	case r == '\n' || r == '\r' || r == '\t' || r == '\'':
		return false
	case mode == modeByte && r >= utf8.RuneSelf:
		return false
	}
	return n == len(s)
}

// validString checks the content of a string, byte string or C string literal.
func validString(s string, mode escapeMode) bool {
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '\\':
			if i+1 < len(s) && (s[i+1] == '\n' || s[i+1] == '\r' && i+2 < len(s) && s[i+2] == '\n') {
				// A line continuation skips all ASCII whitespace that follows.
				i++
				for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
					i++
				}
				continue
			}
			n, ok := escape(s[i:], mode)
			if !ok {
				return false
			}
			i += n
		case c == '\r':
			if i+1 == len(s) || s[i+1] != '\n' {
				return false
			}
			i += 2
		case c == 0 && mode == modeCStr:
			return false
		case c >= utf8.RuneSelf && mode == modeByteStr:
			return false
		default:
			i++
		}
	}
	return true
}

// escape validates the escape sequence at the start of s (s[0] is a backslash) and returns
// its length.
func escape(s string, mode escapeMode) (int, bool) {
	if len(s) < 2 {
		return 0, false
	}
	switch s[1] {
	case 'n', 'r', 't', '\\', '\'', '"':
		return 2, true
	case '0':
		return 2, mode != modeCStr
	case 'x':
		if len(s) < 4 || !isHex(s[2]) || !isHex(s[3]) {
			return 0, false
		}
		v := hexValue(s[2])<<4 | hexValue(s[3])
		switch {
		case v > 0x7f && (mode == modeChar || mode == modeStr):
			return 0, false
		case v == 0 && mode == modeCStr:
			return 0, false
		}
		return 4, true
	case 'u':
		if len(s) < 4 || s[2] != '{' || s[3] == '_' || s[3] == '}' {
			return 0, false
		}
		var value rune
		var digits int
		for i := 3; i < len(s); i++ {
			switch c := s[i]; {
			case c == '_':
			case c == '}':
				switch {
				case digits > 6, mode == modeByte || mode == modeByteStr:
					return 0, false
				case value > utf8.MaxRune, value >= 0xd800 && value <= 0xdfff:
					return 0, false
				case value == 0 && mode == modeCStr:
					return 0, false
				}
				return i + 1, true
			case isHex(c):
				digits++
				if digits <= 6 {
					value = value<<4 | rune(hexValue(c))
				}
			default:
				return 0, false
			}
		}
	}
	return 0, false
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexValue(c byte) int {
	switch {
	case c <= '9':
		return int(c - '0')
	case c >= 'a':
		return int(c-'a') + 10
	default:
		return int(c-'A') + 10
	}
}
