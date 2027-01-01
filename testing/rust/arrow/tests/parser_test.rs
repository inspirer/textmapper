use arrow::{Lexer, Location, NodeType, Parser};
use markup::ParserTest;
use std::collections::HashMap;

/// Inputs mark all nodes of the tested type with guillemets.
const TESTS: &[(NodeType, &[&str])] = &[
    (
        NodeType::Arrow,
        &[
            "«() => a»",
            "(«(a) => b»), (c)",
            "«(a, b = «(c) => d») => «(e) => f»»",
            "«(a = «(b = «(c = d) => e») => f») => g»",
            "(«(a = (b), c = «() => (d)») => e»)",
        ],
    ),
    (
        NodeType::Paren,
        &[
            "«(a)», () => «(b)»",
            "«(«(«(a)»)»)»",
            "(a = «(b)», c = () => «(d)») => «(e)»",
            "«((a = «(b)») => «(c)»)»",
        ],
    ),
    (
        NodeType::Param,
        &[
            "(«a», «b = (c)») => d",
            "(«a = («b = («c») => d») => e», «f») => (g)",
        ],
    ),
];

#[test]
fn test_node_types() {
    let mut parser = Parser::new();
    let mut problems = Vec::new();
    for &(nt, inputs) in TESTS {
        for input in inputs {
            let mut test = ParserTest::new(nt.as_str(), input);
            let source = test.source().to_string();
            let mut lexer = Lexer::new(&source);
            let res = parser.parse(&mut lexer, &mut |t: NodeType, loc: Location| {
                if t == nt {
                    test.consume(loc.begin, loc.end);
                }
            });
            problems.extend(test.done(res.is_err()));
        }
    }
    assert!(problems.is_empty(), "\n{}", problems.join("\n"));
}

#[test]
fn test_errors() {
    let mut parser = Parser::new();
    for (input, offset) in [
        ("(a, b)", 2),
        ("()", 1),
        ("(a = (b, c) => d)", 3),
        ("((a) => b", 9),
        ("(a = (b, c)) => d", 3),
        ("(a) =>", 6),
    ] {
        let res = parser.parse(&mut Lexer::new(input), &mut |_: NodeType, _: Location| {});
        assert_eq!(res.unwrap_err().location.begin, offset, "{input}");
    }
}

#[test]
fn test_nested_lookaheads_take_linear_time() {
    // Without a cache for the results, every level doubles the time.
    let nested = "(a = ".repeat(500) + "b" + &") => c".repeat(500);
    // The cache does not keep all of these results.
    let text = nested + &", (a = (b)) => (c)".repeat(5000);

    let mut count = HashMap::new();
    let res = Parser::new().parse(&mut Lexer::new(&text), &mut |t: NodeType, _: Location| {
        *count.entry(t).or_insert(0) += 1;
    });
    assert_eq!(res, Ok(()));
    assert_eq!(count[&NodeType::Arrow], 5500);
    assert_eq!(count[&NodeType::Paren], 10000);
}
