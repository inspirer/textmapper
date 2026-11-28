package rust_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/parsers/rust"
	"github.com/inspirer/textmapper/parsers/rust/token"
)

// TM_RUST_CORPUS points to one or more directories (comma-separated) with Rust sources. When
// set, BenchmarkCorpus loads all .rs files into memory and measures the lexer and the parser on
// them. Each file is parsed with the newest edition that accepts it; files that no edition
// accepts are reported and left out, so that error recovery does not skew the results.
//
// Example:
//
//	TM_RUST_CORPUS=~/.cargo/registry/src go test -run '^$' -bench Corpus ./parsers/rust
const corpusEnv = "TM_RUST_CORPUS"

type corpusFile struct {
	name    string
	content string
	edition rust.Edition
}

func loadCorpus(tb testing.TB) []corpusFile {
	dirs := os.Getenv(corpusEnv)
	if dirs == "" {
		tb.Skipf("%s is not set", corpusEnv)
	}
	var ret []corpusFile
	for dir := range strings.SplitSeq(dirs, ",") {
		dir = strings.TrimSpace(dir)
		if strings.HasPrefix(dir, "~/") {
			home, _ := os.UserHomeDir()
			dir = filepath.Join(home, dir[2:])
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if (d.Name() == ".git" || d.Name() == "target") && path != dir {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".rs" {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			ret = append(ret, corpusFile{name: path, content: string(data)})
			return nil
		})
		if err != nil {
			tb.Fatalf("cannot read corpus %q: %v", dir, err)
		}
	}
	if len(ret) == 0 {
		tb.Skipf("no .rs files found in %s", dirs)
	}
	sort.Slice(ret, func(i, j int) bool { return ret[i].name < ret[j].name })
	return ret
}

// filterCorpus assigns each file the newest edition that parses it without errors and drops the
// files that no edition parses.
func filterCorpus(tb testing.TB, files []corpusFile) (ok []corpusFile, total int64) {
	var s rust.TokenStream
	var p rust.Parser
	listener := func(rust.NodeType, int, int) {}
	ctx := context.Background()
	p.Init(rust.StopOnFirstError, listener)
	editions := []rust.Edition{rust.Edition2024, rust.Edition2021, rust.Edition2018, rust.Edition2015}
	var failed int
	for _, f := range files {
		parsed := false
		for _, edition := range editions {
			s.Init(f.content, listener)
			s.SetEdition(edition)
			if p.Parse(ctx, &s) == nil {
				f.edition = edition
				parsed = true
				break
			}
		}
		if !parsed {
			failed++
			if testing.Verbose() {
				tb.Logf("skipping %s: syntax errors in every edition", f.name)
			}
			continue
		}
		ok = append(ok, f)
		total += int64(len(f.content))
	}
	tb.Logf("corpus: %d files, %.1f MB; skipped %d files with syntax errors",
		len(ok), float64(total)/(1<<20), failed)
	return ok, total
}

func TestCorpus(t *testing.T) {
	ok, _ := filterCorpus(t, loadCorpus(t))
	if len(ok) == 0 {
		t.Fatalf("no file in the corpus can be parsed without errors")
	}
}

func BenchmarkCorpus(b *testing.B) {
	files, total := filterCorpus(b, loadCorpus(b))

	b.Run("lexer", func(b *testing.B) {
		var l rust.Lexer
		b.SetBytes(total)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for _, f := range files {
				l.Init(f.content)
				l.Edition = f.edition
				for tok := l.Next(); tok != token.EOI; tok = l.Next() {
				}
			}
		}
	})

	b.Run("parser", func(b *testing.B) {
		var s rust.TokenStream
		var p rust.Parser
		listener := func(rust.NodeType, int, int) {}
		ctx := context.Background()
		p.Init(rust.StopOnFirstError, listener)
		b.SetBytes(total)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for _, f := range files {
				s.Init(f.content, listener)
				s.SetEdition(f.edition)
				if err := p.Parse(ctx, &s); err != nil {
					b.Fatalf("%s: %v", f.name, err)
				}
			}
		}
	})
}
