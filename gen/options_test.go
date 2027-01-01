package gen_test

import (
	"context"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"math/rand"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/inspirer/textmapper/gen"
	"github.com/inspirer/textmapper/util/diff"
)

// optionsGrammar contains everything that looks different with different options. The tests remove
// some of its lines. With Expr as the last argument, it needs recursiveLookaheads.
const optionsGrammar = `language s(%v);

%v

:: lexer

WS: /[ \t\r\n]+/ (space)
Comment: /#[^\n]*/ (space)
Id: /[a-z]+/
Num {%v}: /[0-9]+/
'(': /\(/
')': /\)/
'=': /=/
'=>': /=>/
';': /;/
error:
invalid_token:

:: parser

%%input File, Number no-eoi;

%%inject Comment -> Comment;
%%inject invalid_token -> InvalidToken;
%%inject Id -> Id;

File -> File: Stmt+ ;

Stmt -> Stmt:
    Expr ';'
  | '=' Expr ';' Trailing
  | error ';' -> Problem
;

Trailing -> Trailing: '=' Semicolon? ;
Semicolon: ';' ';' ;

Number {%[3]v} -> Number: Num ;

Expr -> Expr:
    Id
  | Number
  | (?= StartOfArrow) '(' Params ')' '=>' Expr
  | (?= !StartOfArrow) '(' Expr ')'
;

Params: Id | Params '=' %[4]v ;

StartOfArrow: '(' Params ')' '=>' ;
`

// TestGoOptions checks that the generated Go code compiles for all kinds of options.
func TestGoOptions(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	std := importer.ForCompiler(token.NewFileSet(), "source", nil)
	for range 200 {
		opts := []string{`package = "example.com/s"`}
		for _, opt := range []string{
			"eventBased = true", "tokenStream = true", "tokenLine = false", "tokenLineOffset = true", "tokenColumn = true",
			"cancellable = true", "cancellableFetch = true", "recursiveLookaheads = true", "fixWhitespace = true",
			"optimizeTables = true", "defaultReduce = true", "debugParser = true", "genSelector = true", "scanBytes = true",
		} {
			if r.Intn(2) == 0 {
				opts = append(opts, opt)
			}
		}
		value := "Id"
		if slices.Contains(opts, "recursiveLookaheads = true") {
			value = "Expr"
		}
		var removed []string
		grammar := fmt.Sprintf(optionsGrammar, "go", strings.Join(opts, "\n"), "int", value)
		for _, line := range []string{"%inject Comment", "%inject invalid_token", "%inject Id", "  | error", " {int}"} {
			if r.Intn(3) == 0 {
				grammar = regexp.MustCompile(`(?m)`+regexp.QuoteMeta(line)+`(\b.*\n)?`).ReplaceAllString(grammar, "")
				removed = append(removed, line)
			}
		}
		if err := checkGo(generateAll(t, grammar), std); err != nil {
			t.Errorf("%v\nwithout %q: %v", strings.Join(opts, "\n"), removed, err)
		}
	}
}

// goPackages contains the parsed files of every generated package.
type goPackages struct {
	files map[string][]*ast.File
	ready map[string]*types.Package
	std   types.Importer
	fset  *token.FileSet
}

func (p *goPackages) Import(name string) (*types.Package, error) {
	if ret, ok := p.ready[name]; ok {
		return ret, nil
	}
	files, ok := p.files[name]
	if !ok {
		return p.std.Import(name)
	}
	config := types.Config{Importer: p}
	ret, err := config.Check(name, p.fset, files, nil)
	p.ready[name] = ret
	return ret, err
}

// checkGo returns an error if the generated files do not compile.
func checkGo(content map[string]string, std types.Importer) error {
	p := &goPackages{
		files: make(map[string][]*ast.File),
		ready: make(map[string]*types.Package),
		std:   std,
		fset:  token.NewFileSet(),
	}
	for name, content := range content {
		file, err := parser.ParseFile(p.fset, name, content, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		pkg := path.Join("example.com/s", path.Dir(name))
		p.files[pkg] = append(p.files[pkg], file)
	}
	for name := range p.files {
		if _, err := p.Import(name); err != nil {
			return err
		}
	}
	return nil
}

// TestNoEvents checks that parsers that do not report any nodes do not need the types of these nodes.
func TestNoEvents(t *testing.T) {
	inject := regexp.MustCompile(`(?m)^%inject .*\n`)
	for _, tc := range []struct{ lang, opts, typ string }{
		{"go", `package = "example.com/s"`, "int"},
		{"go", "package = \"example.com/s\"\ntokenStream = true", "int"},
		{"ts", "", "number"},
		{"ts", "tokenStream = true", "number"},
		{"rust", "", "i32"},
		{"rust", "tokenStream = true", "i32"},
		{"cc", "", "int"},
	} {
		grammar := fmt.Sprintf(optionsGrammar, tc.lang, tc.opts, tc.typ, "Id")
		grammar = strings.ReplaceAll(grammar, "  | error ';' -> Problem\n", "")
		files := generateAll(t, grammar)
		for name, content := range files {
			if match := regexp.MustCompile(`.*([Ll]istener|Node(Type|Flags)).*`).FindString(content); match != "" {
				t.Errorf("%v, %v: %v refers to nodes: %v", tc.lang, tc.opts, name, match)
			}
		}
		if _, ok := files["common.ts"]; !ok && tc.lang == "ts" {
			t.Errorf("%v: there is no common.ts", tc.opts)
		}

		// There are no nodes for injected tokens either.
		for name, want := range generateAll(t, inject.ReplaceAllString(grammar, "")) {
			if diff := diff.LineDiff(want, files[name]); diff != "" {
				t.Errorf("%v, %v: %%inject affects %v:\n%v", tc.lang, tc.opts, name, diff)
			}
		}
	}
}

// generateAll returns all files generated for a grammar.
func generateAll(t *testing.T, grammar string) map[string]string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.tm")
	if err := os.WriteFile(path, []byte(grammar), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &mapWriter{content: make(map[string]string)}
	if _, err := gen.GenerateFile(context.Background(), path, w, gen.Options{}); err != nil {
		t.Fatal(err)
	}
	return w.content
}
