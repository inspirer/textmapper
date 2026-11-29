//! Measures the lexer and the parser on a corpus of Rust files, like BenchmarkCorpus in
//! parsers/rust (TM_RUST_CORPUS).
//!
//! ```text
//! cargo run --release --bin bench -- [--runs N] DIR...
//! ```
//!
//! All .rs files under the directories are loaded into memory. Each file is parsed with the
//! newest edition that accepts it; files that no edition accepts are left out, so that error
//! recovery does not skew the results. The lexer and the parser go over the corpus N times
//! (5 by default), and the best and median throughputs are reported, together with the number
//! of heap allocations per parsed file after the first run.

use std::alloc::{GlobalAlloc, Layout, System};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{Duration, Instant};

use rust::{Edition, Lexer, Location, NodeType, Parser, Token, TokenStream};

/// Counts heap allocations.
struct CountingAlloc;

static ALLOCATIONS: AtomicU64 = AtomicU64::new(0);

unsafe impl GlobalAlloc for CountingAlloc {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        ALLOCATIONS.fetch_add(1, Ordering::Relaxed);
        unsafe { System.alloc(layout) }
    }

    unsafe fn dealloc(&self, ptr: *mut u8, layout: Layout) {
        unsafe { System.dealloc(ptr, layout) }
    }

    unsafe fn realloc(&self, ptr: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        ALLOCATIONS.fetch_add(1, Ordering::Relaxed);
        unsafe { System.realloc(ptr, layout, new_size) }
    }
}

#[global_allocator]
static GLOBAL: CountingAlloc = CountingAlloc;

struct File {
    name: PathBuf,
    content: String,
    edition: Edition,
}

fn main() {
    let mut runs = 5;
    let mut dirs = Vec::new();
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        if arg == "--runs" {
            runs = args
                .next()
                .and_then(|n| n.parse().ok())
                .expect("--runs needs a number");
        } else {
            dirs.push(PathBuf::from(arg));
        }
    }
    if dirs.is_empty() {
        eprintln!("usage: bench [--runs N] DIR...");
        std::process::exit(2);
    }

    let mut files = Vec::new();
    for dir in &dirs {
        load(dir, dir, &mut files);
    }
    files.sort_by(|a, b| a.name.cmp(&b.name));
    let (files, skipped) = filter(files);
    let total: usize = files.iter().map(|f| f.content.len()).sum();
    println!(
        "corpus: {} files, {:.1} MB; skipped {} files with syntax errors",
        files.len(),
        total as f64 / (1 << 20) as f64,
        skipped
    );

    let mut lexer_times = Vec::new();
    let mut parser_times = Vec::new();
    let mut lexer = Lexer::new("");
    let mut stream = TokenStream::default();
    let mut parser = Parser::new();
    let mut nodes = 0u64;
    let mut allocations = 0;
    for run in 0..runs {
        let start = Instant::now();
        for f in &files {
            lexer.init(&f.content);
            lexer.edition = f.edition;
            while lexer.next() != Token::EOI {}
        }
        lexer_times.push(start.elapsed());

        let before = ALLOCATIONS.load(Ordering::Relaxed);
        let start = Instant::now();
        for f in &files {
            stream.init(&f.content);
            stream.set_edition(f.edition);
            let res = parser.parse(&mut stream, &mut |_: NodeType, _: Location| nodes += 1);
            if let Err(err) = res {
                panic!("{}: {err}", f.name.display());
            }
        }
        parser_times.push(start.elapsed());
        if run > 0 {
            allocations += ALLOCATIONS.load(Ordering::Relaxed) - before;
        }
    }
    report("lexer", &mut lexer_times, total);
    report("parser", &mut parser_times, total);
    println!(
        "{} nodes per run, {:.3} allocations per parsed file after the first run",
        nodes / runs as u64,
        allocations as f64 / (files.len() * (runs - 1).max(1)) as f64
    );
}

fn report(name: &str, times: &mut [Duration], bytes: usize) {
    times.sort();
    let mbs = |d: Duration| bytes as f64 / (1 << 20) as f64 / d.as_secs_f64();
    println!(
        "{name}: {:.1} MB/s best, {:.1} MB/s median ({:.0} ms median per run)",
        mbs(times[0]),
        mbs(times[times.len() / 2]),
        times[times.len() / 2].as_secs_f64() * 1000.0
    );
}

/// Loads all .rs files under dir, skipping .git and target directories below the root.
fn load(root: &Path, dir: &Path, files: &mut Vec<File>) {
    let Ok(entries) = std::fs::read_dir(dir) else {
        return;
    };
    for entry in entries.flatten() {
        let path = entry.path();
        let Ok(kind) = entry.file_type() else {
            continue;
        };
        if kind.is_dir() {
            let name = entry.file_name();
            if (name == ".git" || name == "target") && path != root {
                continue;
            }
            load(root, &path, files);
        } else if path.extension().is_some_and(|e| e == "rs")
            && let Ok(content) = std::fs::read_to_string(&path)
        {
            files.push(File {
                name: path,
                content,
                edition: Edition::Edition2024,
            });
        }
    }
}

/// Assigns each file the newest edition that parses it without errors, and drops the files that
/// no edition parses.
fn filter(files: Vec<File>) -> (Vec<File>, usize) {
    let mut parser = Parser::new();
    let mut ok = Vec::new();
    let mut skipped = 0;
    let editions = [
        Edition::Edition2024,
        Edition::Edition2021,
        Edition::Edition2018,
        Edition::Edition2015,
    ];
    for mut f in files {
        let edition = editions.into_iter().find(|&e| {
            let mut stream = TokenStream::new(&f.content);
            stream.set_edition(e);
            parser
                .parse(&mut stream, &mut |_: NodeType, _: Location| {})
                .is_ok()
        });
        match edition {
            Some(e) => {
                f.edition = e;
                ok.push(f);
            }
            None => skipped += 1,
        }
    }
    (ok, skipped)
}
