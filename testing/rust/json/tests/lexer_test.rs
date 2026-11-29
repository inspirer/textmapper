use json::{Lexer, STATE_FOO, STATE_INITIAL, Token};
use markup::Range;

/// Each input marks all occurrences of the token with guillemets.
const TESTS: &[(Token, &[&str])] = &[
    (Token::ID, &[r#" 0«foo» «barB1»"#]),
    (Token::JSONSTRING, &[r#"«"foo"» «"b\nar"» «"α"»"#]),
    (
        Token::JSONNUMBER,
        &["«1» «534»", "«1e9» «1.2» «1e-2»", "«1»e «-0»"],
    ),
    (Token::TRUE, &["«true»", "/* true */ «true» "]),
    (Token::FALSE, &["  «false» "]),
    (Token::KW_NULL, &["  «null» ", "nullx «null»"]),
    (Token::LBRACE, &["«{»"]),
    (Token::RBRACE, &["«}»"]),
    (Token::LBRACK, &["«[»"]),
    (Token::RBRACK, &["«]»"]),
    (Token::COLON, &["«:»"]),
    (Token::COMMA, &["«,»"]),
    (Token::MULTILINECOMMENT, &["  «/*  asda *** */» bar"]),
    (Token::CHAR_A, &["  «A» «α» «A»", "«A!»"]),
    (Token::CHAR_B, &["«B» A"]),
    (Token::INVALID_TOKEN, &["«%» «\"abc»", "«/*»"]),
];

#[test]
fn test_tokens() {
    for &(tok, inputs) in TESTS {
        for input in inputs {
            let (want, text) = markup::parse(input);
            let mut l = Lexer::new(&text);
            let mut got = Vec::new();
            loop {
                let next = l.next();
                if next == Token::EOI {
                    break;
                }
                if next == tok {
                    let (start, end) = l.pos();
                    got.push(Range::new(start, end));
                }
            }
            assert_eq!(
                markup::create(&text, &got),
                markup::create(&text, &want),
                "wrong {} tokens",
                tok.id()
            );
        }
    }
}

#[test]
fn test_start_conditions() {
    let mut l = Lexer::new("# #");
    assert_eq!(l.next(), Token::INVALID_TOKEN);
    l.state = STATE_FOO;
    assert_eq!(l.next(), Token::FOO);
    assert_eq!(l.text(), "#");
    l.state = STATE_INITIAL;
    assert_eq!(l.next(), Token::EOI);
}

#[test]
fn test_positions() {
    let mut l = Lexer::new("{\n  \"a\": /* c\n */ 1\r\n}");
    let mut got = Vec::new();
    loop {
        let tok = l.next();
        got.push((tok, l.text().to_string(), l.line(), l.column()));
        if tok == Token::EOI {
            break;
        }
    }
    let want = [
        (Token::LBRACE, "{", 1, 1),
        (Token::JSONSTRING, "\"a\"", 2, 3),
        (Token::COLON, ":", 2, 6),
        (Token::MULTILINECOMMENT, "/* c\n */", 2, 8),
        (Token::JSONNUMBER, "1", 3, 5),
        (Token::RBRACE, "}", 4, 1),
        (Token::EOI, "", 4, 2),
    ];
    let want: Vec<_> = want
        .iter()
        .map(|&(t, s, line, col)| (t, s.to_string(), line, col))
        .collect();
    assert_eq!(got, want);
}

#[test]
fn test_copy() {
    let mut l = Lexer::new("[true, false]");
    assert_eq!(l.next(), Token::LBRACK);
    let mut copy = l.clone();
    assert_eq!(copy.next(), Token::TRUE);
    assert_eq!(copy.next(), Token::COMMA);
    assert_eq!(l.next(), Token::TRUE);
    assert_eq!(l.location().begin, 1);
}

#[test]
fn test_token_names() {
    assert_eq!(Token::LBRACE.id(), "LBRACE");
    assert_eq!(Token::LBRACE.to_string(), "{");
    assert_eq!(Token::JSONSTRING.to_string(), "JSONSTRING");
    assert_eq!(Token::from_i32(Token::COLON as i32), Some(Token::COLON));
    assert_eq!(Token::from_i32(-1), None);
    assert_eq!(Token::from_i32(json::Token::ERROR as i32 + 1), None);
}
