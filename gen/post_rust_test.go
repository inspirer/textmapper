package gen

import (
	"strings"
	"testing"
)

func TestFormatRust(t *testing.T) {
	input := strings.ReplaceAll(`// header


use std::fmt;
pub struct S {

    a: u32,

}

impl S {

    pub(crate) fn recover_from_error<L: Listener>(&mut self, lexer: &mut Lexer<'a>, listener: &mut L) -> bool {

        let s = r#"a

b"#;
        let t = "x
  y";
        s.len() > t.len()

    }
}


`, "\t", "    ")
	want := `// header

use std::fmt;
pub struct S {
    a: u32,
}

impl S {
    pub(crate) fn recover_from_error<L: Listener>(
        &mut self,
        lexer: &mut Lexer<'a>,
        listener: &mut L,
    ) -> bool {
        let s = r#"a

b"#;
        let t = "x
  y";
        s.len() > t.len()
    }
}
`
	if got := FormatRust(input); got != want {
		t.Errorf("FormatRust() =\n%v\nwant:\n%v", got, want)
	}
}

func TestRustSplitSignature(t *testing.T) {
	tests := []struct {
		line string
		want []string
	}{
		{"    fn f(&mut self) -> bool {", []string{"    fn f(&mut self) -> bool {"}},
		{"    fn action12_json_member_list_line106(&mut self, lhs: &mut StackEntry<'a>, stack: &mut [StackEntry<'a>]) -> Result<(), Error> {",
			[]string{
				"    fn action12_json_member_list_line106(",
				"        &mut self,",
				"        lhs: &mut StackEntry<'a>,",
				"        stack: &mut [StackEntry<'a>],",
				"    ) -> Result<(), Error> {",
			}},
		{"pub(crate) fn reduce_all(stack: &[StackEntry<'_>], mut state: i16, symbol: i32, end_state: i16, f: impl Fn(u32) -> bool) -> (i16, bool) {",
			[]string{
				"pub(crate) fn reduce_all(",
				"    stack: &[StackEntry<'_>],",
				"    mut state: i16,",
				"    symbol: i32,",
				"    end_state: i16,",
				"    f: impl Fn(u32) -> bool,",
				") -> (i16, bool) {",
			}},
	}
	for _, tc := range tests {
		if got := rustSplitSignature(tc.line); strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
			t.Errorf("rustSplitSignature(%q) =\n%v\nwant:\n%v", tc.line, strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
		}
	}
}
