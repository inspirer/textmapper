//! Markup lets tests write down expectations inside their inputs.
//!
//! Guillemets mark ranges of the text: in `f(«x»)`, the range covers `x`. Ranges can nest. The
//! section sign marks the offset of an expected syntax error: `a §b`.
//!
//! [`parse`] and [`create`] convert between marked and plain text. [`ParserTest`] checks the
//! ranges and errors reported by a parser against the marked input.

use std::collections::HashMap;
use std::fmt;

const OPENING: char = '«';
const CLOSING: char = '»';
const ERROR: char = '§';

/// Range is a range of byte offsets.
#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct Range {
    pub start: usize,
    pub end: usize,
}

impl Range {
    pub fn new(start: usize, end: usize) -> Range {
        Range { start, end }
    }
}

impl fmt::Display for Range {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "[{},{}]", self.start, self.end)
    }
}

/// Extracts pairs of guillemets from text. Returns the ranges in the order of their closing
/// guillemets (that is, sorted by their end offsets, inner ranges first) and the text without
/// guillemets.
///
/// Panics if the guillemets are not balanced.
pub fn parse(text: &str) -> (Vec<Range>, String) {
    let mut out = String::with_capacity(text.len());
    let mut ranges = Vec::new();
    let mut stack = Vec::new();
    for c in text.chars() {
        match c {
            OPENING => stack.push(out.len()),
            CLOSING => {
                let start = stack
                    .pop()
                    .unwrap_or_else(|| panic!("unexpected closing guillemet in {text:?}"));
                ranges.push(Range::new(start, out.len()));
            }
            _ => out.push(c),
        }
    }
    assert!(stack.is_empty(), "missing closing guillemet in {text:?}");
    (ranges, out)
}

/// Returns the text with guillemets inserted at the given ranges.
///
/// Panics if a range does not fit into the text.
pub fn create(text: &str, ranges: &[Range]) -> String {
    // At the same offset, ranges that end there close first, then come empty ranges, then the
    // ranges that start there.
    let mut brackets: Vec<(usize, u8, &str)> = Vec::new();
    for r in ranges {
        assert!(
            r.start <= r.end && r.end <= text.len(),
            "{r} does not fit into {text:?}"
        );
        if r.start == r.end {
            brackets.push((r.start, 1, "«»"));
        } else {
            brackets.push((r.start, 2, "«"));
            brackets.push((r.end, 0, "»"));
        }
    }
    brackets.sort();

    let mut out = String::with_capacity(text.len() + 4 * ranges.len());
    let mut i = 0;
    for &(offset, _, s) in &brackets {
        out.push_str(&text[i..offset]);
        out.push_str(s);
        i = offset;
    }
    out.push_str(&text[i..]);
    out
}

/// ParserTest checks the ranges and syntax errors reported by a parser against an input with
/// expectations. All ranges of the tested kind (such as a node type) must be marked with
/// guillemets, syntax errors with the section sign.
///
/// An input containing `/*fails*/` is expected to fail parsing. An input without any marked
/// range must start with `/*no expectations*/`.
///
/// Problems are collected rather than reported right away, so that a test can check many inputs
/// and report all failures at once.
pub struct ParserTest {
    name: String,
    source: String,
    expected: HashMap<Range, usize>,
    errors: Vec<usize>,
    expect_failure: bool,
    problems: Vec<String>,
}

impl ParserTest {
    /// Creates a test named after the tested kind of ranges.
    pub fn new(name: &str, input: &str) -> ParserTest {
        let mut source = String::with_capacity(input.len());
        let mut expected = HashMap::new();
        let mut errors = Vec::new();
        let mut problems = Vec::new();
        let mut stack = Vec::new();
        for c in input.chars() {
            match c {
                OPENING => stack.push(source.len()),
                CLOSING => match stack.pop() {
                    Some(start) => {
                        *expected.entry(Range::new(start, source.len())).or_insert(0) += 1
                    }
                    None => problems.push(format!(
                        "test {name}: unexpected closing guillemet at {} in `{input}`",
                        source.len()
                    )),
                },
                ERROR => errors.push(source.len()),
                _ => source.push(c),
            }
        }
        if let Some(start) = stack.last() {
            problems.push(format!(
                "test {name}: missing closing guillemet at {start} in `{input}`"
            ));
        }
        if expected.is_empty() && !input.starts_with("/*no expectations*/") {
            problems.push(format!("test {name}: no expectations in `{input}`"));
        }
        ParserTest {
            name: name.to_string(),
            source,
            expected,
            errors,
            expect_failure: input.contains("/*fails*/"),
            problems,
        }
    }

    /// Returns the input without expectation markers.
    pub fn source(&self) -> &str {
        &self.source
    }

    /// Records a reported syntax error.
    pub fn consume_error(&mut self, offset: usize) {
        if self.errors.first() == Some(&offset) {
            self.errors.remove(0);
            return;
        }
        let (before, after) = split(&self.source, offset);
        self.problems.push(format!(
            "test {}: unexpected error at {offset} in `{before}_{after}`",
            self.name
        ));
    }

    /// Records a reported range.
    pub fn consume(&mut self, start: usize, end: usize) {
        if start > end || end > self.source.len() {
            self.problems.push(format!(
                "test {}: [{start}, {end}] must be a subrange of [0, {}]",
                self.name,
                self.source.len()
            ));
            return;
        }
        let r = Range::new(start, end);
        match self.expected.get_mut(&r) {
            Some(n) if *n > 1 => *n -= 1,
            Some(_) => {
                self.expected.remove(&r);
            }
            None => self.problems.push(format!(
                "test {}: unexpected occurrence: `{}`",
                self.name,
                create(&self.source, &[r])
            )),
        }
    }

    /// Checks that all expectations have been met, given whether parsing failed. Returns the
    /// problems found by the test.
    pub fn done(mut self, failed: bool) -> Vec<String> {
        if failed != self.expect_failure {
            let verdict = if failed { "failed" } else { "succeeded" };
            self.problems.push(format!(
                "test {}: parsing {verdict} for `{}`",
                self.name, self.source
            ));
            return self.problems;
        }
        let mut missing: Vec<_> = self.expected.keys().copied().collect();
        missing.sort();
        for r in missing {
            self.problems.push(format!(
                "test {}: not reported: `{}`",
                self.name,
                create(&self.source, &[r])
            ));
        }
        for &offset in &self.errors {
            let (before, after) = split(&self.source, offset);
            self.problems.push(format!(
                "test {}: missing error at {offset} in `{before}_{after}`",
                self.name
            ));
        }
        self.problems
    }
}

/// Splits s at offset, moving the offset to a character boundary if needed.
fn split(s: &str, mut offset: usize) -> (&str, &str) {
    offset = offset.min(s.len());
    while !s.is_char_boundary(offset) {
        offset -= 1;
    }
    s.split_at(offset)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_create() {
        assert_eq!(create("foo", &[]), "foo");
        assert_eq!(create("foo", &[Range::new(1, 2)]), "f«o»o");
        assert_eq!(
            create("foo", &[Range::new(1, 2), Range::new(1, 3)]),
            "f««o»o»"
        );
        assert_eq!(create("foo", &[Range::new(0, 3)]), "«foo»");
        assert_eq!(
            create("foo", &[Range::new(1, 1), Range::new(0, 1)]),
            "«f»«»oo"
        );
        assert_eq!(create("αβ", &[Range::new(2, 4)]), "α«β»");
    }

    #[test]
    fn test_parse() {
        assert_eq!(parse("f«o»o"), (vec![Range::new(1, 2)], "foo".to_string()));
        assert_eq!(
            parse("f««o»»o"),
            (vec![Range::new(1, 2), Range::new(1, 2)], "foo".to_string())
        );
        assert_eq!(
            parse("f««o»o»"),
            (vec![Range::new(1, 2), Range::new(1, 3)], "foo".to_string())
        );
        assert_eq!(parse("«α»β"), (vec![Range::new(0, 2)], "αβ".to_string()));
    }

    #[test]
    #[should_panic(expected = "missing closing guillemet")]
    fn test_parse_unbalanced() {
        parse("«foo");
    }

    #[test]
    fn test_parser_test() {
        let mut t = ParserTest::new("X", "«a» §b «c»");
        assert_eq!(t.source(), "a b c");
        t.consume(0, 1);
        t.consume_error(2);
        t.consume(4, 5);
        assert!(t.done(false).is_empty());

        let mut t = ParserTest::new("X", "«a» b");
        t.consume(2, 3);
        assert_eq!(
            t.done(false),
            vec![
                "test X: unexpected occurrence: `a «b»`",
                "test X: not reported: `«a» b`"
            ]
        );

        let mut t = ParserTest::new("X", "/*no expectations*/ /*fails*/ a§");
        t.consume_error(31);
        assert!(t.done(true).is_empty());

        let t = ParserTest::new("X", "/*no expectations*/ a§");
        assert_eq!(
            t.done(false),
            vec!["test X: missing error at 21 in `/*no expectations*/ a_`"]
        );

        let t = ParserTest::new("X", "a");
        assert_eq!(t.done(false), vec!["test X: no expectations in `a`"]);
    }
}
