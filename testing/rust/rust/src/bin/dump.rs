//! Prints the syntax trees that this parser builds for Rust files. testing/rust/rust/dump does the
//! same with parsers/rust (in Go); the outputs must be identical.
//!
//! ```text
//! cargo run --release --bin dump -- [--edition 2015|2018|2021|2024] [--hash] FILE...
//! cargo run --release --bin dump -- [--hash] --list LIST
//! ```
//!
//! A list has one file per line, preceded by its edition ("2021 path/to/file.rs"). The parser
//! recovers from syntax errors. For each file, the output has a header line, the nodes as an
//! indented tree with their byte ranges and the start of their text, the syntax errors, and the
//! result of parsing. With --hash, it has one line per file instead: the 64-bit FNV-1a hash of the
//! full output for the file, and the file name.

use std::fmt::Write as _;
use std::io::Write as _;
use std::process::exit;

use rust::{Edition, Listener, Location, NodeType, Parser, SyntaxError, TokenStream};

struct Input {
    path: String,
    edition: u32,
}

/// Collects the nodes and syntax errors reported by the parser.
#[derive(Default)]
struct Collector {
    nodes: Vec<(NodeType, Location, usize)>,
    errors: Vec<SyntaxError>,
}

impl Listener for Collector {
    fn node(&mut self, t: NodeType, loc: Location) {
        let index = self.nodes.len();
        self.nodes.push((t, loc, index));
    }

    fn syntax_error(&mut self, err: &SyntaxError) -> bool {
        self.errors.push(*err);
        true
    }
}

fn main() {
    let mut edition = 2024;
    let mut hash = false;
    let mut inputs = Vec::new();
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        match arg.as_str() {
            "--edition" => {
                edition = args
                    .next()
                    .and_then(|e| e.parse().ok())
                    .unwrap_or_else(|| usage())
            }
            "--hash" => hash = true,
            "--list" => inputs.extend(read_list(&args.next().unwrap_or_else(|| usage()))),
            _ if arg.starts_with("--") => usage(),
            _ => inputs.push(Input { path: arg, edition }),
        }
    }
    if inputs.is_empty() {
        usage();
    }

    let stdout = std::io::stdout();
    let mut out = std::io::BufWriter::new(stdout.lock());
    let mut parser = Parser::new();
    let mut collector = Collector::default();
    for input in &inputs {
        let data = std::fs::read(&input.path).unwrap_or_else(|err| {
            eprintln!("{}: {err}", input.path);
            exit(1);
        });
        let text = dump(&mut parser, &mut collector, input, &data);
        if hash {
            writeln!(out, "{:016x} {}", fnv1a(text.as_bytes()), input.path).unwrap();
        } else {
            out.write_all(text.as_bytes()).unwrap();
        }
    }
}

fn usage() -> ! {
    eprintln!("usage: dump [--edition N] [--hash] (FILE... | --list LIST)");
    exit(2);
}

fn read_list(path: &str) -> Vec<Input> {
    let data = std::fs::read_to_string(path).unwrap_or_else(|err| {
        eprintln!("{path}: {err}");
        exit(1);
    });
    let mut ret = Vec::new();
    for line in data.lines().map(str::trim).filter(|l| !l.is_empty()) {
        let parsed = line
            .split_once(' ')
            .and_then(|(e, p)| Some((e.parse().ok()?, p)));
        let Some((edition, path)) = parsed else {
            eprintln!("{path}: bad line {line:?}");
            exit(1);
        };
        ret.push(Input {
            path: path.to_string(),
            edition,
        });
    }
    ret
}

fn dump(parser: &mut Parser, collector: &mut Collector, input: &Input, data: &[u8]) -> String {
    let mut b = String::new();
    writeln!(b, "== {} ({})", input.path, input.edition).unwrap();
    let Ok(src) = std::str::from_utf8(data) else {
        b.push_str("invalid UTF-8\n");
        return b;
    };

    collector.nodes.clear();
    collector.errors.clear();
    let mut stream = TokenStream::new(src);
    stream.set_edition(Edition::from_year(input.edition).unwrap_or_default());
    let res = parser.parse(&mut stream, collector);

    // Nodes come in post-order. Sort them by start offset, enclosing nodes first.
    let nodes = &mut collector.nodes;
    nodes.sort_by(|a, b| {
        a.1.begin
            .cmp(&b.1.begin)
            .then(b.1.end.cmp(&a.1.end))
            .then(b.2.cmp(&a.2))
    });
    let mut ends: Vec<usize> = Vec::new(); // end offsets of the enclosing nodes
    for &(t, loc, _) in nodes.iter() {
        while let Some(&end) = ends.last() {
            if end <= loc.begin && !(end == loc.begin && loc.begin == loc.end) {
                ends.pop();
            } else {
                break;
            }
        }
        for _ in 0..ends.len() {
            b.push_str("  ");
        }
        write!(b, "{t} {}..{} ", loc.begin, loc.end).unwrap();
        snippet(&src[loc.begin..loc.end], &mut b);
        b.push('\n');
        ends.push(loc.end);
    }
    for e in &collector.errors {
        writeln!(
            b,
            "syntax error: line {} {}..{}",
            e.line, e.location.begin, e.location.end
        )
        .unwrap();
    }
    match res {
        Ok(()) => b.push_str("result: ok\n"),
        Err(e) => writeln!(
            b,
            "result: syntax error: line {} {}..{}",
            e.line, e.location.begin, e.location.end
        )
        .unwrap(),
    }
    b
}

/// Appends the first 40 bytes of s (cut at a character boundary) as a quoted string, with "..."
/// after it if s is longer.
fn snippet(s: &str, b: &mut String) {
    let mut cut = s.len().min(40);
    while !s.is_char_boundary(cut) {
        cut -= 1;
    }
    b.push('"');
    for c in s[..cut].chars() {
        match c {
            '\\' => b.push_str("\\\\"),
            '"' => b.push_str("\\\""),
            '\n' => b.push_str("\\n"),
            '\r' => b.push_str("\\r"),
            '\t' => b.push_str("\\t"),
            c if (c as u32) < 0x20 || c as u32 == 0x7f => write!(b, "\\x{:02x}", c as u32).unwrap(),
            c => b.push(c),
        }
    }
    b.push('"');
    if cut < s.len() {
        b.push_str("...");
    }
}

/// Returns the 64-bit FNV-1a hash of data.
fn fnv1a(data: &[u8]) -> u64 {
    let mut h: u64 = 0xcbf29ce484222325;
    for &c in data {
        h ^= c as u64;
        h = h.wrapping_mul(0x100000001b3);
    }
    h
}
