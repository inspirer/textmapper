//! The parts of the lexer that regular expressions cannot express: editions, nested block
//! comments, raw strings, frontmatter, and the validation of literals.

use crate::lexer::{Lexer, STATE_INITIAL, STATE_START, STATE_SUFFIX};
use crate::token::Token;

/// Edition is an edition of the Rust language. Editions change the set of keywords and reserve
/// some prefixed literals.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum Edition {
    Edition2015,
    Edition2018,
    Edition2021,
    #[default]
    Edition2024,
}

impl Edition {
    /// Returns the edition with the given year, if there is one.
    pub fn from_year(year: u32) -> Option<Edition> {
        match year {
            2015 => Some(Edition::Edition2015),
            2018 => Some(Edition::Edition2018),
            2021 => Some(Edition::Edition2021),
            2024 => Some(Edition::Edition2024),
            _ => None,
        }
    }
}

/// Keywords occupy a contiguous range of tokens, starting with `_`. The keywords that only exist
/// in the forced form (`k#name`) come last.
const FIRST_KEYWORD: Token = Token::UNDERSCORE;
const FIRST_FORCED_ONLY_KEYWORD: Token = Token::CATCH_KW;
const LAST_KEYWORD: Token = Token::WRAP_BINDER_KW;

const BOM: &str = "\u{feff}";

fn is_keyword(tok: Token) -> bool {
    tok >= FIRST_KEYWORD && tok <= LAST_KEYWORD
}

/// Returns the keyword token for a name (strict, edition-dependent, weak and forced-only
/// keywords), if the name is a keyword.
pub(crate) fn keyword(name: &str) -> Option<Token> {
    // The lexer knows all keywords that have a text of their own.
    let mut l = Lexer::new(name);
    l.state = STATE_INITIAL;
    let tok = l.next();
    if is_keyword(tok) && l.offset == name.len() {
        return Some(tok);
    }
    // Forced-only keywords are named after their token: OFFSET_OF_KW is "offset_of".
    let mut i = FIRST_FORCED_ONLY_KEYWORD as i32;
    while i <= LAST_KEYWORD as i32 {
        let tok = Token::from_i32(i).unwrap_or_default();
        if tok
            .id()
            .strip_suffix("_KW")
            .is_some_and(|id| id.eq_ignore_ascii_case(name))
        {
            return Some(tok);
        }
        i += 1;
    }
    None
}

/// Reports whether a keyword is reserved in the given edition. It relies on the order of the
/// keywords in rust.tm: the strict keywords run from `Self` to `yield`, followed by the keywords
/// of the 2018 edition (`async` to `try`) and `gen` (2024).
pub(crate) fn is_reserved_keyword(tok: Token, ed: Edition) -> bool {
    if tok >= Token::SELF_TYPE_KW && tok <= Token::YIELD_KW {
        return true;
    }
    if tok >= Token::ASYNC_KW && tok <= Token::TRY_KW {
        return ed >= Edition::Edition2018;
    }
    tok == Token::GEN_KW && ed >= Edition::Edition2024
}

impl Lexer<'_> {
    /// Applies the rules that depend on the edition and on the character that follows a token.
    pub(crate) fn after_next(&mut self, mut tok: Token) -> Token {
        match self.state {
            STATE_SUFFIX => return tok,
            STATE_START if tok != Token::SHEBANG => self.state = STATE_INITIAL,
            _ => {}
        }
        let src = self.source.as_bytes();
        if self.offset - self.token_offset > 2
            && src[self.token_offset + 1] == b'#'
            && (tok == Token::IDENT || is_keyword(tok))
        {
            // Raw identifiers and forced keywords are taken literally.
            return tok;
        }

        match tok {
            // In 2015, `dyn` is a keyword only in front of a bound, and only in types. The token
            // stream checks the latter.
            Token::DYN_KW if self.edition < Edition::Edition2018 && !self.starts_bound() => {
                tok = Token::IDENT;
            }
            Token::ASYNC_KW | Token::AWAIT_KW | Token::TRY_KW
                if self.edition < Edition::Edition2018 =>
            {
                tok = Token::IDENT;
            }
            Token::GEN_KW if self.edition < Edition::Edition2024 => tok = Token::IDENT,
            _ => {}
        }

        // Since the 2021 edition, an identifier (or a keyword) immediately followed by `#`, `"` or
        // `'` is a reserved prefix, and so is a lifetime followed by `#` (raw lifetimes are
        // exempt).
        let ch = self.ch;
        if self.edition >= Edition::Edition2021
            && (ch == '#' as i32 || ch == '"' as i32 || ch == '\'' as i32)
        {
            let raw_lifetime = self.source[self.token_offset..self.offset].starts_with("'r#");
            if tok == Token::IDENT
                || is_keyword(tok)
                || (tok == Token::LIFETIME_IDENT && ch == '#' as i32 && !raw_lifetime)
            {
                tok = Token::INVALID_TOKEN;
            }
        }
        tok
    }

    /// Reports whether the next token can start a trait bound: an identifier, a lifetime, `?`,
    /// `for` or `(`.
    fn starts_bound(&self) -> bool {
        let mut c = self.clone();
        // Peek under 2018 rules so a following `dyn` does not recurse back into starts_bound().
        // Edition 2018 keywords (async/await/dyn/try) are identifiers in 2015 and can start a bound.
        c.edition = Edition::Edition2018;
        let mut tok = c.next();
        while tok == Token::COMMENT {
            tok = c.next();
        }
        match tok {
            Token::IDENT
            | Token::LIFETIME_IDENT
            | Token::QUESTION
            | Token::FOR_KW
            | Token::L_PAREN
            | Token::SELF_TYPE_KW
            | Token::SUPER_KW
            | Token::CRATE_KW
            | Token::SELF_KW
            | Token::ASYNC_KW
            | Token::AWAIT_KW
            | Token::DYN_KW
            | Token::TRY_KW => true,
            _ => tok >= Token::AUTO_KW && tok <= Token::YEET_KW,
        }
    }

    /// Reports whether the current token starts the file (after a byte order mark).
    fn at_file_start(&self) -> bool {
        self.token_offset == 0 || self.token_offset == BOM.len() && self.source.starts_with(BOM)
    }

    /// Handles `#!` in the start state. It is a shebang line only at the beginning of the file
    /// and only if the next token (ignoring whitespace and regular comments) is not `[`.
    pub(crate) fn shebang(&mut self) -> Token {
        if !self.at_file_start() || starts_attribute(&self.source[self.offset..]) {
            self.rewind(self.token_offset + 1);
            return Token::POUND;
        }
        match self.source[self.offset..].find('\n') {
            Some(i) => self.rewind(self.offset + i + 1),
            None => self.rewind(self.source.len()),
        }
        Token::SHEBANG
    }

    /// Consumes a block comment after its opening `/*`.
    pub(crate) fn block_comment(&mut self) -> Token {
        let (n, ok) = block_comment_len(&self.source.as_bytes()[self.token_offset..]);
        self.rewind(self.token_offset + n);
        let text = &self.source[self.token_offset..self.offset];
        if !ok {
            Token::INVALID_TOKEN
        } else if !is_block_doc(text) {
            Token::COMMENT
        } else if has_bare_cr(text.as_bytes()) {
            Token::INVALID_TOKEN
        } else if text.as_bytes()[2] == b'!' {
            Token::INNER_DOC_COMMENT
        } else {
            Token::OUTER_DOC_COMMENT
        }
    }

    /// Rejects line doc comments containing carriage returns that do not end a line.
    pub(crate) fn doc_comment(&mut self, tok: Token) -> Token {
        let text = &self.source.as_bytes()[self.token_offset..self.offset];
        if let Some(i) = text.iter().position(|&c| c == b'\r')
            && (i != text.len() - 1 || self.ch != '\n' as i32)
        {
            return Token::INVALID_TOKEN;
        }
        tok
    }

    /// Validates a frontmatter block once the blank lines in front of it and its opening line
    /// have been matched. The opening fence must start a line and have at most 255 dashes, the
    /// block must be closed by a line with the same number of dashes followed by optional
    /// horizontal whitespace, and every carriage return in between must be followed by a line
    /// feed. If any of this fails, the text is tokenized as regular Rust: the blank lines become
    /// whitespace and the dashes become minus signs.
    pub(crate) fn frontmatter(&mut self, space: &mut bool) -> Token {
        let src = self.source.as_bytes();
        let start = self.token_offset;
        let fence = start
            + src[start..self.offset]
                .iter()
                .position(|&c| c == b'-')
                .unwrap_or(0);
        let n = src[fence..]
            .iter()
            .position(|&c| c != b'-')
            .unwrap_or(src.len() - fence);

        let end = frontmatter_end(src, n, self.offset);
        if let Some(end) = end
            && (fence != start || self.at_file_start() || src[start - 1] == b'\n')
        {
            self.rewind(end);
            return Token::FRONTMATTER;
        }
        if fence != start {
            // Leading blank lines.
            self.rewind(fence);
            *space = true;
            return Token::WHITESPACE;
        }
        self.rewind(start + 1);
        Token::MINUS
    }

    /// Rejects raw identifiers that cannot be raw.
    pub(crate) fn raw_ident(&mut self) -> Token {
        if cannot_be_raw(&self.source[self.token_offset + 2..self.offset]) {
            return Token::INVALID_TOKEN;
        }
        Token::IDENT
    }

    /// Handles `'r#name`, which is a raw lifetime since the 2021 edition, and the lifetime `'r`
    /// followed by `#name` before.
    pub(crate) fn raw_lifetime(&mut self) -> Token {
        if self.edition < Edition::Edition2021 {
            self.rewind(self.token_offset + 2);
            return Token::LIFETIME_IDENT;
        }
        if self.ch == '\'' as i32 || cannot_be_raw(&self.source[self.token_offset + 3..self.offset])
        {
            return Token::INVALID_TOKEN;
        }
        Token::LIFETIME_IDENT
    }

    /// Handles `k#name`: a keyword token since the 2021 edition (or an error if name is not a
    /// keyword), and the identifier `k` followed by `#name` before.
    pub(crate) fn forced_keyword(&mut self) -> Token {
        if self.edition < Edition::Edition2021 {
            self.rewind(self.token_offset + 1);
            return Token::IDENT;
        }
        keyword(&self.source[self.token_offset + 2..self.offset]).unwrap_or(Token::INVALID_TOKEN)
    }

    /// Handles `#"` and `##`, reserved since the 2024 edition.
    pub(crate) fn reserved_pound(&mut self) -> Token {
        if self.edition < Edition::Edition2024 {
            self.rewind(self.token_offset + 1);
            return Token::POUND;
        }
        Token::INVALID_TOKEN
    }

    /// Handles an integer that is directly followed by `..` or by `.` and an identifier: only the
    /// integer is consumed.
    pub(crate) fn int_before_dot(&mut self) -> Token {
        let text = &self.source.as_bytes()[self.token_offset..self.offset];
        let dot = text.iter().position(|&c| c == b'.').unwrap_or(text.len());
        self.rewind(self.token_offset + dot);
        let text = &text[..dot];
        if text.len() >= 2 && text[0] == b'0' {
            let digits: &[u8] = match text[1] {
                b'b' => b"01",
                b'o' => b"01234567",
                b'x' => b"0123456789abcdefABCDEF",
                _ => return Token::INT_NUMBER,
            };
            let body = &text[2..];
            if body.iter().all(|&c| c == b'_')
                || !body.iter().all(|c| *c == b'_' || digits.contains(c))
            {
                return Token::INVALID_TOKEN;
            }
        }
        Token::INT_NUMBER
    }

    /// Returns the end of the literal suffix (an identifier) starting at offset, or offset if
    /// there is none.
    fn literal_suffix_end(&self, offset: usize) -> usize {
        let mut c = self.clone();
        c.rewind(offset);
        c.state = STATE_SUFFIX;
        let tok = c.next();
        if tok != Token::INVALID_TOKEN && tok != Token::EOI {
            return c.offset;
        }
        offset
    }

    /// Consumes a raw string literal after its opening delimiter (r#*").
    pub(crate) fn raw_string(&mut self, tok: Token) -> Token {
        if tok == Token::C_STRING && self.edition < Edition::Edition2021 {
            // Before 2021, `cr` is an identifier.
            self.rewind(self.token_offset + 2);
            return Token::IDENT;
        }
        let src = self.source.as_bytes();
        let hashes = src[self.token_offset..self.offset]
            .iter()
            .filter(|&&c| c == b'#')
            .count();
        let Some(i) = find_closing_quote(&src[self.offset..], hashes) else {
            self.rewind(src.len());
            return Token::INVALID_TOKEN;
        };
        let content = &src[self.offset..self.offset + i];
        let end = self.offset + i + 1 + hashes;
        self.rewind(self.literal_suffix_end(end));
        if hashes > 255 || has_bare_cr(content) || &src[end..self.offset] == b"_" {
            return Token::INVALID_TOKEN;
        }
        match tok {
            Token::BYTE_STRING if content.iter().any(|&c| c >= 0x80) => Token::INVALID_TOKEN,
            Token::C_STRING if content.contains(&0) => Token::INVALID_TOKEN,
            _ => tok,
        }
    }

    /// Handles the opening delimiter of a raw string that is not followed by a quote. Before
    /// 2021, C strings do not exist, so `cr#x` is the identifier `cr` followed by `#` and `x`.
    pub(crate) fn malformed_raw_string(&mut self) -> Token {
        if self.source.as_bytes()[self.token_offset] == b'c' && self.edition < Edition::Edition2021
        {
            self.rewind(self.token_offset + 2);
            return Token::IDENT;
        }
        Token::INVALID_TOKEN
    }

    /// Validates a character, byte, string, byte string or C string literal (other than raw
    /// strings) once its boundaries are known: escapes must be valid, byte literals must be ASCII,
    /// C strings cannot contain NUL, and carriage returns must end lines.
    pub(crate) fn quoted(&mut self, tok: Token) -> Token {
        let (mode, q) = match tok {
            Token::CHAR => (EscapeMode::Char, b'\''),
            Token::BYTE => (EscapeMode::Byte, b'\''),
            Token::STRING => (EscapeMode::Str, b'"'),
            Token::BYTE_STRING => (EscapeMode::ByteStr, b'"'),
            Token::C_STRING => {
                if self.edition < Edition::Edition2021 {
                    // Before 2021, `c` is an identifier.
                    self.rewind(self.token_offset + 1);
                    return Token::IDENT;
                }
                (EscapeMode::CStr, b'"')
            }
            _ => return tok,
        };
        let text = &self.source.as_bytes()[self.token_offset..self.offset];
        let open = text.iter().position(|&c| c == q).unwrap_or(0);
        let close = text.iter().rposition(|&c| c == q).unwrap_or(text.len());
        let (content, suffix) = (&text[open + 1..close], &text[close + 1..]);
        if suffix == b"_" {
            return Token::INVALID_TOKEN;
        }
        let ok = match mode {
            EscapeMode::Char | EscapeMode::Byte => valid_char(content, mode),
            _ => valid_string(content, mode),
        };
        if ok { tok } else { Token::INVALID_TOKEN }
    }
}

/// Reports whether s, after whitespace and comments that are not doc comments, starts with `[`.
fn starts_attribute(mut s: &str) -> bool {
    loop {
        s = s.trim_start_matches(is_whitespace);
        if s.starts_with("//") && !is_line_doc(s) {
            match s.find('\n') {
                Some(i) => s = &s[i..],
                None => return false,
            }
        } else if s.starts_with("/*") && !is_block_doc(s) {
            match block_comment_len(s.as_bytes()) {
                (n, true) => s = &s[n..],
                _ => return false,
            }
        } else {
            return s.starts_with('[');
        }
    }
}

fn is_whitespace(c: char) -> bool {
    matches!(
        c,
        '\t' | '\n'
            | '\u{b}'
            | '\u{c}'
            | '\r'
            | ' '
            | '\u{85}'
            | '\u{200e}'
            | '\u{200f}'
            | '\u{2028}'
            | '\u{2029}'
    )
}

fn is_horizontal_whitespace(c: u8) -> bool {
    c == b' ' || c == b'\t'
}

/// Reports whether a line comment is a doc comment (`///` but not `////`, or `//!`).
fn is_line_doc(s: &str) -> bool {
    s.starts_with("//!") || s.starts_with("///") && !s.starts_with("////")
}

/// Reports whether a block comment is a doc comment (`/**` except `/***` and `/**/`, or `/*!`).
fn is_block_doc(s: &str) -> bool {
    s.starts_with("/*!") || s.starts_with("/**") && !s.starts_with("/***") && !s.starts_with("/**/")
}

/// Returns the length of the (nested) block comment at the start of s, and false if it is not
/// terminated.
fn block_comment_len(s: &[u8]) -> (usize, bool) {
    let mut depth = 0;
    let mut i = 0;
    while i + 1 < s.len() {
        if s[i] == b'/' && s[i + 1] == b'*' {
            depth += 1;
            i += 2;
        } else if s[i] == b'*' && s[i + 1] == b'/' {
            depth -= 1;
            i += 2;
            if depth == 0 {
                return (i, true);
            }
        } else {
            i += 1;
        }
    }
    (s.len(), false)
}

/// Reports whether s contains a carriage return that is not followed by a line feed.
fn has_bare_cr(s: &[u8]) -> bool {
    s.iter()
        .enumerate()
        .any(|(i, &c)| c == b'\r' && s.get(i + 1) != Some(&b'\n'))
}

/// Returns the end of a frontmatter block opened by n dashes at offset fence, with the opening
/// line ending at offset body.
fn frontmatter_end(src: &[u8], n: usize, body: usize) -> Option<usize> {
    if n > 255 {
        return None;
    }
    // The closing fence starts a line with n dashes.
    let mut close_start = None;
    let mut i = body - 1;
    while let Some(nl) = src[i..].iter().position(|&c| c == b'\n') {
        let line = i + nl + 1;
        if src.len() - line >= n && src[line..line + n].iter().all(|&c| c == b'-') {
            close_start = Some(line);
            break;
        }
        i = line;
    }
    let close_start = close_start?;
    if has_bare_cr(&src[body..close_start]) {
        return None;
    }
    let close_end = close_start + n;
    let end = match src[close_end..].iter().position(|&c| c == b'\n') {
        Some(nl) => close_end + nl + 1,
        None => src.len(),
    };
    let mut rest = &src[close_end..end];
    if rest.first() == Some(&b'-') {
        return None; // the closing fence is longer than the opening one
    }
    if let Some(r) = rest.strip_suffix(b"\r\n") {
        rest = r;
    } else if let Some(r) = rest.strip_suffix(b"\n") {
        rest = r;
    }
    if rest.iter().all(|&c| is_horizontal_whitespace(c)) {
        Some(end)
    } else {
        None
    }
}

fn cannot_be_raw(name: &str) -> bool {
    matches!(name, "_" | "crate" | "self" | "super" | "Self")
}

/// Returns the offset of the quote that closes a raw string with the given number of hashes.
fn find_closing_quote(s: &[u8], hashes: usize) -> Option<usize> {
    let mut i = 0;
    while let Some(q) = s[i..].iter().position(|&c| c == b'"') {
        let at = i + q;
        if s.len() - at > hashes && s[at + 1..at + 1 + hashes].iter().all(|&c| c == b'#') {
            return Some(at);
        }
        i = at + 1;
    }
    None
}

/// EscapeMode selects the rules for escapes and characters in a quoted literal.
#[derive(Clone, Copy, PartialEq, Eq)]
enum EscapeMode {
    Char,
    Byte,
    Str,
    ByteStr,
    CStr,
}

/// Checks the content of a character or byte literal: exactly one character or one escape
/// sequence.
fn valid_char(s: &[u8], mode: EscapeMode) -> bool {
    if s.is_empty() {
        return false;
    }
    if s[0] == b'\\' {
        return matches!(escape(s, mode), Some(n) if n == s.len());
    }
    let Some(c) = std::str::from_utf8(s).ok().and_then(|s| s.chars().next()) else {
        return false;
    };
    if matches!(c, '\n' | '\r' | '\t' | '\'') || mode == EscapeMode::Byte && !c.is_ascii() {
        return false;
    }
    c.len_utf8() == s.len()
}

/// Checks the content of a string, byte string or C string literal.
fn valid_string(s: &[u8], mode: EscapeMode) -> bool {
    let mut i = 0;
    while i < s.len() {
        let c = s[i];
        if c == b'\\' {
            if i + 1 < s.len()
                && (s[i + 1] == b'\n' || s[i + 1] == b'\r' && i + 2 < s.len() && s[i + 2] == b'\n')
            {
                // A line continuation skips all ASCII whitespace that follows.
                i += 1;
                while i < s.len() && matches!(s[i], b' ' | b'\t' | b'\n' | b'\r') {
                    i += 1;
                }
                continue;
            }
            match escape(&s[i..], mode) {
                Some(n) => i += n,
                None => return false,
            }
        } else if c == b'\r' {
            if i + 1 == s.len() || s[i + 1] != b'\n' {
                return false;
            }
            i += 2;
        } else if c == 0 && mode == EscapeMode::CStr || c >= 0x80 && mode == EscapeMode::ByteStr {
            return false;
        } else {
            i += 1;
        }
    }
    true
}

/// Validates the escape sequence at the start of s (s[0] is a backslash) and returns its length.
fn escape(s: &[u8], mode: EscapeMode) -> Option<usize> {
    if s.len() < 2 {
        return None;
    }
    match s[1] {
        b'n' | b'r' | b't' | b'\\' | b'\'' | b'"' => Some(2),
        b'0' => (mode != EscapeMode::CStr).then_some(2),
        b'x' => {
            if s.len() < 4 || !s[2].is_ascii_hexdigit() || !s[3].is_ascii_hexdigit() {
                return None;
            }
            let v = hex_value(s[2]) << 4 | hex_value(s[3]);
            if v > 0x7f && (mode == EscapeMode::Char || mode == EscapeMode::Str)
                || v == 0 && mode == EscapeMode::CStr
            {
                return None;
            }
            Some(4)
        }
        b'u' => {
            if s.len() < 4 || s[2] != b'{' || s[3] == b'_' || s[3] == b'}' {
                return None;
            }
            let mut value: u32 = 0;
            let mut digits = 0;
            for (i, &c) in s.iter().enumerate().skip(3) {
                match c {
                    b'_' => {}
                    b'}' => {
                        if digits > 6 || mode == EscapeMode::Byte || mode == EscapeMode::ByteStr {
                            return None;
                        }
                        if value > 0x10ffff || (0xd800..=0xdfff).contains(&value) {
                            return None;
                        }
                        if value == 0 && mode == EscapeMode::CStr {
                            return None;
                        }
                        return Some(i + 1);
                    }
                    _ if c.is_ascii_hexdigit() => {
                        digits += 1;
                        if digits <= 6 {
                            value = value << 4 | hex_value(c);
                        }
                    }
                    _ => return None,
                }
            }
            None
        }
        _ => None,
    }
}

fn hex_value(c: u8) -> u32 {
    match c {
        b'0'..=b'9' => (c - b'0') as u32,
        b'a'..=b'f' => (c - b'a') as u32 + 10,
        _ => (c - b'A') as u32 + 10,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_keyword() {
        assert_eq!(keyword("fn"), Some(Token::FN_KW));
        assert_eq!(keyword("_"), Some(Token::UNDERSCORE));
        assert_eq!(keyword("Self"), Some(Token::SELF_TYPE_KW));
        assert_eq!(keyword("union"), Some(Token::UNION_KW));
        assert_eq!(keyword("offset_of"), Some(Token::OFFSET_OF_KW));
        assert_eq!(keyword("wrap_binder"), Some(Token::WRAP_BINDER_KW));
        assert_eq!(keyword("fnx"), None);
        assert_eq!(keyword("fn x"), None);
        assert_eq!(keyword(""), None);
    }

    #[test]
    fn test_frontmatter_end() {
        let src = b"---\nx\n---\n";
        assert_eq!(frontmatter_end(src, 3, 4), Some(10));
        assert_eq!(frontmatter_end(b"---\nx\n----\n", 3, 4), None);
        assert_eq!(frontmatter_end(b"---\nx\n", 3, 4), None);
    }

    #[test]
    fn test_find_closing_quote() {
        assert_eq!(find_closing_quote(b"ab\"#", 1), Some(2));
        assert_eq!(find_closing_quote(b"a\"b\"##", 2), Some(3));
        assert_eq!(find_closing_quote(b"a\"#", 2), None);
    }
}
