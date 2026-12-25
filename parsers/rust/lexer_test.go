package rust_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/parsers/parsertest"
	"github.com/inspirer/textmapper/parsers/rust"
	"github.com/inspirer/textmapper/parsers/rust/token"
)

// Inputs are lexed with the 2024 edition unless they start with "//@ edition:YYYY" (possibly
// after "/*no expectations*/").
var lexerTests = []struct {
	tok    token.Type
	inputs []string
}{
	{token.INVALID_TOKEN, []string{
		// Characters that cannot start a token: a euro sign, a no-break space, a byte order
		// mark that does not start the file, and an emoji.
		"«€» «\xc2\xa0» «\xef\xbb\xbf» a«🦀»",

		// Unterminated literals and comments run to the end of input.
		`a «/* /* */»`,
		`«"abc»`,
		`«"abc\»`,
		`«b"abc»`,
		`«r#"abc"»`,
		`«r##"abc"#»`,
		`«'\»`,
		`«b'»`,
		// Unterminated character literals stop at a slash or at the end of a line.
		"«'+»\nb",
		"«'»//c",
		"«' »//c",

		// Malformed raw string openings consume one more character.
		`«r#1»23`,
		`«br##x»yz`,
		`«r#»`,
		"//@ edition:2021\n«cr#x» «cr##y»",

		// Raw identifiers and lifetimes that cannot be raw.
		`«r#_» «r#crate» «r#self» «r#super» «r#Self» r#fn`,
		`«'r#_» «'r#self» 'r#fn`,

		// Lifetimes cannot start with a digit.
		`«'1» «'1a» '1'`,

		// Escapes and malformed character literals.
		`«'\q'» «"\q"» «b"\u{41}"» «'\x80'» «"\x80"» «'\u{110000}'» «'\u{d800}'»`,
		`«'\u{}'» «'\u{_1}'» «'\u{1234567}'» «'\u{12»`,
		"«''» «'ab'» «'\\n\\n'» «'\t'» «'''» «'ab'»cd",
		`«b'é'» «b"é"» «br"é"» «b'\u{41}'»`,
		`«c"\0"» «c"\x00"» «c"\u{0}"» «c"a\u{0_0}"»`,

		// Bare carriage returns (CR LF is a line break and is fine).
		"«\"a\rb\"» «r\"a\rb\"» «/// a\rb»\n«/** a\rb */» \"a\r\nb\"",

		// An underscore cannot be a literal suffix.
		`«"a"_» «'a'_» «r"a"_» 1_ "a"__`,

		// Numbers.
		`«0b» «0o» «0x» «0b_» «0x_» «0bad» «0xg» «0x_g»`,
		`«0b2» «0b12» «0o8» «0o78» «0b_2»`,
		`«0b1.0» «0b1e3» «0o7.» «0x1.0» «0x1.» «0x1.0e5f» «0b1E»`,
		`«1e» «1E+» «1e_» «1ex» «2em» «1.0e» «1.0e+» «1.0e_f32»`,

		// Raw strings delimited by more than 255 hashes.
		`«r` + strings.Repeat("#", 256) + `""` + strings.Repeat("#", 256) + `»`,

		// Reserved prefixes (2021 edition onwards).
		`«foo»"bar" «b»#x «rb»"x" «if»'a «_»"x" «'a»#x 'r#a#x r#foo"x" k#fn"x"`,
		`«builtin»#offset_of`,
		"//@ edition:2018\n«'1» foo\"bar\" foo'a foo#x 'a#x",

		// Reserved guarded strings (2024 edition onwards).
		`«#"»abc`,
		`«##»`,
		`r#"x"#«##»`,

		// Unknown forced keywords.
		`«k#foo» «k#asm»`,
	}},

	{token.SHEBANG, []string{
		"«#!/usr/bin/env rustx\n»fn main() {}",
		"«#!/usr/bin/env rustx\r\n»fn main() {}",
		"«#!»",
		"«#!/bin/sh\n»#![allow(x)]",
		"\xef\xbb\xbf«#!/bin/sh\n»fn f() {}",
		"«#! /// doc\n»[x]",
		"«#!a\n»#!b",
	}},
	{token.FRONTMATTER, []string{
		"«---\n[dependencies]\n---\n»fn main() {}",
		"«---cargo\n[dependencies]\n---\n»fn main() {}",
		"«\n\n---\nx\n---\n»fn main() {}",
		"#!/usr/bin/env cargo\n«\n---\nx\n---\n»\nfn main() {}",
		"«-----\nx\n---\n-----\n»",
		"«---\n---  \n»",
		"«--- Cargo.toml\r\n[package]\r\n---\r\n»fn main() {}",
		"«---\n---»",
	}},
	{token.COMMENT, []string{
		"«// abc»\n«//»\n«////»\n«//// abc»",
		"«// abc\r»\nx",
		"«/* abc */» «/**/» «/***/» «/*** abc */» «/* /* nested */ */» «/* ** */»",
		"«/*/*/ */*/»",
	}},
	{token.OUTER_DOC_COMMENT, []string{
		"«/// abc»\n«///»\n«///abc»",
		"«/// abc\r»\nx",
		"«/** abc */» «/**x*/» «/** /* nested */ */»",
	}},
	{token.INNER_DOC_COMMENT, []string{
		"«//! abc»\n«//!»\n«//!!»\n«//!/»",
		"«/*! abc */» «/*!*/» «/*!**/»",
	}},
	{token.IDENT, []string{
		`«abc» «a1» «_a» «__» «Abc» «x_»`,
		`«r#abc» «r#fn» «r#async» «r#union» «r#a»`,
		// Unicode identifiers, including a zero-width joiner and a middle dot.
		"«école» «ŝ» «Ελληνικά» «变量» «a\xe2\x80\x8db» «x·y»",
		`«selfish» «asx» «dynamic» «_0»`,
		// Keywords of later editions are identifiers in earlier ones.
		"//@ edition:2015\n«async» «await» «try» «gen» «dyn»",
		// In 2015, `dyn` is a keyword only when it starts a trait object.
		"//@ edition:2015\n«dyn»::«x» «dyn»<«T»> «dyn»;",
		"//@ edition:2021\nasync await dyn try «gen»",
		// Before 2021, unknown prefixes are identifiers followed by a literal or a `#`.
		"//@ edition:2018\n«foo»\"bar\" «c»\"x\" «cr»#\"x\"# «k»#fn «b»#«x»",
		// C strings do not exist before 2021, so `cr#` is never the start of a raw string there.
		"//@ edition:2015\n«cr»#«x» «cr»##«y» «cr»#1 «cr»#",
		"//@ edition:2018\n«k»#«gen»",
	}},
	{token.UNDERSCORE, []string{"«_» _a a_ «k#_»"}},

	// Strict keywords.
	{token.SELF_TYPE_KW, []string{"«Self» Selfie «k#Self»"}},
	{token.ABSTRACT_KW, []string{"«abstract»"}},
	{token.AS_KW, []string{"«as» ask r#as"}},
	{token.BECOME_KW, []string{"«become»"}},
	{token.BOX_KW, []string{"«box» boxed"}},
	{token.BREAK_KW, []string{"«break»"}},
	{token.CONST_KW, []string{"«const»"}},
	{token.CONTINUE_KW, []string{"«continue»"}},
	{token.CRATE_KW, []string{"«crate» $«crate»"}},
	{token.DO_KW, []string{"«do» done"}},
	{token.ELSE_KW, []string{"«else»"}},
	{token.ENUM_KW, []string{"«enum»"}},
	{token.EXTERN_KW, []string{"«extern»"}},
	{token.FALSE_KW, []string{"«false»"}},
	{token.FINAL_KW, []string{"«final»"}},
	{token.FN_KW, []string{"«fn» fnord «k#fn»"}},
	{token.FOR_KW, []string{"«for»"}},
	{token.IF_KW, []string{"«if» iff"}},
	{token.IMPL_KW, []string{"«impl»"}},
	{token.IN_KW, []string{"«in» int"}},
	{token.LET_KW, []string{"«let»"}},
	{token.LOOP_KW, []string{"«loop»"}},
	{token.MACRO_KW, []string{"«macro» macro_rules"}},
	{token.MATCH_KW, []string{"«match»"}},
	{token.MOD_KW, []string{"«mod»"}},
	{token.MOVE_KW, []string{"«move»"}},
	{token.MUT_KW, []string{"«mut»"}},
	{token.OVERRIDE_KW, []string{"«override»"}},
	{token.PRIV_KW, []string{"«priv»"}},
	{token.PUB_KW, []string{"«pub»"}},
	{token.REF_KW, []string{"«ref»"}},
	{token.RETURN_KW, []string{"«return»"}},
	{token.SELF_KW, []string{"«self» selfish"}},
	{token.STATIC_KW, []string{"«static» 'static"}},
	{token.STRUCT_KW, []string{"«struct»"}},
	{token.SUPER_KW, []string{"«super»"}},
	{token.TRAIT_KW, []string{"«trait»"}},
	{token.TRUE_KW, []string{"«true»"}},
	{token.TYPE_KW, []string{"«type»"}},
	{token.TYPEOF_KW, []string{"«typeof»"}},
	{token.UNSAFE_KW, []string{"«unsafe»"}},
	{token.UNSIZED_KW, []string{"«unsized»"}},
	{token.USE_KW, []string{"«use»"}},
	{token.VIRTUAL_KW, []string{"«virtual»"}},
	{token.WHERE_KW, []string{"«where»"}},
	{token.WHILE_KW, []string{"«while»"}},
	{token.YIELD_KW, []string{"«yield»"}},

	// Edition keywords.
	{token.ASYNC_KW, []string{"«async»", "//@ edition:2018\n«async»", "/*no expectations*/ //@ edition:2015\nasync"}},
	{token.AWAIT_KW, []string{"x.«await»", "/*no expectations*/ //@ edition:2015\nx.await"}},
	{token.DYN_KW, []string{"«dyn»", "/*no expectations*/ //@ edition:2015\ndyn",
		"//@ edition:2015\n&«dyn» Trait + Send, Box<«dyn» ?Sized>, «dyn» for<'a> Fn(&'a u8), «dyn» 'a, «dyn» (Tr), «dyn» async, «dyn» dyn"}},
	{token.TRY_KW, []string{"«try»", "/*no expectations*/ //@ edition:2015\ntry"}},
	{token.GEN_KW, []string{"«gen»", "//@ edition:2021\ngen «k#gen»"}},

	// Weak keywords.
	{token.AUTO_KW, []string{"«auto» trait"}},
	{token.BIKESHED_KW, []string{"try «bikeshed» T {}"}},
	{token.DEFAULT_KW, []string{"«default» fn"}},
	{token.MACRO_RULES_KW, []string{"«macro_rules»!"}},
	{token.PIN_KW, []string{"&«pin» mut"}},
	{token.RAW_KW, []string{"&«raw» const"}},
	{token.REUSE_KW, []string{"«reuse» a::b;"}},
	{token.SAFE_KW, []string{"«safe» fn"}},
	{token.UNION_KW, []string{"«union» U {} «k#union»"}},
	{token.YEET_KW, []string{"do «yeet»"}},

	// Forced-only keywords.
	{token.CATCH_KW, []string{"«k#catch» catch"}},
	{token.CONTRACT_ENSURES_KW, []string{"«k#contract_ensures» contract_ensures"}},
	{token.CONTRACT_REQUIRES_KW, []string{"«k#contract_requires» contract_requires"}},
	{token.DEREF_KW, []string{"«k#deref»(x) deref", "/*no expectations*/ //@ edition:2018\nk#deref"}},
	{token.FIELD_OF_KW, []string{"«k#field_of»(S, f)"}},
	{token.OFFSET_OF_KW, []string{"«k#offset_of»(S, f)"}},
	{token.PATTERN_TYPE_KW, []string{"«k#pattern_type»(u8 is 1..)"}},
	{token.TYPE_ASCRIBE_KW, []string{"«k#type_ascribe»(x, T)"}},
	{token.UNWRAP_BINDER_KW, []string{"«k#unwrap_binder»(x)"}},
	{token.VIEW_TYPE_KW, []string{"«k#view_type»(T)"}},
	{token.WRAP_BINDER_KW, []string{"«k#wrap_binder»(x)"}},

	{token.LIFETIME_IDENT, []string{
		`«'a» «'static» «'_» «'abc» «'école»`,
		`&«'a» mut T, «'a»: loop {}`,
		`«'r#fn» «'r#a»`,
		// A lifetime followed by something other than a closing quote.
		`«'ab»+'`,
		// Before 2021, `'r#a` is `'r` followed by `#a`.
		"//@ edition:2018\n«'r»#a «'a»#x",
	}},
	{token.CHAR, []string{
		`«'a'» «'1'» «' '» «'/'» «'\''» «'\\'» «'"'»`,
		`«'\n'» «'\r'» «'\t'» «'\0'» «'\x7f'» «'\u{1F980}'» «'\u{1_F_9_8_0}'» «'\u{000041}'»`,
		`«'é'» «'变'» «'🦀'»`,
		// Suffixes.
		`«'a'b» «'a'suffix» «'\n'x» «'a'b»'`,
	}},
	{token.BYTE, []string{
		`«b'a'» «b' '» «b'\''» «b'\\'» «b'\x00'» «b'\xff'» «b'\n'»`,
		`«b'a'suffix»`,
	}},
	{token.STRING, []string{
		`«"abc"» «""» «"\""» «"\\"» «"\n\r\t\0"» «"\x7f"» «"\u{10FFFF}"» «"'"»`,
		"«\"multi\nline\"» «\"a\\\n   b\"» «\"a\\\r\n  b\"» «\"crlf\r\n\"»",
		// A line continuation skips all whitespace that follows it, even a lone carriage return.
		"«\"a\\\n\rb\"» «\"a\\\n  \r  b\"»",
		`«"abc"suffix» «"🦀"»`,
		`«r"abc"» «r"\n"» «r#"a"b"#» «r##"a"#b"##» «r#"x"#suffix» «r"x"r»«"y"»`,
		"«r\"multi\nline\"» «r##\"\"##» «r#\"\"#»#",
	}},
	{token.BYTE_STRING, []string{
		`«b"abc"» «b""» «b"\xff\0"» «b"\""»`,
		`«br"abc"» «br#"a"b"#» «b"x"suffix»`,
	}},
	{token.C_STRING, []string{
		`«c"abc"» «c""» «c"\xff"» «c"\u{1F980}"» «c"é"»`,
		`«cr"abc"» «cr#"a"b"#» «c"x"suffix»`,
		"/*no expectations*/ //@ edition:2018\nc\"abc\"",
	}},
	{token.INT_NUMBER, []string{
		`«0» «00» «1» «123» «1_000» «1_» «0_1» «007»`,
		`«0b1010» «0b_1» «0o777» «0o_7» «0xff» «0xABCdef» «0x_1» «0x_07_06»`,
		`«1u8» «1i128» «0xffu8» «1_u32» «0b1_u8» «1f32» «0x1f32» «0XFF» «0B1»`,
		`«1»..«2» «1»..=«2» «1»...«2»`,
		`«1».foo() «1».e5 «1»._5 «0x1».foo «0b1»..«0b11»`,
		`x.«0» x.«1».foo x.0.1`,
	}},
	{token.FLOAT_NUMBER, []string{
		`«1.» «1.0» «1.5e10» «1e10» «1E+3» «1e-3» «1e_3» «1e+_3» «1e3_»`,
		`«1.0f32» «1.0_f64» «1e3f32» «2.5E-3_f64» «12_345.6_7e-1_0»`,
		`«1.»; «1.» «1.0».0 x.«0.1»`,
		`«1.»🦀`,
	}},

	// Punctuation.
	{token.SEMICOLON, []string{"«;»"}},
	{token.COMMA, []string{"«,»"}},
	{token.L_PAREN, []string{"«(»"}},
	{token.R_PAREN, []string{"«)»"}},
	{token.L_CURLY, []string{"«{»"}},
	{token.R_CURLY, []string{"«}»"}},
	{token.L_BRACK, []string{"«[»"}},
	{token.R_BRACK, []string{"«]»"}},
	{token.L_ANGLE, []string{"«<» «<»-"}},
	{token.R_ANGLE, []string{"«>» -> >= >> «>» «>»"}},
	{token.AT, []string{"«@»"}},
	{token.POUND, []string{"«#»[x] «#»!", "//@ edition:2021\n«#»\"x\"«#» «#»«#»"}},
	{token.TILDE, []string{"«~»"}},
	{token.QUESTION, []string{"«?»"}},
	{token.DOLLAR, []string{"«$»x"}},
	{token.AMP, []string{"«&» &&«&»"}},
	{token.PIPE, []string{"«|» ||«|»"}},
	{token.PLUS, []string{"«+» +="}},
	{token.STAR, []string{"«*» *="}},
	{token.SLASH, []string{"«/» /="}},
	{token.CARET, []string{"«^» ^="}},
	{token.PERCENT, []string{"«%» %="}},
	{token.DOT, []string{"«.» x«.»y .. ... ..= ...«.»"}},
	{token.DOT2, []string{"«..» ... ..= «..» «..»"}},
	{token.DOT3, []string{"«...» «...»= «...».."}},
	{token.DOT2EQ, []string{"«..=» «..=»="}},
	{token.COLON, []string{"«:» :: ::«:»"}},
	{token.COLON2, []string{"«::» «::»:"}},
	{token.EQ, []string{"«=» == => ==«=»"}},
	{token.EQ2, []string{"«==» «==»="}},
	{token.FAT_ARROW, []string{"«=>» «=>»="}},
	{token.BANG, []string{"«!» != «!»«!»"}},
	{token.NEQ, []string{"«!=» «!=»="}},
	{token.MINUS, []string{"«-» -= -> «-»«-»"}},
	{token.THIN_ARROW, []string{"«->» -«->»"}},
	{token.LTEQ, []string{"«<=» «<=»>"}},
	{token.GTEQ, []string{"«>=» >>«>=»"}},
	{token.PLUSEQ, []string{"«+=»"}},
	{token.MINUSEQ, []string{"«-=»"}},
	{token.PIPEEQ, []string{"«|=» ||="}},
	{token.AMPEQ, []string{"«&=» &&="}},
	{token.CARETEQ, []string{"«^=»"}},
	{token.SLASHEQ, []string{"«/=»"}},
	{token.STAREQ, []string{"«*=»"}},
	{token.PERCENTEQ, []string{"«%=»"}},
	{token.AMP2, []string{"«&&» «&&»& «&&»="}},
	{token.PIPE2, []string{"«||» «||»| «||»="}},
	{token.SHL, []string{"«<<» «<<»<"}},
	{token.SHR, []string{"«>>» «>>»> «>>»>="}},
	{token.SHLEQ, []string{"«<<=»"}},
	{token.SHREQ, []string{"«>>=» «>>=»>"}},
}

// lexerEdition returns the edition requested by the test input.
func lexerEdition(input string) (rust.Edition, error) {
	input = strings.TrimPrefix(input, "/*no expectations*/ ")
	if !strings.HasPrefix(input, "//@ edition:") {
		return rust.Edition2024, nil
	}
	switch input[len("//@ edition:"):][:4] {
	case "2015":
		return rust.Edition2015, nil
	case "2018":
		return rust.Edition2018, nil
	case "2021":
		return rust.Edition2021, nil
	case "2024":
		return rust.Edition2024, nil
	}
	return 0, fmt.Errorf("bad edition in %q", input)
}

func TestLexer(t *testing.T) {
	var l rust.Lexer
	seen := map[token.Type]bool{
		token.WHITESPACE: true,
		// Produced by the parser and the token stream, not by the lexer.
		token.ERROR:                 true,
		token.TURBOFISH:             true,
		token.FORCED_AUTO_KW:        true,
		token.FORCED_BIKESHED_KW:    true,
		token.FORCED_DEFAULT_KW:     true,
		token.FORCED_MACRO_RULES_KW: true,
		token.FORCED_RAW_KW:         true,
		token.FORCED_SAFE_KW:        true,
		token.FORCED_UNION_KW:       true,
		token.FORCED_YEET_KW:        true,
		token.LIFETIME_KW:           true,
		token.SUFFIXED_INT:          true,
		token.SUFFIXED_STRING:       true,
		token.RESOLVESHIFT:          true,
	}
	for _, tc := range lexerTests {
		seen[tc.tok] = true
		for _, input := range tc.inputs {
			edition, err := lexerEdition(input)
			if err != nil {
				t.Fatal(err)
			}
			test := parsertest.New(t, tc.tok.String(), input)
			l.Init(test.Source())
			l.Edition = edition
			for tok := l.Next(); tok != token.EOI; tok = l.Next() {
				if tok == tc.tok {
					s, e := l.Pos()
					test.Consume(t, s, e)
				}
			}
			test.Done(t, nil)
		}
	}
	for tok := token.EOI + 1; tok < token.NumTokens; tok++ {
		if !seen[tok] {
			t.Errorf("%v is not tested", tok)
		}
	}
}

// Token boundaries in places where a single character changes the outcome.
var sequenceTests = []struct {
	input string
	want  string
}{
	// Numbers next to dots.
	{`1..2`, `INT_NUMBER DOT2 INT_NUMBER`},
	{`1...2`, `INT_NUMBER DOT3 INT_NUMBER`},
	{`1..=2`, `INT_NUMBER DOT2EQ INT_NUMBER`},
	{`1.0..2.0`, `FLOAT_NUMBER DOT2 FLOAT_NUMBER`},
	{`1.e5`, `INT_NUMBER DOT IDENT`},
	{`1.0e5`, `FLOAT_NUMBER`},
	{`1.0.0`, `FLOAT_NUMBER DOT INT_NUMBER`},
	{`x.0.1`, `IDENT DOT FLOAT_NUMBER`},
	{`x.0 .1`, `IDENT DOT INT_NUMBER DOT INT_NUMBER`},
	{`0xABC.Df`, `INT_NUMBER DOT IDENT`},
	{`0b1.foo`, `INT_NUMBER DOT IDENT`},
	{`1.é`, `INT_NUMBER DOT IDENT`},
	{`1u8.0`, `INT_NUMBER DOT INT_NUMBER`},
	{`0x1e5`, `INT_NUMBER`},
	{`0x1e+5`, `INT_NUMBER PLUS INT_NUMBER`},
	{`1e3f32`, `FLOAT_NUMBER`},
	{`1_e3`, `FLOAT_NUMBER`},

	// Quotes.
	{`'a'b'c'`, `CHAR CHAR`},
	{`'a'b 'c`, `CHAR LIFETIME_IDENT`},
	{`'ab'cd`, `INVALID_TOKEN IDENT`},
	{`'ab+'`, `LIFETIME_IDENT PLUS INVALID_TOKEN`},
	{`'r#a'`, `INVALID_TOKEN INVALID_TOKEN`},
	{`'r#a'b'`, `INVALID_TOKEN CHAR`},
	{`'\x41''\u{41}'`, `CHAR CHAR`},
	{`"a""b"`, `STRING STRING`},
	{`r#"a"#"b"`, `STRING STRING`},
	{`r"a"r"b"`, `STRING STRING`},
	{`br"a"b'c'`, `BYTE_STRING CHAR`},
	{`b"a"b"b"`, `BYTE_STRING STRING`},

	// Punctuation is formed greedily.
	{`a::<b>()`, `IDENT COLON2 L_ANGLE IDENT R_ANGLE L_PAREN R_PAREN`},
	{`Vec<Vec<u8>>=v`, `IDENT L_ANGLE IDENT L_ANGLE IDENT SHREQ IDENT`},
	{`a<-b`, `IDENT L_ANGLE MINUS IDENT`},
	{`a-->b`, `IDENT MINUS THIN_ARROW IDENT`},
	{`a&&=b`, `IDENT AMP2 EQ IDENT`},
	{`a!==b`, `IDENT NEQ EQ IDENT`},
	{`a<=>b`, `IDENT LTEQ R_ANGLE IDENT`},
	{`a>>>=b`, `IDENT SHR GTEQ IDENT`},
	{`a....b`, `IDENT DOT3 DOT IDENT`},
	{`a...=b`, `IDENT DOT3 EQ IDENT`},
	{`x:::y`, `IDENT COLON2 COLON IDENT`},

	// Identifiers with a `#`.
	{`r#a#b`, `IDENT POUND IDENT`},
	{`k#fn k#union k#_ k#Self`, `FN_KW UNION_KW UNDERSCORE SELF_TYPE_KW`},

	// Comments.
	{`/*/*/ */*/`, `COMMENT`},
	{`/**/x/***/`, `COMMENT IDENT COMMENT`},
	{`//!x/*`, `INNER_DOC_COMMENT`},

	// Shebang lines.
	{`#![a]`, `POUND BANG L_BRACK IDENT R_BRACK`},
	{"#!a\n#![b]", `SHEBANG POUND BANG L_BRACK IDENT R_BRACK`},
	{"/* a */ #!b", `COMMENT POUND BANG IDENT`},
	{"#! [allow(x)]", `POUND BANG L_BRACK IDENT L_PAREN IDENT R_PAREN R_BRACK`},
	{"#! /* c */ [allow(x)]", `POUND BANG COMMENT L_BRACK IDENT L_PAREN IDENT R_PAREN R_BRACK`},
	{"#! // c\n[allow(x)]", `POUND BANG COMMENT L_BRACK IDENT L_PAREN IDENT R_PAREN R_BRACK`},
	{" #!/bin/sh", `POUND BANG SLASH IDENT SLASH IDENT`},
	{"\xef\xbb\xbffn", `FN_KW`},

	// Frontmatter blocks.
	{"---\n---\nx", `FRONTMATTER IDENT`},
	{"\n  ---\n", `MINUS MINUS MINUS`},
	{"x\n---\nx\n---\n", `IDENT MINUS MINUS MINUS IDENT MINUS MINUS MINUS`},
	{"// c\n---\n---\n", `COMMENT MINUS MINUS MINUS MINUS MINUS MINUS`},
	{"---\nx\n", `MINUS MINUS MINUS IDENT`},
	{"---\nx\n----\n", `MINUS MINUS MINUS IDENT MINUS MINUS MINUS MINUS`},
	{"---\nx\n--- x\n", `MINUS MINUS MINUS IDENT MINUS MINUS MINUS IDENT`},
	{"---\n---\n---\n---", `FRONTMATTER MINUS MINUS MINUS MINUS MINUS MINUS`},
	{"---\n---\n-", `FRONTMATTER MINUS`},

	// The info string is an identifier, which can contain `-` and `.`, between spaces and tabs.
	{"--- cargo-x.toml\t\n---\n", `FRONTMATTER`},
	{"---_\n---\n", `FRONTMATTER`},
	{"---1x\n---\n", `MINUS MINUS MINUS INT_NUMBER MINUS MINUS MINUS`},
	{"--- a b\n---\n", `MINUS MINUS MINUS IDENT IDENT MINUS MINUS MINUS`},

	// A frontmatter block is fenced by at most 255 dashes.
	{strings.Repeat("-", 255) + "\n" + strings.Repeat("-", 255), `FRONTMATTER`},
	{strings.Repeat("-", 256) + "\n" + strings.Repeat("-", 256), strings.TrimSpace(strings.Repeat("MINUS ", 512))},

	// A carriage return in the block must be followed by a line feed.
	{"---\r\na\r\n---\r\n", `FRONTMATTER`},
	{"---\na\rb\n---\n", `MINUS MINUS MINUS IDENT IDENT MINUS MINUS MINUS`},
	{"---\na\n---\r", `MINUS MINUS MINUS IDENT MINUS MINUS MINUS`},
}

func TestTokenSequences(t *testing.T) {
	var l rust.Lexer
	for _, tc := range sequenceTests {
		l.Init(tc.input)
		var got []string
		for tok := l.Next(); tok != token.EOI; tok = l.Next() {
			got = append(got, tokenName(tok))
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("Lex(%q) = %v, want %v", tc.input, strings.Join(got, " "), tc.want)
		}
	}
}

// tokenName returns the name of a token constant (String() returns the token text when the
// token has one).
func tokenName(tok token.Type) string {
	if name, ok := tokenNames[tok]; ok {
		return name
	}
	return tok.String()
}

var tokenNames = map[token.Type]string{
	token.IDENT: "IDENT", token.UNDERSCORE: "UNDERSCORE", token.SELF_TYPE_KW: "SELF_TYPE_KW",
	token.FN_KW: "FN_KW", token.UNION_KW: "UNION_KW", token.SHEBANG: "SHEBANG",
	token.CHAR: "CHAR", token.STRING: "STRING",
	token.SEMICOLON: "SEMICOLON", token.COMMA: "COMMA", token.L_PAREN: "L_PAREN",
	token.R_PAREN: "R_PAREN", token.L_CURLY: "L_CURLY", token.R_CURLY: "R_CURLY",
	token.L_BRACK: "L_BRACK", token.R_BRACK: "R_BRACK", token.L_ANGLE: "L_ANGLE",
	token.R_ANGLE: "R_ANGLE", token.POUND: "POUND", token.PLUS: "PLUS", token.MINUS: "MINUS",
	token.SLASH: "SLASH", token.DOT: "DOT", token.DOT2: "DOT2", token.DOT3: "DOT3",
	token.DOT2EQ: "DOT2EQ", token.COLON: "COLON", token.COLON2: "COLON2", token.EQ: "EQ",
	token.BANG: "BANG", token.NEQ: "NEQ", token.THIN_ARROW: "THIN_ARROW", token.LTEQ: "LTEQ",
	token.GTEQ: "GTEQ", token.AMP2: "AMP2", token.SHR: "SHR", token.SHREQ: "SHREQ",
	token.FRONTMATTER: "FRONTMATTER", token.INT_NUMBER: "INT_NUMBER",
}

const benchmarkCode = `
use std::collections::HashMap;

/// Counts words in a text.
pub fn count<'a>(text: &'a str) -> HashMap<&'a str, usize> {
    let mut map = HashMap::new();
    for word in text.split_whitespace() {
        *map.entry(word).or_insert(0) += 1; // count
    }
    let x = 0x1f_u8 as f64 * 1.5e3 + b'a' as f64;
    let s = r#"raw "string""#;
    map
}
`

func TestDyn2015LinearTime(t *testing.T) {
	const n = 50000
	input := strings.Repeat("dyn ", n)
	var l rust.Lexer
	l.Init(input)
	l.Edition = rust.Edition2015
	count := 0
	for tok := l.Next(); tok != token.EOI; tok = l.Next() {
		count++
		want := token.DYN_KW
		if count == n {
			want = token.IDENT
		}
		if tok != want {
			t.Fatalf("token #%d = %v, want %v", count, tok, want)
		}
	}
	if count != n {
		t.Fatalf("got %d tokens, want %d", count, n)
	}
}

func BenchmarkLexer(b *testing.B) {
	var l rust.Lexer
	for i := 0; i < b.N; i++ {
		l.Init(benchmarkCode)
		for tok := l.Next(); tok != token.EOI; tok = l.Next() {
		}
	}
	b.SetBytes(int64(len(benchmarkCode)))
}
