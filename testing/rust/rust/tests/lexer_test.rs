//! The lexer tests of parsers/rust (see tests/cases).

mod cases;
mod common;

use std::collections::HashSet;

use common::edition;
use markup::ParserTest;
use rust::{Edition, Lexer, NUM_TOKENS, Token};

#[test]
fn test_lexer() {
    // Produced by the parser and the token stream, not by the lexer.
    let mut seen: HashSet<Token> = [
        Token::WHITESPACE,
        Token::ERROR,
        Token::TURBOFISH,
        Token::FORCED_AUTO_KW,
        Token::FORCED_BIKESHED_KW,
        Token::FORCED_DEFAULT_KW,
        Token::FORCED_MACRO_RULES_KW,
        Token::FORCED_RAW_KW,
        Token::FORCED_SAFE_KW,
        Token::FORCED_UNION_KW,
        Token::FORCED_YEET_KW,
        Token::LIFETIME_KW,
        Token::SUFFIXED_INT,
        Token::SUFFIXED_STRING,
        Token::RESOLVESHIFT,
    ]
    .into_iter()
    .collect();

    let mut problems = Vec::new();
    for &(tok, inputs) in cases::LEXER_TESTS {
        seen.insert(tok);
        for input in inputs {
            let mut test = ParserTest::new(tok.id(), input);
            let mut l = Lexer::new(test.source());
            l.edition = edition(input);
            let mut ranges = Vec::new();
            loop {
                let next = l.next();
                if next == Token::EOI {
                    break;
                }
                if next == tok {
                    ranges.push(l.pos());
                }
            }
            for (start, end) in ranges {
                test.consume(start, end);
            }
            problems.extend(test.done(false));
        }
    }
    for i in 1..NUM_TOKENS as i32 {
        let tok = Token::from_i32(i).unwrap();
        if !seen.contains(&tok) {
            problems.push(format!("{} is not tested", tok.id()));
        }
    }
    assert!(problems.is_empty(), "\n{}", problems.join("\n"));
}

#[test]
fn test_token_sequences() {
    let mut problems = Vec::new();
    for &(input, want) in cases::SEQUENCE_TESTS {
        let mut l = Lexer::new(input);
        let mut got = Vec::new();
        loop {
            let tok = l.next();
            if tok == Token::EOI {
                break;
            }
            got.push(tok.id());
        }
        let got = got.join(" ");
        if got != want {
            problems.push(format!("lex({input:?}) = {got}, want {want}"));
        }
    }
    assert!(problems.is_empty(), "\n{}", problems.join("\n"));
}

/// Tokens cover the input in order and are never empty, whatever the input.
#[test]
fn test_tokens_cover_input() {
    let mut inputs: Vec<String> = Vec::new();
    for &(_, cases) in cases::LEXER_TESTS {
        inputs.extend(cases.iter().map(|s| s.replace(['«', '»', '§'], "")));
    }
    for &(_, cases) in cases::PARSE_TESTS {
        inputs.extend(cases.iter().map(|s| s.replace(['«', '»', '§'], "")));
    }
    for src in &inputs {
        for edition in [Edition::Edition2015, Edition::Edition2024] {
            let mut l = Lexer::new(src);
            l.edition = edition;
            let mut end = 0;
            loop {
                let tok = l.next();
                if tok == Token::EOI {
                    break;
                }
                let (s, e) = l.pos();
                assert!(
                    s >= end && e > s && e <= src.len(),
                    "{tok:?} at {s}..{e} after {end} in {src:?}"
                );
                end = e;
            }
        }
    }
}
