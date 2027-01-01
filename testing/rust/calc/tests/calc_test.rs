use calc::{Expr, Listener, Location, NodeType, Parser, Stmt, SyntaxError, TokenStream};
use markup::ParserTest;

fn parse_expr(src: &str) -> Result<String, SyntaxError> {
    let mut parser = Parser::new();
    let mut stream = TokenStream::new(src);
    parser
        .parse_expr(&mut stream, &mut |_: NodeType, _: Location| {})
        .map(|e| e.to_string())
}

#[test]
fn test_precedence() {
    let tests = [
        ("1 + 2 * 3", "(1 + (2 * 3))"),
        ("1 - 2 - 3", "((1 - 2) - 3)"),
        ("2 ^ 3 ^ 2", "(2 ^ (3 ^ 2))"),
        ("-2 ^ 2", "((-2) ^ 2)"),
        ("(1 + 2) * 3", "((1 + 2) * 3)"),
        ("x / y * z", "((x / y) * z)"),
        ("f() + g(1) * h(1, 2 + 3)", "(f() + (g(1) * h(1, (2 + 3))))"),
    ];
    for (input, want) in tests {
        assert_eq!(parse_expr(input), Ok(want.to_string()), "{input}");
    }
}

#[test]
fn test_stmt_input_stops_after_the_statement() {
    // The Stmt input does not need the end of input: parsing stops after the semicolon.
    let mut parser = Parser::new();
    let mut stream = TokenStream::new("let x = 1 + f(2); 3 +");
    let stmt = parser
        .parse_stmt(&mut stream, &mut |_: NodeType, _: Location| {})
        .unwrap();
    match stmt {
        Stmt::Let(name, e) => assert_eq!((name, e.to_string()), ("x", "(1 + f(2))".to_string())),
        _ => panic!("got {stmt:?}"),
    }

    // The Expr input does.
    assert!(parse_expr("x y").is_err());
}

#[test]
fn test_run() {
    assert_eq!(calc::run("1 + 2; 2 * 3;"), Ok(vec![3.0, 6.0]));
    assert_eq!(
        calc::run("let a = 2; let b = a ^ 10; b / 4 - a;"),
        Ok(vec![254.0])
    );
    assert_eq!(
        calc::run("max(1, 7, 3); min(4, -1); sqrt(16);"),
        Ok(vec![7.0, -1.0, 4.0])
    );
    assert_eq!(calc::run("let x = 1; x = x + 2; x;"), Ok(vec![3.0]));
    assert_eq!(calc::run("x = 1;"), Err("unknown variable x".to_string()));
    assert_eq!(calc::run("y;"), Err("unknown variable y".to_string()));
    assert_eq!(
        calc::run("max();"),
        Err("cannot call max with 0 arguments".to_string())
    );
    assert_eq!(calc::run("1 +;"), Err("syntax error at line 1".to_string()));
}

/// Collects the program nodes and recovers from all errors.
#[derive(Default)]
struct Recorder {
    nodes: Vec<(NodeType, Location)>,
    errors: Vec<Location>,
}

impl Listener for Recorder {
    fn node(&mut self, t: NodeType, loc: Location) {
        self.nodes.push((t, loc));
    }

    fn syntax_error(&mut self, err: &SyntaxError) -> bool {
        self.errors.push(err.location);
        true
    }
}

#[test]
fn test_recovery() {
    let src = "1 + ; let = 2; 3;";
    let mut parser = Parser::new();
    let mut stream = TokenStream::new(src);
    let mut rec = Recorder::default();
    let program = parser.parse_program(&mut stream, &mut rec).unwrap();
    assert_eq!(
        program,
        [
            Stmt::Error(Location::new(0, 3)),
            Stmt::Error(Location::new(6, 13)),
            Stmt::Expr(Expr::Number(3.0))
        ]
    );
    // The second error comes within four tokens after the first one and is not reported.
    assert_eq!(rec.errors, [Location::new(4, 5)]);
}

/// Checks the nodes of one type against a test.
struct TestListener<'t> {
    test: &'t mut ParserTest,
    nt: NodeType,
}

impl Listener for TestListener<'_> {
    fn node(&mut self, t: NodeType, loc: Location) {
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
fn test_nodes() {
    let tests: &[(NodeType, &[&str])] = &[
        (
            NodeType::Program,
            &["«1; 2;»", "«»", " # an empty program is at the end «»"],
        ),
        (
            NodeType::Stmt,
            &[
                "«1;» «let x = 2;» «x;»",
                "«1 + §;» «2;»",
                "«x = 1;» # comment\n «x = x + 1;» «x + 1;»",
                "«x = §;» «y = 1;»",
            ],
        ),
        (
            NodeType::Expr,
            &["««1» + ««2» * «3»»»;", "«f(«1», ««x» ^ «y»»)»;"],
        ),
        (
            NodeType::Comment,
            &[
                "1; «# one»\n«# two»\n2; «#three»",
                "f(«#a»\n1);",
                // The parser sees these comments twice because of the lookahead.
                "x «# one»\n= 1; x «# two»\n+ 1;",
            ],
        ),
        (NodeType::InvalidToken, &["1 «$» + 2;", "«@»"]),
    ];
    let mut problems = Vec::new();
    for &(nt, inputs) in tests {
        for input in inputs {
            let mut test = ParserTest::new(nt.as_str(), input);
            let source = test.source().to_string();
            let mut parser = Parser::new();
            let mut stream = TokenStream::new(&source);
            let res = parser.parse_program(
                &mut stream,
                &mut TestListener {
                    test: &mut test,
                    nt,
                },
            );
            problems.extend(test.done(res.is_err()));
        }
    }
    assert!(problems.is_empty(), "\n{}", problems.join("\n"));
}

#[test]
fn test_syntax_errors() {
    let tests = [
        ("1 + * 2;", 1, 4, 5),
        ("let x 1;", 1, 6, 7),
        ("\n(1;", 2, 3, 4),
        ("1", 1, 1, 1),
    ];
    for (input, line, begin, end) in tests {
        let mut parser = Parser::new();
        let mut stream = TokenStream::new(input);
        let res = parser.parse_program(&mut stream, &mut |_: NodeType, _: Location| {});
        assert_eq!(
            res,
            Err(SyntaxError {
                line,
                location: Location::new(begin, end)
            }),
            "{input:?}"
        );
    }
}
