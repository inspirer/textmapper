package gen

import (
	"strconv"
	"strings"
	"testing"
)

// The expected outputs below are formatted by rustfmt (style edition 2024, default options).

func TestRustTables(t *testing.T) {
	ints := func(vals ...int) []rustItem {
		var ret []rustItem
		for _, v := range vals {
			ret = append(ret, rustItem{text: strconv.Itoa(v)})
		}
		return ret
	}
	seq := func(n, start, step int) []rustItem {
		var vals []int
		for i := 0; i < n; i++ {
			vals = append(vals, start+i*step%90)
		}
		return ints(vals...)
	}
	strs := func(vals ...string) []rustItem {
		var ret []rustItem
		for _, v := range vals {
			ret = append(ret, rustItem{text: strconv.Quote(v)})
		}
		return ret
	}

	tests := []struct {
		decl  string
		items []rustItem
		want  string
	}{
		{"static A: [u8; 3]", ints(1, 8, 15), `static A: [u8; 3] = [1, 8, 15];`},
		{"static A: [u8; 0]", nil, `static A: [u8; 0] = [];`},
		{"pub(crate) static TM_A_VERY_LONG_TABLE_NAME_FOR_TESTING: [i32; 12]", seq(12, 10, 7), `
pub(crate) static TM_A_VERY_LONG_TABLE_NAME_FOR_TESTING: [i32; 12] =
    [10, 17, 24, 31, 38, 45, 52, 59, 66, 73, 80, 87];`},
		{"static B: [i32; 40]", seq(40, 100, 7), `
static B: [i32; 40] = [
    100, 107, 114, 121, 128, 135, 142, 149, 156, 163, 170, 177, 184, 101, 108, 115, 122, 129, 136,
    143, 150, 157, 164, 171, 178, 185, 102, 109, 116, 123, 130, 137, 144, 151, 158, 165, 172, 179,
    186, 103,
];`},
		{"static C: [&str; 5]", strs("INVALID_TOKEN", "EOI", "WHITESPACE", "SINGLE_LINE_COMMENT", "IDENTIFIER"), `
static C: [&str; 5] = [
    "INVALID_TOKEN",
    "EOI",
    "WHITESPACE",
    "SINGLE_LINE_COMMENT",
    "IDENTIFIER",
];`},
		{"static D: [&str; 12]", strs("a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"),
			`static D: [&str; 12] = ["a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"];`},
		{"static D: [&str; 16]", strs("a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p"), `
static D: [&str; 16] = [
    "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p",
];`},
	}
	for _, tc := range tests {
		want := strings.TrimPrefix(tc.want, "\n")
		if got := rustAssignArray(tc.decl, tc.items, 0); got != want {
			t.Errorf("rustAssignArray(%v) =\n%v\nwant:\n%v", tc.decl, got, want)
		}
	}
}

func TestRustLists(t *testing.T) {
	comments := newRustList()
	comments.Add("0", "Declaration : Decl1")
	comments.Add("NodeType::Block as u32", "Declaration : '{' '}'")
	comments.Add("0")
	comments.Add("NodeType::TestIntClause as u32", "Declaration : 'test' IntegerConstant")

	enum := newRustList()
	enum.Add("#[default]\n    A = 0")
	enum.Add("BB = 1", "bb")
	enum.Add("C = 2", "c")
	enum.Add("D = 3")
	enum.Add("EEEE = 4", "e")

	// Long comments limit the alignment.
	fields := newRustList()
	fields.Add("pub(crate) queue: [Symbol; 2]", "the remaining parts of a split token, in reverse order")
	fields.Add("pub(crate) queued: usize")
	fields.Add("pub(crate) ahead: Symbol", "the token after `::`, read to recognize TURBOFISH")
	fields.Add("pub(crate) ahead_line: usize", "the line of ahead")
	fields.Add("pub(crate) last_line: usize", "the line of the last token handed out")

	// The only nested array overflows into the brackets of the outer one.
	nested := newRustList()
	row := newRustList()
	row.AddInts(make([]int, 40))
	nested.AddList(row)

	arms := newRustList()
	arms.AddRaw("3 => NodeType::Comment,", "COMMENT")
	arms.AddRaw("1 => NodeType::InvalidToken,", "INVALID_TOKEN")

	tests := []struct {
		got, want string
	}{
		{comments.Table("static D: [u32; 4]"), `
static D: [u32; 4] = [
    0,                      // Declaration : Decl1
    NodeType::Block as u32, // Declaration : '{' '}'
    0,
    NodeType::TestIntClause as u32, // Declaration : 'test' IntegerConstant
];`},
		{"pub enum E {\n" + enum.Vertical(4) + "}", `
pub enum E {
    #[default]
    A = 0,
    BB = 1, // bb
    C = 2,  // c
    D = 3,
    EEEE = 4, // e
}`},
		{"pub struct S {\n" + fields.Vertical(4) + "}", `
pub struct S {
    pub(crate) queue: [Symbol; 2], // the remaining parts of a split token, in reverse order
    pub(crate) queued: usize,
    pub(crate) ahead: Symbol, // the token after ` + "`::`" + `, read to recognize TURBOFISH
    pub(crate) ahead_line: usize, // the line of ahead
    pub(crate) last_line: usize, // the line of the last token handed out
}`},
		{nested.Table("static E: [[u8; 40]; 1]"), `
static E: [[u8; 40]; 1] = [[
    0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
    0, 0, 0, 0, 0, 0, 0, 0,
]];`},
		{"match x {\n" + arms.Vertical(4) + "}", `
match x {
    3 => NodeType::Comment,      // COMMENT
    1 => NodeType::InvalidToken, // INVALID_TOKEN
}`},
	}
	for _, tc := range tests {
		if want := strings.TrimPrefix(tc.want, "\n"); tc.got != want {
			t.Errorf("got:\n%v\nwant:\n%v", tc.got, want)
		}
	}
}

func TestRustLines(t *testing.T) {
	tests := []struct {
		got, want string
	}{
		{rustIf(4, "a < b", "c"), `if a < b && c {`},
		{rustIf(16, "(0..TM_TABLE_LEN).contains(&pos)", "TM_CHECK[pos as usize] as i32 == next.symbol"), `
if (0..TM_TABLE_LEN).contains(&pos) && TM_CHECK[pos as usize] as i32 == next.symbol
                {`},
		{rustIf(16, "(0..TM_TABLE_LEN).contains(&pos)", "TM_CHECK[pos as usize] as i32 == self.next.symbol"), `
if (0..TM_TABLE_LEN).contains(&pos)
                    && TM_CHECK[pos as usize] as i32 == self.next.symbol
                {`},
		{rustCall(8, "listener.node", ";", "t", "loc"), `listener.node(t, loc);`},
		{rustCall(8, "listener.node", ";", "NodeType::TestIntClause", "NodeFlags(NodeFlags::InTest.0)", "lhs.sym.location"), `
listener.node(
            NodeType::TestIntClause,
            NodeFlags(NodeFlags::InTest.0),
            lhs.sym.location,
        );`},
		{rustOrPattern(8, "Token::A", "Token::B"), `Token::A | Token::B`},
		{rustOrPattern(8, "Token::WHITESPACE", "Token::COMMENT", "Token::MULTILINECOMMENT", "Token::OUTER_DOC_COMMENT", "Token::INNER_DOC_COMMENT"), `
Token::WHITESPACE
        | Token::COMMENT
        | Token::MULTILINECOMMENT
        | Token::OUTER_DOC_COMMENT
        | Token::INNER_DOC_COMMENT`},
		{rustLet(8, "let mut _1: Value<'a>", "stack[n - 1].value.take_v0()"), `        let mut _1: Value<'a> = stack[n - 1].value.take_v0();`},
		{rustLet(8, "let mut _3: Option<Vec<(Expression<'a>, Location, Vec<Attribute<'a>>)>>", "Some(stack[n - 2].value.take_v12())"), `
        let mut _3: Option<Vec<(Expression<'a>, Location, Vec<Attribute<'a>>)>> =
            Some(stack[n - 2].value.take_v12());`},
	}
	for _, tc := range tests {
		if want := strings.TrimPrefix(tc.want, "\n"); tc.got != want {
			t.Errorf("got:\n%v\nwant:\n%v", tc.got, want)
		}
	}
}

func TestRustBlock(t *testing.T) {
	tests := []struct {
		code, want string
	}{
		{"{ _lhs = _1; }", "{\n            _lhs = _1;\n        }"},
		{`{ a = 1; b("x; y}"); }`, "{\n            a = 1;\n            b(\"x; y}\");\n        }"},
		{"{ if x { a(); } b(); }", "{\n            if x { a(); }\n            b();\n        }"},
		{"{ let c = ';'; f(c); }", "{\n            let c = ';';\n            f(c);\n        }"},
		{"{ let a = ['\\'', '\"']; let b = \"x; y\"; }", "{\n            let a = ['\\'', '\"'];\n            let b = \"x; y\";\n        }"},
		{`{ let s = r#"a; b}"#; let t = br"c; d}"; let u = cr##"e; "f"}"##; }`, "{\n            let s = r#\"a; b}\"#;\n            let t = br\"c; d}\";\n            let u = cr##\"e; \"f\"}\"##;\n        }"},
		{"{ /* a; /* b; } */ c; */ f(); }", "{\n            /* a; /* b; } */ c; */ f();\n        }"},
		{"{\n      let x = 1;\n      if x > 0 {\n          f(x);\n      }\n    }",
			"{\n            let x = 1;\n            if x > 0 {\n                f(x);\n            }\n        }"},
		{"{\n\tf(\"a\n  b\");\n}", "{\n            f(\"a\n  b\");\n        }"},
		{"{\n\tf(\"a\n\tb\");\n}", "{\n            f(\"a\n\tb\");\n        }"},
		{"{}", "{}"},
		{"{ }", "{}"},
	}
	for _, tc := range tests {
		if got := rustBlock(tc.code, 8); got != tc.want {
			t.Errorf("rustBlock(%q) =\n%v\nwant:\n%v", tc.code, got, tc.want)
		}
	}
	if got, want := rustStatements("{ tok = self.shebang(); }", 24), "                        tok = self.shebang();"; got != want {
		t.Errorf("rustStatements() = %q, want %q", got, want)
	}
}
