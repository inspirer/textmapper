package gen

import (
	"strings"
	"unicode/utf8"
)

// FormatRust normalizes the layout of a generated Rust file the way rustfmt would: it removes
// trailing whitespace, blank lines at the start and at the end of blocks and repeated blank
// lines, and splits function signatures that do not fit into a line. Text inside string literals
// is left intact.
func FormatRust(content string) string {
	lines := strings.Split(content, "\n")
	inStr := rustLinesInString(lines)
	var out []string
	blank := false // there is a pending blank line
	for i, line := range lines {
		if inStr[i] {
			// The line starts inside a string literal.
			if blank {
				out = append(out, "")
				blank = false
			}
			out = append(out, line)
			continue
		}
		if i+1 == len(lines) || !inStr[i+1] {
			line = strings.TrimRight(line, " \t")
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" && (i+1 == len(lines) || !inStr[i+1]) {
			blank = len(out) > 0 && !strings.HasSuffix(out[len(out)-1], "{")
			continue
		}
		if blank && !strings.HasPrefix(trimmed, "}") {
			out = append(out, "")
		}
		blank = false
		out = append(out, rustSplitSignature(line)...)
	}
	return strings.Join(out, "\n") + "\n"
}

// rustIndent indents the lines of Rust code by n spaces, except for empty lines and lines that
// start inside string literals.
func rustIndent(code string, n int) string {
	lines := strings.Split(code, "\n")
	inStr := rustLinesInString(lines)
	in := strings.Repeat(" ", n)
	for i, line := range lines {
		if line != "" && !inStr[i] {
			lines[i] = in + line
		}
	}
	return strings.Join(lines, "\n")
}

// rustLinesInString reports for each line whether it starts inside a string literal (including
// raw strings), where whitespace is significant.
func rustLinesInString(lines []string) []bool {
	ret := make([]bool, len(lines))
	const (
		code = iota
		str
		rawStr
		blockComment
	)
	state := code
	hashes := 0 // raw strings: the number of hashes
	depth := 0  // block comments: the nesting level
	for i, line := range lines {
		ret[i] = state == str || state == rawStr
		for j := 0; j < len(line); j++ {
			c := line[j]
			switch state {
			case code:
				switch {
				case c == '/' && j+1 < len(line) && line[j+1] == '/':
					j = len(line)
				case c == '/' && j+1 < len(line) && line[j+1] == '*':
					state, depth = blockComment, 1
					j++
				case c == '"':
					state = str
				case c == '\'':
					// A character literal or a lifetime.
					if j+1 < len(line) && line[j+1] == '\\' {
						k := strings.IndexByte(line[j+2:], '\'')
						if k >= 0 {
							j += 2 + k
						}
					} else if j+1 < len(line) {
						_, w := utf8.DecodeRuneInString(line[j+1:])
						if j+1+w < len(line) && line[j+1+w] == '\'' {
							j += 1 + w
						}
					}
				case (c == 'r' || c == 'b' || c == 'c') && (j == 0 || !isRustIdentChar(line[j-1])):
					// Raw strings: r"", r#""#, br"", cr"".
					k := j
					if c != 'r' && k+1 < len(line) && line[k+1] == 'r' {
						k++
					}
					if line[k] != 'r' {
						continue
					}
					n := 0
					for k+1+n < len(line) && line[k+1+n] == '#' {
						n++
					}
					if k+1+n < len(line) && line[k+1+n] == '"' {
						state, hashes = rawStr, n
						j = k + 1 + n
					}
				}
			case str:
				switch c {
				case '\\':
					j++
				case '"':
					state = code
				}
			case rawStr:
				if c == '"' && j+hashes < len(line) && strings.Count(line[j+1:j+1+hashes], "#") == hashes {
					state = code
					j += hashes
				}
			case blockComment:
				switch {
				case c == '*' && j+1 < len(line) && line[j+1] == '/':
					depth--
					j++
					if depth == 0 {
						state = code
					}
				case c == '/' && j+1 < len(line) && line[j+1] == '*':
					depth++
					j++
				}
			}
		}
	}
	return ret
}

func isRustIdentChar(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// rustSplitSignature puts the parameters of a function signature that does not fit into a line on
// separate lines, as rustfmt does.
func rustSplitSignature(line string) []string {
	if len(line) <= rustMaxWidth {
		return []string{line}
	}
	trimmed := strings.TrimLeft(line, " ")
	indent := line[:len(line)-len(trimmed)]
	rest := trimmed
	for _, prefix := range []string{"pub(crate) ", "pub(super) ", "pub ", "const ", "unsafe ", "async "} {
		rest = strings.TrimPrefix(rest, prefix)
	}
	if !strings.HasPrefix(rest, "fn ") {
		return []string{line}
	}
	// Find the opening parenthesis of the parameters (after the generic parameters).
	start := len(trimmed) - len(rest)
	open := -1
	angle := 0
	for i := start; i < len(trimmed); i++ {
		switch trimmed[i] {
		case '<':
			angle++
		case '>':
			if trimmed[i-1] != '-' {
				angle--
			}
		case '(':
			if angle == 0 {
				open = i
			}
		}
		if open >= 0 {
			break
		}
	}
	if open < 0 {
		return []string{line}
	}
	var params []string
	depth := 0
	last := open + 1
	end := -1
	for i := open; i < len(trimmed) && end < 0; i++ {
		switch c := trimmed[i]; c {
		case '(', '[', '{', '<':
			depth++
		case '>':
			if trimmed[i-1] != '-' {
				depth--
			}
		case ']', '}':
			depth--
		case ')':
			depth--
			if depth == 0 {
				end = i
			}
		case ',':
			if depth == 1 {
				params = append(params, strings.TrimSpace(trimmed[last:i]))
				last = i + 1
			}
		}
	}
	if end < 0 {
		return []string{line}
	}
	if p := strings.TrimSpace(trimmed[last:end]); p != "" {
		params = append(params, p)
	}
	tail := trimmed[end+1:]
	if len(params) == 0 || !(strings.HasSuffix(tail, " {") || strings.HasSuffix(tail, ";")) {
		return []string{line}
	}
	ret := []string{indent + trimmed[:open+1]}
	for _, p := range params {
		ret = append(ret, indent+"    "+p+",")
	}
	return append(ret, indent+")"+tail)
}
