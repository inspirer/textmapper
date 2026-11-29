//! The token stream between the lexer and the parser.

use crate::lexer_impl::{Edition, is_reserved_keyword, keyword};
use crate::parser::{NO_TOKEN, StackEntry, Symbol, reduce_all};
use crate::stream::TokenStream;
use crate::token::Token;

impl<'a> TokenStream<'a> {
    /// Selects the edition of the Rust language to parse (2024 by default).
    pub fn set_edition(&mut self, edition: Edition) {
        self.lexer.edition = edition;
    }

    /// Transforms the lexer stream into a stream of symbols for the parser.
    ///
    /// Outside token trees, it hides regular comments, turns `::` in front of `<`, `<<` or `(`
    /// into TURBOFISH, separates forced weak keywords, keyword lifetimes and suffixed literals
    /// from their unsuffixed/unforced forms, and splits glued operators (`>>`, `&&`, `<<`,
    /// `+=`...) and floats (`0.1` in `x.0.1`, `0e1` in `x.0e1`) when required by the parser
    /// state. In the 2015 edition, it also turns `dyn` back into an identifier where the parser
    /// cannot accept a trait object. The parts of a split token are handed out one by one and
    /// are never glued to the tokens that follow.
    ///
    /// Note: "stack" and "end_state" are None and -1 respectively during error recovery, when no
    /// tokens are split or rewritten.
    pub(crate) fn next(&mut self, stack: Option<&[StackEntry]>, end_state: i16) -> Symbol {
        let mut sym;
        let mut from_queue = false;
        if self.queued > 0 {
            // The parts of a split token are on the line of the token.
            self.queued -= 1;
            sym = self.queue[self.queued];
            from_queue = true;
        } else if self.ahead.symbol != NO_TOKEN {
            sym = self.ahead;
            self.ahead.symbol = NO_TOKEN;
            self.last_line = self.ahead_line;
        } else {
            sym = self.lex();
            self.last_line = self.lexer.token_line;
        }

        let Some(stack) = stack else {
            return sym;
        };
        let accepts = |tok: Token| {
            let top = stack.len() - 1;
            reduce_all(&stack[..top], stack[top].state, tok as i32, end_state).1
        };

        // `$` is accepted only inside token trees, where tokens must be preserved verbatim.
        let Some(tok) = Token::from_i32(sym.symbol) else {
            return sym;
        };
        match tok {
            Token::COLON2 => {
                if accepts(Token::DOLLAR) {
                    return sym;
                }
                if self.queued == 0 && self.ahead.symbol == NO_TOKEN {
                    self.ahead = self.lex();
                    self.ahead_line = self.lexer.token_line;
                }
                if self.queued == 0 {
                    let t = self.ahead.symbol;
                    if t == Token::L_ANGLE as i32
                        || t == Token::SHL as i32
                        || t == Token::L_PAREN as i32
                    {
                        sym.symbol = Token::TURBOFISH as i32;
                    }
                }
                sym
            }

            Token::DYN_KW => {
                // In 2015, `dyn` is an identifier outside of types: `fn dyn() {}`, `dyn(x)`.
                if self.lexer.edition < Edition::Edition2018
                    && !accepts(Token::DOLLAR)
                    && !accepts(tok)
                {
                    sym.symbol = Token::IDENT as i32;
                }
                sym
            }

            Token::AUTO_KW
            | Token::BIKESHED_KW
            | Token::DEFAULT_KW
            | Token::MACRO_RULES_KW
            | Token::PIN_KW
            | Token::RAW_KW
            | Token::REUSE_KW
            | Token::SAFE_KW
            | Token::UNION_KW
            | Token::YEET_KW => {
                // Forced weak keywords (`k#union`, `k#raw`...) are only valid in keyword
                // positions, never as identifiers.
                if self.text(&sym).starts_with("k#") && !accepts(Token::DOLLAR) {
                    sym.symbol = forced_weak_keyword(tok) as i32;
                }
                sym
            }

            Token::LIFETIME_IDENT => {
                // `'static` and `'_` are valid lifetimes but cannot be labels; other non-raw
                // reserved keywords cannot be lifetimes or labels.
                let name = &self.text(&sym)[1..];
                if !name.starts_with("r#") {
                    if name == "static" || name == "_" {
                        if !accepts(Token::DOLLAR) {
                            sym.symbol = Token::LIFETIME_KW as i32;
                        }
                    } else if keyword(name)
                        .is_some_and(|kw| is_reserved_keyword(kw, self.lexer.edition))
                        && !accepts(Token::DOLLAR)
                    {
                        sym.symbol = Token::INVALID_TOKEN as i32;
                    }
                }
                sym
            }

            Token::INT_NUMBER => {
                if !from_queue
                    && has_int_suffix(self.text(&sym).as_bytes())
                    && !accepts(Token::DOLLAR)
                {
                    sym.symbol = Token::SUFFIXED_INT as i32;
                }
                sym
            }

            Token::STRING => {
                let last = self.text(&sym).as_bytes().last().copied();
                if last != Some(b'"') && last != Some(b'#') && !accepts(Token::DOLLAR) {
                    sym.symbol = Token::SUFFIXED_STRING as i32;
                }
                sym
            }

            Token::BECOME_KW | Token::OFFSET_OF_KW => {
                // `become` and `k#offset_of` do not start an optional operand (of `return`,
                // `break`, `yield`, `do yeet`, or a range). A block-like statement before a new
                // statement also accepts `.`, so `!accepts(FN_KW)` excludes statement starts; a
                // struct spread `S { ..expr }` is distinguished from a range by accepting `}`
                // without `;` or `,`.
                if !accepts(Token::DOLLAR) {
                    let top = stack[stack.len() - 1].sym.symbol;
                    let in_opt_jump = accepts(Token::DOT) && !accepts(Token::FN_KW);
                    let in_range = top == Token::DOT2EQ as i32
                        || top == Token::DOT2 as i32
                            && !(accepts(Token::R_CURLY)
                                && !accepts(Token::SEMICOLON)
                                && !accepts(Token::COMMA));
                    if in_opt_jump || in_range {
                        sym.symbol = Token::INVALID_TOKEN as i32;
                    }
                }
                sym
            }

            Token::SHR
            | Token::GTEQ
            | Token::SHREQ
            | Token::SHL
            | Token::SHLEQ
            | Token::PLUSEQ
            | Token::AMP2
            | Token::PIPE2
            | Token::FLOAT_NUMBER => {
                if accepts(Token::DOLLAR) {
                    return sym;
                }
                self.split(sym, tok, accepts)
            }

            _ => sym,
        }
    }

    /// Returns the line of the last token handed out by next(). The lexer may have read further
    /// ahead.
    pub(crate) fn line(&self) -> usize {
        self.last_line
    }

    /// Returns the next token of the lexer that is not a comment.
    fn lex(&mut self) -> Symbol {
        loop {
            let tok = self.lexer.next();
            if tok != Token::COMMENT {
                return Symbol {
                    symbol: tok as i32,
                    location: self.lexer.location(),
                };
            }
        }
    }

    /// Returns the first part of sym and queues the rest if sym is not what the parser expects:
    ///
    ///   - `&&` that starts an operand is two borrows, even after an optional operand, where it
    ///     could be an operator: `return &&x` returns a double borrow;
    ///   - `<<` that starts an operand (after an optional operand) or generic arguments of a type
    ///     path in a cast (`x as Box<<T as Tr>::A>`) is two `<` tokens, not a shift;
    ///   - other tokens are split when the parser cannot accept them as a whole, except operators
    ///     right after an operand, which are errors rather than two operators: in
    ///     `if let x = y || z {}`, `||` cannot follow the scrutinee, and splitting it would turn
    ///     its first half into a bitwise or.
    ///
    /// An operand can start where the parser accepts a literal. An identifier is not enough:
    /// after `union` at the start of a statement, it would name a union, while `union && x` is an
    /// operator.
    fn split(&mut self, sym: Symbol, tok: Token, accepts: impl Fn(Token) -> bool) -> Symbol {
        let parts = match tok {
            Token::SHR | Token::GTEQ | Token::SHREQ => self.split_operator(sym, Token::R_ANGLE),
            Token::SHL | Token::SHLEQ => self.split_operator(sym, Token::L_ANGLE),
            Token::PLUSEQ => self.split_operator(sym, Token::PLUS),
            Token::AMP2 => self.split_operator(sym, Token::AMP),
            Token::PIPE2 => self.split_operator(sym, Token::PIPE),
            Token::FLOAT_NUMBER => self.split_float(sym, &accepts),
            _ => None,
        };
        let Some(parts) = parts else {
            return sym;
        };
        let split = match tok {
            // split_float already checked that FLOAT_NUMBER is not accepted and INT_NUMBER is.
            Token::FLOAT_NUMBER => true,
            Token::AMP2 if accepts(Token::INT_NUMBER) => true,
            Token::SHL
                if accepts(Token::INT_NUMBER)
                    || accepts(Token::TURBOFISH) && !accepts(Token::DOT) =>
            {
                true
            }
            _ => !accepts(tok) && !accepts(Token::SLASH),
        };
        if !split {
            return sym;
        }
        for i in (1..parts.len).rev() {
            self.queue[self.queued] = parts.symbols[i];
            self.queued += 1;
        }
        parts.symbols[0]
    }

    /// Splits off the first character of an operator.
    fn split_operator(&self, sym: Symbol, first: Token) -> Option<Parts> {
        let rest = match &self.text(&sym)[1..] {
            ">" => Token::R_ANGLE,
            "=" => Token::EQ,
            ">=" => Token::GTEQ,
            "<" => Token::L_ANGLE,
            "<=" => Token::LTEQ,
            "&" => Token::AMP,
            "|" => Token::PIPE,
            _ => return None,
        };
        let (begin, end) = (sym.location.begin, sym.location.end);
        Some(Parts::new(&[
            (first, begin, begin + 1),
            (rest, begin + 1, end),
        ]))
    }

    /// Splits a float with no suffix or signed exponent into tuple-field indices when the parser
    /// expects a tuple index rather than a float (e.g. `x.0.1`, `x.0e1`, `x.0.1e1`). Struct field
    /// names (`S { 0e1: 1 }`) reject floats and are excluded via `accepts(R_CURLY)`.
    fn split_float(&self, sym: Symbol, accepts: impl Fn(Token) -> bool) -> Option<Parts> {
        if accepts(Token::FLOAT_NUMBER) || !accepts(Token::INT_NUMBER) || accepts(Token::R_CURLY) {
            return None;
        }
        let text = self.text(&sym).as_bytes();
        let (begin, end) = (sym.location.begin, sym.location.end);
        let Some(dot) = text.iter().position(|&c| c == b'.') else {
            if !tuple_index_exp(text) {
                return None;
            }
            return Some(Parts::new(&[(Token::INT_NUMBER, begin, end)]));
        };
        if !decimal_digits(&text[..dot])
            || dot + 1 < text.len() && !tuple_index_exp(&text[dot + 1..])
        {
            return None;
        }
        let dot_offset = begin + dot;
        if dot_offset + 1 < end {
            return Some(Parts::new(&[
                (Token::INT_NUMBER, begin, dot_offset),
                (Token::DOT, dot_offset, dot_offset + 1),
                (Token::INT_NUMBER, dot_offset + 1, end),
            ]));
        }
        Some(Parts::new(&[
            (Token::INT_NUMBER, begin, dot_offset),
            (Token::DOT, dot_offset, dot_offset + 1),
        ]))
    }
}

/// The parts of a split token (at most three).
struct Parts {
    symbols: [Symbol; 3],
    len: usize,
}

impl Parts {
    fn new(parts: &[(Token, usize, usize)]) -> Parts {
        let mut ret = Parts {
            symbols: [Symbol::default(); 3],
            len: parts.len(),
        };
        for (i, &(tok, begin, end)) in parts.iter().enumerate() {
            ret.symbols[i] = Symbol {
                symbol: tok as i32,
                location: crate::Location::new(begin, end),
            };
        }
        ret
    }
}

/// Returns the token of a forced weak keyword (`k#union`), or INVALID_TOKEN for the weak keywords
/// that have no syntax here (`k#pin`, `k#reuse`).
fn forced_weak_keyword(tok: Token) -> Token {
    match tok {
        Token::AUTO_KW => Token::FORCED_AUTO_KW,
        Token::BIKESHED_KW => Token::FORCED_BIKESHED_KW,
        Token::DEFAULT_KW => Token::FORCED_DEFAULT_KW,
        Token::MACRO_RULES_KW => Token::FORCED_MACRO_RULES_KW,
        Token::RAW_KW => Token::FORCED_RAW_KW,
        Token::SAFE_KW => Token::FORCED_SAFE_KW,
        Token::UNION_KW => Token::FORCED_UNION_KW,
        Token::YEET_KW => Token::FORCED_YEET_KW,
        _ => Token::INVALID_TOKEN,
    }
}

/// Reports whether an integer literal ends with a suffix, such as `u8` in `1u8`. Hexadecimal
/// digits are not a suffix: `0x1f32` has none.
fn has_int_suffix(s: &[u8]) -> bool {
    if s.len() >= 2 && s[0] == b'0' {
        match s[1] {
            b'b' => return s[2..].iter().any(|&c| c != b'0' && c != b'1' && c != b'_'),
            b'o' => {
                return s[2..]
                    .iter()
                    .any(|&c| !(b'0'..=b'7').contains(&c) && c != b'_');
            }
            b'x' => return s[2..].iter().any(|&c| !c.is_ascii_hexdigit() && c != b'_'),
            _ => {}
        }
    }
    s.iter().any(|&c| !c.is_ascii_digit() && c != b'_')
}

fn decimal_digits(s: &[u8]) -> bool {
    !s.is_empty()
        && s[0].is_ascii_digit()
        && s[1..].iter().all(|&c| c.is_ascii_digit() || c == b'_')
}

/// Reports whether s, a float or the part of a float after its dot, is a decimal integer with an
/// optional unsigned exponent (`1`, `1e1`), which can be a tuple index.
fn tuple_index_exp(s: &[u8]) -> bool {
    if s.is_empty() || !s[0].is_ascii_digit() {
        return false;
    }
    let mut i = 1;
    while i < s.len() && (s[i].is_ascii_digit() || s[i] == b'_') {
        i += 1;
    }
    if i == s.len() {
        return true;
    }
    if s[i] != b'e' && s[i] != b'E' {
        return false;
    }
    let exp = &s[i + 1..];
    exp.iter().all(|&c| c.is_ascii_digit() || c == b'_') && exp.iter().any(|c| c.is_ascii_digit())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_has_int_suffix() {
        assert!(has_int_suffix(b"1u8"));
        assert!(has_int_suffix(b"0b1i32"));
        assert!(!has_int_suffix(b"0x1f32"));
        assert!(!has_int_suffix(b"1_000"));
        assert!(has_int_suffix(b"0o78"));
    }

    /// Checks that the token stream leaves tokens untouched inside a token tree: `&&` and `<<`
    /// are not split, `::` does not become TURBOFISH, and forced weak keywords, keyword lifetimes
    /// and suffixed literals keep their lexer token types.
    #[test]
    fn test_token_tree_preserves_tokens() {
        let end = (crate::parser::TM_ACTION.len() - 1) as i16;
        let tt_state = (0..end)
            .find(|&st| crate::parser::goto_state(st, Token::DOLLAR as i32) >= 0)
            .expect("no parser state accepts DOLLAR");

        let src = r#"&&x a::<T> a::(u8) << 'fn 'static '_ k#union 1u8 "a"x"#;
        let mut s = TokenStream::new(src);
        let stack = [StackEntry {
            state: tt_state,
            ..Default::default()
        }];
        let want = [
            Token::AMP2,
            Token::IDENT,
            Token::IDENT,
            Token::COLON2,
            Token::L_ANGLE,
            Token::IDENT,
            Token::R_ANGLE,
            Token::IDENT,
            Token::COLON2,
            Token::L_PAREN,
            Token::IDENT,
            Token::R_PAREN,
            Token::SHL,
            Token::LIFETIME_IDENT,
            Token::LIFETIME_IDENT,
            Token::LIFETIME_IDENT,
            Token::UNION_KW,
            Token::INT_NUMBER,
            Token::STRING,
        ];
        for (i, &w) in want.iter().enumerate() {
            let sym = s.next(Some(&stack), end);
            assert_eq!(
                Token::from_i32(sym.symbol),
                Some(w),
                "token {i} ({:?})",
                s.text(&sym)
            );
            assert_eq!(
                s.queued,
                0,
                "token {i} ({:?}) split into queued tokens",
                s.text(&sym)
            );
        }
    }

    #[test]
    fn test_tuple_index_exp() {
        assert!(tuple_index_exp(b"1"));
        assert!(tuple_index_exp(b"1e1"));
        assert!(tuple_index_exp(b"1_e_1"));
        assert!(!tuple_index_exp(b"1e"));
        assert!(!tuple_index_exp(b"1e+1"));
        assert!(!tuple_index_exp(b"e1"));
    }
}
