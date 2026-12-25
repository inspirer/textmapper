package gen

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/inspirer/textmapper/grammar"
	"github.com/inspirer/textmapper/lex"
)

// Generated Rust code follows the default style of rustfmt, so that formatting a generated file
// changes nothing but (possibly) the code of semantic actions. Most of the templates are laid
// out by hand. The functions below make rustfmt's layout decisions for constructs whose shape
// depends on the grammar: tables, lists with trailing comments, or-patterns and signatures.

const (
	rustMaxWidth   = 100 // max_width
	rustArrayWidth = 60  // array_width
	rustShortItem  = 10  // short_array_element_width_threshold
)

// rustItem is an element of a list (an array literal, an enum or a struct) laid out by rustList.
type rustItem struct {
	// The item without the separating comma. Lines of multiline items after the first one are
	// indented as they appear in the output.
	text    string
	comment string // an optional trailing "//" comment
	raw     bool   // the item has no separating comma (match arms)

	// layout returns the item (a nested array or a struct literal) laid out at the given position
	// (see rustArray), or nil for items with a fixed text. flat is its one-line form, if any.
	layout func(indent, col, tail int) string
	flat   string
}

// at returns the text of the item that starts a line indented by indent spaces.
func (it rustItem) at(indent int) string {
	if it.layout != nil {
		tail := 1
		if it.raw {
			tail = 0
		}
		return it.layout(indent, indent, tail)
	}
	return it.text
}

// rustList collects the items of a list in templates and lays them out the way rustfmt does:
//
//	{{ $l := rust_list }}{{ range .Items }}{{ $l.Add .Text .Comment }}{{ end }}{{ $l.Table "static A: [u8; 2]" }}
type rustList struct {
	items []rustItem
}

func newRustList() *rustList {
	return &rustList{}
}

// Add appends an item with an optional trailing comment. It returns an empty string, so that it
// can be called from templates.
func (l *rustList) Add(text string, comment ...string) string {
	it := rustItem{text: text}
	if len(comment) > 0 && comment[0] != "" {
		it.comment = "// " + comment[0]
	}
	l.items = append(l.items, it)
	return ""
}

// AddRaw appends an item that does not get a separating comma, such as a match arm (which
// has its own comma unless its body is a block).
func (l *rustList) AddRaw(text string, comment ...string) string {
	l.Add(text, comment...)
	l.items[len(l.items)-1].raw = true
	return ""
}

// AddList appends a nested array.
func (l *rustList) AddList(nested *rustList) string {
	flat, _ := rustHorizontalArray(nested.items, 0, 0)
	l.items = append(l.items, rustItem{
		layout: func(indent, col, tail int) string { return rustArray(nested.items, indent, col, tail) },
		flat:   flat,
	})
	return ""
}

// AddInts appends integer items.
func (l *rustList) AddInts(arr []int) string {
	for _, v := range arr {
		l.items = append(l.items, rustItem{text: strconv.Itoa(v)})
	}
	return ""
}

// Len returns the number of items.
func (l *rustList) Len() int {
	return len(l.items)
}

// Table returns a declaration "decl = [items];" that starts a line at the module level.
func (l *rustList) Table(decl string) string {
	return rustAssignArray(decl, l.items, 0)
}

// Array returns an array literal that starts at the given column of a line indented by indent
// spaces and is followed by tail characters.
func (l *rustList) Array(indent, col, tail int) string {
	return rustArray(l.items, indent, col, tail)
}

// Vertical returns the items of an enum or a struct (one per line, with aligned trailing
// comments), indented by indent spaces. The result ends with a newline unless it is empty.
func (l *rustList) Vertical(indent int) string {
	if len(l.items) == 0 {
		return ""
	}
	return rustLayoutList(l.items, indent, false) + "\n"
}

// UseList returns the items as the last segment of a use declaration: a name or a list of names
// in braces.
func (l *rustList) UseList() string {
	if len(l.items) == 1 {
		return l.items[0].text
	}
	names := make([]string, len(l.items))
	for i, it := range l.items {
		names[i] = it.text
	}
	return "{" + strings.Join(names, ", ") + "}"
}

// Call returns a call of callee with the items as arguments, which starts a line indented by
// indent spaces and is followed by suffix (such as ";"). Like rustfmt, it puts the arguments on
// separate lines if they are wider than fn_call_width or do not fit into the line.
func (l *rustList) Call(indent int, callee, suffix string) string {
	args := make([]string, len(l.items))
	for i, it := range l.items {
		args[i] = it.text
	}
	return rustCall(indent, callee, suffix, args...)
}

// OrPattern returns the items as alternatives of a match arm pattern that starts a line indented
// by indent spaces.
func (l *rustList) OrPattern(indent int) string {
	alts := make([]string, len(l.items))
	for i, it := range l.items {
		alts[i] = it.text
	}
	return rustOrPattern(indent, alts...)
}

// rustIntTable returns a declaration "decl = [arr];" of a table of integers.
func rustIntTable(decl string, arr any) (string, error) {
	var items []rustItem
	switch arr := arr.(type) {
	case []int:
		for _, v := range arr {
			items = append(items, rustItem{text: strconv.Itoa(v)})
		}
	case []int32:
		for _, v := range arr {
			items = append(items, rustItem{text: strconv.Itoa(int(v))})
		}
	case []uint32:
		for _, v := range arr {
			items = append(items, rustItem{text: strconv.FormatUint(uint64(v), 10)})
		}
	case []bool:
		for _, v := range arr {
			items = append(items, rustItem{text: strconv.FormatBool(v)})
		}
	default:
		return "", fmt.Errorf("rust_int_table: unsupported type %T", arr)
	}
	return rustAssignArray(decl, items, 0), nil
}

// rustRuneRanges returns the declaration of the table of rune ranges of the lexer (decl must be
// "static TM_RUNE_RANGES: [MapRange; N]").
func rustRuneRanges(decl string, entries []lex.CompressedEntry) string {
	var items []rustItem
	for _, e := range entries {
		var vals []rustItem
		for _, v := range e.Vals {
			vals = append(vals, rustItem{text: strconv.Itoa(v)})
		}
		items = append(items, rustItem{layout: func(indent, col, tail int) string {
			in := strings.Repeat(" ", indent+4)
			val := rustArray(vals, indent+4, indent+4+len("val: &"), 1)
			return fmt.Sprintf("MapRange {\n%slo: %v,\n%shi: %v,\n%sdefault_val: %v,\n%sval: &%v,\n%v}",
				in, e.Lo, in, e.Hi, in, e.DefaultVal, in, val, strings.Repeat(" ", indent))
		}})
	}
	return rustAssignArray(decl, items, 0)
}

// rustAssignArray lays out "decl = [items];" (a static, a constant or a let statement) that
// starts a line indented by indent spaces. Like rustfmt, it keeps a short array on the same
// line, moves it to the next line if it fits there but not after the declaration, and lays out
// longer arrays on several lines.
func rustAssignArray(decl string, items []rustItem, indent int) string {
	if s, ok := rustHorizontalArray(items, indent+len(decl)+3, 1); ok {
		return decl + " = " + s + ";"
	}
	if s, ok := rustHorizontalArray(items, indent+4, 1); ok {
		return decl + " =\n" + strings.Repeat(" ", indent+4) + s + ";"
	}
	return decl + " = " + rustArray(items, indent, indent+len(decl)+3, 1) + ";"
}

// rustArray lays out an array literal that starts at column col of a line indented by indent
// spaces and is followed by tail characters.
func rustArray(items []rustItem, indent, col, tail int) string {
	if s, ok := rustHorizontalArray(items, col, tail); ok {
		return s
	}
	if len(items) == 1 && items[0].layout != nil && items[0].comment == "" {
		// rustfmt lets the only element (a nested array or a struct) overflow into the brackets.
		return "[" + items[0].layout(indent, col+1, tail+1) + "]"
	}
	mixed := true
	for _, it := range items {
		if it.layout != nil || len(it.text) > rustShortItem || !rustSimpleExpr(it.text) {
			mixed = false
			break
		}
	}
	return "[\n" + rustLayoutList(items, indent+4, mixed) + "\n" + strings.Repeat(" ", indent) + "]"
}

// rustHorizontalArray returns the array on one line if rustfmt would keep it on one line.
func rustHorizontalArray(items []rustItem, col, tail int) (string, bool) {
	total := 0
	for i, it := range items {
		text := it.text
		if it.layout != nil {
			text = it.flat
		}
		if it.comment != "" || text == "" || strings.Contains(text, "\n") {
			return "", false
		}
		if i > 0 {
			total += 2 // ", "
		}
		total += len(text)
	}
	limit := min(rustMaxWidth-col-2-tail, rustArrayWidth)
	if total > limit {
		return "", false
	}
	var sb strings.Builder
	sb.WriteByte('[')
	for i, it := range items {
		if i > 0 {
			sb.WriteString(", ")
		}
		if it.layout != nil {
			sb.WriteString(it.flat)
		} else {
			sb.WriteString(it.text)
		}
	}
	sb.WriteByte(']')
	return sb.String(), true
}

// rustSimpleExpr reports whether rustfmt considers an array element "simple" (a literal, a name,
// or a negated literal), which lets it pack several elements per line.
func rustSimpleExpr(s string) bool {
	s = strings.TrimPrefix(s, "-")
	if s == "" {
		return false
	}
	switch s[0] {
	case '"', '\'':
		return true
	}
	if strings.HasPrefix(s, `b'`) || strings.HasPrefix(s, `b"`) {
		return true
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' && i > 0 && s[0] >= '0' && s[0] <= '9') {
			return false
		}
	}
	return true
}

// rustLayoutList lays out the items of a list on separate lines (or, with mixed, as many items
// per line as fit), indented by indent spaces. Every item gets a trailing comma. Trailing comments
// of consecutive items are aligned. This follows write_list in rustfmt's lists.rs, including its
// quirks.
func rustLayoutList(items []rustItem, indent int, mixed bool) string {
	texts := make([]string, len(items))
	for i, it := range items {
		texts[i] = it.at(indent)
	}
	// Like in rustfmt, the first line of the result has no indentation (the caller writes it), so
	// it does not count in the width of that line below.
	var sb strings.Builder
	in := strings.Repeat(" ", indent)
	itemMaxWidth := -1 // the width of the widest item in the current group of comments, or -1
	lineLen := 0       // mixed: the width of the current line, without indentation
	width := rustMaxWidth - indent - 1
	prevComment := false
	wrapped := false
	for i, it := range items {
		first, last := i == 0, i == len(items)-1
		text := texts[i]
		if mixed {
			total := len(text)
			if it.comment != "" {
				total += len(it.comment) + 6 // rustfmt counts comments as /* ... */
			}
			if !last || wrapped {
				total++ // the comma (the trailing one counts only after the first line break)
			}
			if lineLen > 0 && lineLen+1+total > width || prevComment {
				sb.WriteString("\n" + in)
				lineLen = 0
				wrapped = true
			} else if lineLen > 0 {
				sb.WriteByte(' ')
				lineLen++
			}
			lineLen += total
		} else if !first {
			sb.WriteString("\n" + in)
		}
		multiline := strings.Contains(text, "\n")
		sb.WriteString(text)
		if !it.raw {
			sb.WriteByte(',')
		}
		prevComment = it.comment != ""
		if it.comment == "" {
			itemMaxWidth = -1
			continue
		}
		s := sb.String()
		lastLine := len(s) - strings.LastIndexByte(s, '\n') - 1
		overhead := lastLine + len(it.comment)
		if itemMaxWidth < 0 && !last && !multiline {
			itemMaxWidth = rustMaxWidthWithComment(items, texts, i, overhead)
		}
		align := max(itemMaxWidth-len(text), 0)
		if len(it.comment)+lastLine+align+1 > rustMaxWidth {
			itemMaxWidth = -1
			if !last && !multiline {
				itemMaxWidth = rustMaxWidthWithComment(items, texts, i, overhead)
			}
			align = max(itemMaxWidth-len(text), 0)
		}
		sb.WriteString(strings.Repeat(" ", align+1))
		sb.WriteString(it.comment)
	}
	return in + sb.String()
}

// rustMaxWidthWithComment returns the width of the widest item in the group of consecutive items
// with trailing comments that starts at items[i] (max_width_of_item_with_post_comment).
func rustMaxWidthWithComment(items []rustItem, texts []string, i, overhead int) int {
	maxWidth := 0
	for j := i; j < len(items); j++ {
		it := items[j]
		w := len(texts[j])
		if j > i && (strings.Contains(texts[j], "\n") || it.comment == "" || w+overhead > rustMaxWidth) {
			break
		}
		maxWidth = max(maxWidth, w)
	}
	return maxWidth
}

const rustFnCallWidth = 60 // fn_call_width

// rustCall lays out a call with simple arguments (see rustList.Call).
func rustCall(indent int, callee, suffix string, args ...string) string {
	line := strings.Join(args, ", ")
	if len(line) <= rustFnCallWidth && indent+len(callee)+len(line)+2+len(suffix) <= rustMaxWidth {
		return callee + "(" + line + ")" + suffix
	}
	in := strings.Repeat(" ", indent)
	var sb strings.Builder
	sb.WriteString(callee + "(\n")
	for _, arg := range args {
		sb.WriteString(in + "    " + arg + ",\n")
	}
	sb.WriteString(in + ")" + suffix)
	return sb.String()
}

// rustLet lays out "lhs = rhs;" (rhs is a simple expression) starting a line indented by indent
// spaces: rustfmt moves the right-hand side to the next line if the statement does not fit.
func rustLet(indent int, lhs, rhs string) string {
	in := strings.Repeat(" ", indent)
	if indent+len(lhs)+len(rhs)+4 <= rustMaxWidth {
		return in + lhs + " = " + rhs + ";"
	}
	return in + lhs + " =\n" + in + "    " + rhs + ";"
}

// rustIf lays out "if c1 && c2 ... {", which starts a line indented by indent spaces, the way
// rustfmt does: on one line if it fits, with the brace on the next line if only the condition
// fits, and with one operand per line otherwise.
func rustIf(indent int, conds ...string) string {
	in := strings.Repeat(" ", indent)
	line := "if " + strings.Join(conds, " && ")
	switch {
	case indent+len(line)+2 <= rustMaxWidth:
		return line + " {"
	case indent+len(line) <= rustMaxWidth:
		return line + "\n" + in + "{"
	}
	return "if " + strings.Join(conds, "\n"+in+"    && ") + "\n" + in + "{"
}

// rustOrPattern lays out a match arm pattern with alternatives that are paths (such as
// Token::EOI), which starts a line indented by indent spaces. rustfmt keeps the pattern on one
// line if it fits together with " => {", and puts each alternative on its own line otherwise.
func rustOrPattern(indent int, alts ...string) string {
	line := strings.Join(alts, " | ")
	if indent+len(line)+len(" => {") <= rustMaxWidth || len(alts) == 1 {
		return line
	}
	return strings.Join(alts, "\n"+strings.Repeat(" ", indent)+"| ")
}

// rustKeywordMatch returns the statements of the lexer that turn identifiers into keywords (as
// in class rules). They narrow down the candidates by the hash of the token text before
// comparing strings, and assign the result to rule (or to tok, if the lexer has no rule tokens).
func rustKeywordMatch(g *grammar.Grammar, custom map[string]int, ruleToken []int, indent int) string {
	sw := asByteStringSwitch(custom)
	in := strings.Repeat(" ", indent)
	variable := "tok"
	value := func(action int) string { return "Token::" + g.Syms[action].ID }
	if len(ruleToken) > 0 {
		variable = "rule"
		value = strconv.Itoa
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%vlet text = &self.source.as_bytes()[self.token_offset..self.offset];\n", in)
	fmt.Fprintf(&sb, "%vlet hash = tm_hash(text);\n", in)
	fmt.Fprintf(&sb, "%v%v = match hash & %v {\n", in, variable, sw.Mask())
	for _, c := range sw.Cases {
		for _, sc := range c.Subcases {
			fmt.Fprintf(&sb, "%v    %v if hash == %#x && text == %v => %v,\n", in, c.Value, sc.Hash, rustByteString(sc.Str), value(sc.Action))
		}
	}
	fmt.Fprintf(&sb, "%v    _ => %v,\n%v};\n", in, variable, in)
	return sb.String()
}

// rustBlock lays out the code of an action (a block in braces) as a block statement indented by
// indent spaces. Statements of single-line actions go on separate lines, and the lines of
// multiline actions get re-indented.
func rustBlock(code string, indent int) string {
	lines, ok := rustBlockLines(code, indent+4)
	if !ok {
		return strings.TrimSpace(code)
	}
	if len(lines) == 0 {
		return "{}"
	}
	return "{\n" + strings.Join(lines, "\n") + "\n" + strings.Repeat(" ", indent) + "}"
}

// rustStatements returns the statements of an action (a block in braces) without the braces, on
// separate lines indented by indent spaces. The result is empty for empty blocks.
func rustStatements(code string, indent int) string {
	lines, ok := rustBlockLines(code, indent)
	if !ok {
		return strings.Repeat(" ", indent) + strings.TrimSpace(code)
	}
	return strings.Join(lines, "\n")
}

// rustBlockLines returns the lines of the block in code indented by indent spaces, or false if
// code is not a block.
func rustBlockLines(code string, indent int) ([]string, bool) {
	code = strings.TrimSpace(code)
	if !strings.HasPrefix(code, "{") || !strings.HasSuffix(code, "}") || len(code) < 2 {
		return nil, false
	}
	in := strings.Repeat(" ", indent)
	inner := code[1 : len(code)-1]
	var ret []string
	if !strings.Contains(inner, "\n") {
		for _, stmt := range rustSplitStatements(inner) {
			ret = append(ret, in+stmt)
		}
		return ret, true
	}

	lines := strings.Split(inner, "\n")
	inStr := rustLinesInString(lines)
	common := -1
	for i, line := range lines {
		if inStr[i] {
			continue
		}
		line = expandTabs(line)
		lines[i] = line
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		n := len(line) - len(strings.TrimLeft(line, " "))
		if common < 0 || n < common {
			common = n
		}
	}
	for i, line := range lines {
		switch {
		case inStr[i]:
			ret = append(ret, line)
		case strings.TrimSpace(line) == "":
			if i > 0 && i < len(lines)-1 {
				ret = append(ret, "")
			}
		case i == 0:
			ret = append(ret, in+strings.TrimSpace(line))
		default:
			ret = append(ret, in+strings.TrimRight(line[common:], " "))
		}
	}
	// Drop leading and trailing blank lines.
	for len(ret) > 0 && ret[0] == "" {
		ret = ret[1:]
	}
	for len(ret) > 0 && ret[len(ret)-1] == "" {
		ret = ret[:len(ret)-1]
	}
	return ret, true
}

// expandTabs replaces tabs in the indentation of a line with four spaces.
func expandTabs(line string) string {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if !strings.Contains(line[:i], "\t") {
		return line
	}
	return strings.ReplaceAll(line[:i], "\t", "    ") + line[i:]
}

// rustSplitStatements splits the code of a single-line block into statements: after semicolons
// and after blocks that are followed by another statement.
func rustSplitStatements(code string) []string {
	var ret []string
	depth := 0
	start := 0
	add := func(end int) {
		if s := strings.TrimSpace(code[start:end]); s != "" {
			ret = append(ret, s)
		}
		start = end
	}
	for i := 0; i < len(code); i++ {
		switch c := code[i]; c {
		case '/':
			if i+1 < len(code) && code[i+1] == '/' {
				i = len(code)
			} else if i+1 < len(code) && code[i+1] == '*' {
				commentDepth := 1
				for i += 2; i < len(code) && commentDepth > 0; {
					switch {
					case code[i] == '/' && i+1 < len(code) && code[i+1] == '*':
						commentDepth++
						i += 2
					case code[i] == '*' && i+1 < len(code) && code[i+1] == '/':
						commentDepth--
						i += 2
					default:
						i++
					}
				}
				i--
			}
		case '"':
			for i++; i < len(code) && code[i] != '"'; i++ {
				if code[i] == '\\' {
					i++
				}
			}
		case '\'':
			if i+2 < len(code) && code[i+1] == '\\' {
				if k := strings.IndexByte(code[i+3:], '\''); k >= 0 {
					i += 3 + k
				}
			} else if i+1 < len(code) {
				_, w := utf8.DecodeRuneInString(code[i+1:])
				if i+1+w < len(code) && code[i+1+w] == '\'' {
					i += 1 + w
				}
			}
		case 'r', 'b', 'c':
			if i > 0 && isRustIdentChar(code[i-1]) {
				continue
			}
			k := i
			if c != 'r' && k+1 < len(code) && code[k+1] == 'r' {
				k++
			}
			if code[k] != 'r' {
				continue
			}
			hashes := 0
			for k+1+hashes < len(code) && code[k+1+hashes] == '#' {
				hashes++
			}
			if k+1+hashes < len(code) && code[k+1+hashes] == '"' {
				for i = k + 2 + hashes; i < len(code); i++ {
					if code[i] == '"' && i+hashes < len(code) && strings.Count(code[i+1:i+1+hashes], "#") == hashes {
						i += hashes
						break
					}
				}
			}
		case '(', '[', '{':
			depth++
		case ')', ']':
			depth--
		case '}':
			depth--
			if depth == 0 {
				// A block ends a statement if another statement follows.
				next := strings.TrimSpace(code[i+1:])
				word := next
				if j := strings.IndexFunc(next, func(r rune) bool { return !isRustIdentChar(byte(r)) || r >= utf8.RuneSelf }); j >= 0 {
					word = next[:j]
				}
				if word != "" && word != "else" && word != "as" {
					add(i + 1)
				}
			}
		case ';':
			if depth == 0 {
				add(i + 1)
			}
		}
	}
	add(len(code))
	return ret
}
