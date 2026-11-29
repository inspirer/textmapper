use json::{
    Error, LITERALS, Lexer, Listener, Location, Member, NodeFlags, NodeType, Options, Parser,
    SyntaxError, Token, Value, Warning,
};
use markup::ParserTest;

/// Inputs mark all nodes of the tested type with guillemets.
const TESTS: &[(NodeType, &[&str])] = &[
    (
        NodeType::EmptyObject,
        &[r#"«{}»"#, r#"«{ /* comment */ }»"#, r#"{"aa": «{}» }"#],
    ),
    (
        NodeType::JSONObject,
        &[
            r#"«{ "a" : "b" }»"#,
            r#"«{ "a" : ["b"] }»"#,
            r#"«{ "a" : {} }»"#,
            r#"«{ "a" : «{"q":B}» }»"#,
        ],
    ),
    (NodeType::JSONArray, &[r#"{ "a" : «["b"]» }"#, r#" «[]» "#]),
    (
        NodeType::JSONText,
        &[r#"«{ "a" : ["b", A] }»"#, r#" «"aa"» "#, r#" «A» "#],
    ),
    (NodeType::JSONMember, &[r#"[{ «"a" : ["b"]», «"q":[]» }]"#]),
    (
        NodeType::JSONValue,
        &[r#"«{ "a" : «[«"b"»]» }»"#, r#" «"aa"» "#],
    ),
    (NodeType::MultiLineComment, &[r#"{ "a"«/* abc */» : [] }"#]),
    (NodeType::JsonString, &[r#"{ «"a"» : [«"b"»] }"#]),
    (
        NodeType::InvalidToken,
        &[r#"{ "a" : [«%»] }"#, r#"[«%» 1, «%» 2«%»]"#],
    ),
    (
        NodeType::SyntaxProblem,
        &[r#"{ «"a" §"b"» }"#, r#"{ «"a": 1 §2», "b": 3, «"c" §4» }"#],
    ),
];

/// Collects the nodes of one type and the syntax errors for a ParserTest.
struct TestListener<'t> {
    test: &'t mut ParserTest,
    nt: NodeType,
}

impl Listener for TestListener<'_> {
    fn node(&mut self, t: NodeType, _flags: NodeFlags, loc: Location) {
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
fn test_node_types() {
    let options = Options::default();
    let mut problems = Vec::new();
    for &(nt, inputs) in TESTS {
        for input in inputs {
            let mut test = ParserTest::new(nt.as_str(), input);
            let source = test.source().to_string();
            let mut warnings = Vec::new();
            let mut parser = Parser::new(&options, &mut warnings);
            let mut lexer = Lexer::new(&source);
            let res = parser.parse(
                &mut lexer,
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
fn test_node_flags() {
    let mut got = Vec::new();
    let mut listener = |t: NodeType, flags: NodeFlags, _: Location| {
        if flags != NodeFlags::default() {
            got.push((t, flags));
        }
    };
    let options = Options::default();
    let mut warnings = Vec::new();
    let mut parser = Parser::new(&options, &mut warnings);
    let mut lexer = Lexer::new(r#"[{"a": 1} /* c */]"#);
    parser.parse(&mut lexer, &mut listener).unwrap();
    assert_eq!(
        got,
        [
            (NodeType::JSONMember, NodeFlags::Foo),
            (NodeType::JSONObject, NodeFlags::Foo),
            (NodeType::MultiLineComment, NodeFlags::Bar | NodeFlags::Foo),
            (NodeType::JSONArray, NodeFlags::Foo),
        ]
    );
    assert!((NodeFlags::Bar | NodeFlags::Foo).contains(NodeFlags::Foo));
}

fn parse(input: &str) -> Result<Value<'_>, Error> {
    json::parse(input, &Options::default(), &mut Vec::new())
}

#[test]
fn test_values() {
    let tests = [
        ("null", "null"),
        ("true", "true"),
        (" [ false , 1.5e1, -0 ] ", "[false, 15, -0]"),
        (
            r#"{"a": {"b": []}, "c": {}}"#,
            r#"{"a": {"b": []}, "c": {}}"#,
        ),
        (r#"["x\ny", A, {"k": B}]"#, r#"["x\ny", A, {"k": B}]"#),
        ("[[[]]]", "[[[]]]"),
    ];
    for (input, want) in tests {
        assert_eq!(
            parse(input).map(|v| v.to_string()),
            Ok(want.to_string()),
            "{input}"
        );
    }

    let v = parse(r#"{"a" : 1}"#).unwrap();
    assert_eq!(
        v,
        Value::Object(vec![Member {
            key: "\"a\"",
            key_location: Location::new(1, 4),
            value: Value::Number(1.0),
        }])
    );
}

#[test]
fn test_letters_depend_on_context() {
    // 'A' is a value inside arrays and at the top level, 'B' only as a member value.
    assert!(parse("[A]").is_ok());
    assert!(parse(r#"{"a": B}"#).is_ok());
    assert!(parse(r#"{"a": A}"#).is_err());
    assert!(parse("[B]").is_err());
}

#[test]
fn test_semantic_errors() {
    assert_eq!(
        parse("[1, 1e999]"),
        Err(Error::Semantic {
            location: Location::new(4, 9),
            message: "number 1e999 is out of range".into()
        })
    );

    let options = Options {
        max_key_length: Some(2),
        ..Options::default()
    };
    let mut warnings = Vec::new();
    assert_eq!(
        json::parse(r#"{"ab": 1, "abc": {}}"#, &options, &mut warnings),
        Err(Error::Semantic {
            location: Location::new(10, 15),
            message: "key \"abc\" is longer than 2 bytes".into()
        })
    );
}

#[test]
fn test_duplicate_keys() {
    let input = r#"{"a": 1, "b": 2, "a": 3}"#;
    let mut warnings = Vec::new();
    let v = json::parse(input, &Options::default(), &mut warnings).unwrap();
    assert_eq!(v.to_string(), input);
    assert_eq!(
        warnings,
        [Warning {
            location: Location::new(17, 20),
            message: "duplicate key \"a\"".into()
        }]
    );

    let options = Options {
        reject_duplicate_keys: true,
        ..Options::default()
    };
    let mut warnings = Vec::new();
    assert_eq!(
        json::parse(input, &options, &mut warnings),
        Err(Error::Semantic {
            location: Location::new(17, 20),
            message: "duplicate key \"a\"".into()
        })
    );
    assert!(warnings.is_empty());
}

#[test]
fn test_syntax_errors() {
    let tests = [
        ("", 1, 0, 0),
        ("[1,]", 1, 3, 4),
        ("[\n1\n2]", 3, 4, 5),
        ("{} {}", 1, 3, 4),
        ("%", 1, 1, 1),
    ];
    for (input, line, begin, end) in tests {
        let want = Error::Syntax(SyntaxError {
            line,
            location: Location::new(begin, end),
        });
        assert_eq!(parse(input), Err(want), "{input:?}");
    }
    assert_eq!(
        parse("[\n1\n2]").unwrap_err().to_string(),
        "syntax error at line 3"
    );
}

/// Records syntax errors and nodes, and recovers from all errors.
#[derive(Default)]
struct Recorder {
    errors: Vec<SyntaxError>,
    problems: Vec<Location>,
}

impl Listener for Recorder {
    fn node(&mut self, t: NodeType, _flags: NodeFlags, loc: Location) {
        if t == NodeType::SyntaxProblem {
            self.problems.push(loc);
        }
    }

    fn syntax_error(&mut self, err: &SyntaxError) -> bool {
        self.errors.push(*err);
        true
    }
}

#[test]
fn test_recovery() {
    let input = r#"{"a": , "b": [1 2], "c": 3}"#;
    let options = Options::default();
    let mut warnings = Vec::new();
    let mut parser = Parser::new(&options, &mut warnings);
    let mut lexer = Lexer::new(input);
    let mut rec = Recorder::default();
    let v = parser.parse(&mut lexer, &mut rec).unwrap();
    assert_eq!(v.to_string(), r#"{: null, : null, "c": 3}"#);
    assert_eq!(rec.problems, [Location::new(1, 6), Location::new(8, 18)]);
    assert_eq!(rec.errors.len(), 2);
    assert_eq!(rec.errors[0].location, Location::new(6, 7));

    // Without recovery, the parser stops at the first error.
    let mut parser = Parser::new(&options, &mut warnings);
    let mut lexer = Lexer::new(input);
    let res = parser.parse(&mut lexer, &mut |_: NodeType, _: NodeFlags, _: Location| {});
    assert_eq!(
        res,
        Err(Error::Syntax(SyntaxError {
            line: 1,
            location: Location::new(6, 7)
        }))
    );
}

#[test]
fn test_reuse() {
    let options = Options::default();
    let mut warnings = Vec::new();
    let mut parser = Parser::new(&options, &mut warnings);
    let inputs = ["[1]", "{", r#"{"a": [true]}"#];
    let mut got = Vec::new();
    for input in inputs {
        let mut lexer = Lexer::new(input);
        let res = parser.parse(&mut lexer, &mut |_: NodeType, _: NodeFlags, _: Location| {});
        got.push(res.map(|v| v.to_string()).map_err(|e| e.to_string()));
    }
    assert_eq!(
        got,
        [
            Ok("[1]".to_string()),
            Err("syntax error at line 1".to_string()),
            Ok(r#"{"a": [true]}"#.to_string())
        ]
    );
}

#[test]
fn test_literals() {
    let mut got: Vec<_> = LITERALS.iter().map(|t| t.id()).collect();
    got.sort();
    assert_eq!(
        got,
        [
            "CHAR_A",
            "FALSE",
            "JSONNUMBER",
            "JSONSTRING",
            "KW_NULL",
            "LBRACE",
            "LBRACK",
            "TRUE"
        ]
    );
    assert!(!LITERALS.contains(&Token::CHAR_B));
}

#[test]
fn test_node_type_names() {
    assert_eq!(NodeType::JSONText.to_string(), "JSONText");
    assert_eq!(NodeType::NonExistingType.as_str(), "NonExistingType");
    assert_eq!(
        NodeType::from_u16(NodeType::JSONArray as u16),
        NodeType::JSONArray
    );
    assert_eq!(NodeType::from_u16(1000), NodeType::NoType);
}
