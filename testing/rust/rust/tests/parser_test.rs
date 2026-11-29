//! The parser tests of parsers/rust (see tests/cases).

mod cases;
mod common;

use std::collections::HashSet;

use common::edition;
use markup::ParserTest;
use rust::{Listener, Location, NodeType, Parser, SyntaxError, TokenStream};

/// Checks the nodes of one type and the syntax errors against a test.
struct TestListener<'t> {
    test: &'t mut ParserTest,
    nt: NodeType,
    problems: Vec<String>,
}

impl Listener for TestListener<'_> {
    fn node(&mut self, t: NodeType, loc: Location) {
        if loc.begin == loc.end && t != NodeType::SourceFile {
            self.problems.push(format!(
                "empty {t} at {} in `{}`",
                loc.begin,
                self.test.source()
            ));
        }
        if t == self.nt {
            self.test.consume(loc.begin, loc.end);
        }
    }

    fn syntax_error(&mut self, err: &SyntaxError) -> bool {
        self.test.consume_error(err.location.begin);
        true
    }
}

#[test]
fn test_parser() {
    let mut parser = Parser::new();
    let mut seen = HashSet::new();
    let mut problems = Vec::new();
    for &(nt, inputs) in cases::PARSE_TESTS {
        seen.insert(nt);
        for input in inputs {
            let mut test = ParserTest::new(nt.as_str(), input);
            let source = test.source().to_string();
            let mut stream = TokenStream::new(&source);
            stream.set_edition(edition(input));
            let mut listener = TestListener {
                test: &mut test,
                nt,
                problems: Vec::new(),
            };
            let res = parser.parse(&mut stream, &mut listener);
            if res.is_ok() {
                // The parser does not report the file node.
                listener.node(NodeType::SourceFile, Location::new(0, source.len()));
            }
            problems.append(&mut listener.problems);
            problems.extend(test.done(res.is_err()));
        }
    }
    for i in 1..NodeType::NodeTypeMax as u16 {
        let nt = NodeType::from_u16(i);
        if !seen.contains(&nt) {
            problems.push(format!("{nt} is not tested"));
        }
    }
    assert!(problems.is_empty(), "\n{}", problems.join("\n"));
}

/// Checks the line reported for a syntax error, also where the token stream has read past the
/// broken token (after `::`, to tell a turbofish from a path separator).
#[test]
fn test_syntax_error_line() {
    let tests = [
        ("fn f() {\n\n  x y\n}", 3),
        ("struct ::\n\n\n;", 1),
        ("fn f() {\n    let x = 1 ::\n\n\n    bar;\n}", 2),
        ("fn f() { a::\n<b>\n; ::\nc d }", 4),
    ];
    let mut parser = Parser::new();
    for (input, line) in tests {
        let mut stream = TokenStream::new(input);
        let res = parser.parse(&mut stream, &mut |_: NodeType, _: Location| {});
        match res {
            Err(err) => assert_eq!(err.line, line, "parse({input:?})"),
            Ok(()) => panic!("parse({input:?}) succeeded, want a syntax error"),
        }
    }
}

/// Checks that nodes are reported in post-order, children before their parent and siblings from
/// left to right: the end offsets of the reported nodes never decrease.
#[test]
fn test_node_order() {
    struct OrderListener<'s> {
        src: &'s str,
        last: (NodeType, usize),
        problems: Vec<String>,
    }
    impl Listener for OrderListener<'_> {
        fn node(&mut self, t: NodeType, loc: Location) {
            if loc.end < self.last.1 {
                self.problems.push(format!(
                    "{t} at {}..{} is reported after {} ending at {} in `{}`",
                    loc.begin, loc.end, self.last.0, self.last.1, self.src
                ));
            }
            self.last = (t, loc.end);
        }

        fn syntax_error(&mut self, _err: &SyntaxError) -> bool {
            true
        }
    }

    let mut parser = Parser::new();
    let mut problems = Vec::new();
    for &(nt, inputs) in cases::PARSE_TESTS {
        for input in inputs {
            let test = ParserTest::new(nt.as_str(), input);
            let src = test.source();
            let mut stream = TokenStream::new(src);
            stream.set_edition(edition(input));
            let mut listener = OrderListener {
                src,
                last: (NodeType::NoType, 0),
                problems: Vec::new(),
            };
            let _ = parser.parse(&mut stream, &mut listener);
            problems.append(&mut listener.problems);
        }
    }
    assert!(problems.is_empty(), "\n{}", problems.join("\n"));
}

/// Checks that the parser recovers from broken inputs with nodes that cover at least one token
/// each, are within the input, and are reported in post-order. The inputs are the test inputs
/// with a suffix cut off.
#[test]
fn test_recovery_bounds() {
    struct BoundsListener<'s> {
        src: &'s str,
        last_end: usize,
    }
    impl Listener for BoundsListener<'_> {
        fn node(&mut self, t: NodeType, loc: Location) {
            let src = self.src;
            assert!(
                loc.begin <= loc.end && loc.end <= src.len(),
                "{t} at {loc:?} in {src:?}"
            );
            assert!(
                loc.begin < loc.end || t == NodeType::SourceFile,
                "empty {t} at {loc:?} in {src:?}"
            );
            assert!(
                loc.end >= self.last_end,
                "{t} at {loc:?} after {} in {src:?}",
                self.last_end
            );
            self.last_end = loc.end;
        }

        fn syntax_error(&mut self, err: &SyntaxError) -> bool {
            let loc = err.location;
            assert!(
                loc.begin <= loc.end && loc.end <= self.src.len(),
                "error at {loc:?} in {:?}",
                self.src
            );
            true
        }
    }

    let mut parser = Parser::new();
    for &(_, inputs) in cases::PARSE_TESTS {
        for input in inputs {
            let src = input.replace(['«', '»', '§'], "");
            for cut in (0..=src.len())
                .rev()
                .step_by(7)
                .filter(|&i| src.is_char_boundary(i))
            {
                let src = &src[..cut];
                let mut stream = TokenStream::new(src);
                let _ = parser.parse(&mut stream, &mut BoundsListener { src, last_end: 0 });
            }
        }
    }
}

#[test]
fn test_reuse() {
    // One parser and one stream can parse any number of inputs.
    let mut parser = Parser::new();
    let mut stream = TokenStream::default();
    let mut count = 0;
    for input in ["fn f() {}", "fn g( {}", "struct S;"] {
        stream.init(input);
        let res = parser.parse(&mut stream, &mut |_: NodeType, _: Location| count += 1);
        assert_eq!(res.is_ok(), input != "fn g( {}", "{input}");
    }
    assert!(count > 0);
}
