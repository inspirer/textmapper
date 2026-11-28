package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/inspirer/textmapper/parsers/js"
	"github.com/inspirer/textmapper/parsers/rust"
	"github.com/inspirer/textmapper/parsers/tm"
)

var supportedExts = map[string]bool{
	"tm":  true,
	"js":  true,
	"jsx": true,
	"ts":  true,
	"rs":  true,
}

type file struct {
	name    string
	content string
}

func (f file) ext() string {
	ext := filepath.Ext(f.name)
	if strings.HasPrefix(ext, ".") {
		ext = ext[1:]
	}
	return ext
}

func parseJS(ctx context.Context, f file, dialect js.Dialect) string {
	listener := func(nt js.NodeType, offset, endoffset int) {}
	s := new(js.TokenStream)
	p := new(js.Parser)
	s.Init(f.content, listener)
	s.SetDialect(dialect)
	result := "ok"
	errHandler := func(se js.SyntaxError) bool { return false }
	p.Init(errHandler, listener)
	if err := p.ParseModule(ctx, s); err != nil {
		result = "parse_err"
		var suffix string
		if err, ok := err.(js.SyntaxError); ok {
			suffix = fmt.Sprintf(" on `%v`", f.content[err.Offset:err.Endoffset])
		}
		fmt.Printf("%v: %v%v\n", f.name, err, suffix)
	}
	return result
}

func parseTM(ctx context.Context, f file) string {
	listener := func(nt tm.NodeType, offset, endoffset int) {}
	s := new(tm.TokenStream)
	p := new(tm.Parser)
	s.Init(f.content, listener)
	result := "ok"
	p.Init(tm.StopOnFirstError, listener)
	if err := p.ParseFile(ctx, s); err != nil {
		result = "parse_err"
		var suffix string
		if err, ok := err.(tm.SyntaxError); ok {
			suffix = fmt.Sprintf(" on `%v`", f.content[err.Offset:err.Endoffset])
		}
		fmt.Printf("%v: %v%v\n", f.name, err, suffix)
	}
	return result
}

// parseRust parses a Rust file using the edition of the closest Cargo manifest.
func parseRust(ctx context.Context, f file) string {
	listener := func(nt rust.NodeType, offset, endoffset int) {}
	s := new(rust.TokenStream)
	p := new(rust.Parser)
	s.Init(f.content, listener)
	s.SetEdition(rustEdition(filepath.Dir(f.name)))
	p.Init(rust.StopOnFirstError, listener)
	if err := p.Parse(ctx, s); err != nil {
		var suffix string
		if err, ok := err.(rust.SyntaxError); ok {
			line := 1 + strings.Count(f.content[:err.Offset], "\n")
			suffix = fmt.Sprintf(":%v: syntax error on `%v`", line, f.content[err.Offset:err.Endoffset])
		}
		fmt.Printf("%v%v\n", f.name, suffix)
		return "parse_err"
	}
	return "ok"
}

var (
	sectionRE          = regexp.MustCompile(`^\[\s*([^\]]*?)\s*\]`)
	editionRE          = regexp.MustCompile(`^edition\s*=\s*["'](\d{4})["']`)
	inheritedEditionRE = regexp.MustCompile(`^edition(\.workspace\s*=\s*true|\s*=\s*\{\s*workspace\s*=\s*true)`)
	manifestEditions   = map[string]rust.Edition{} // by absolute directory
)

// rustEdition returns the edition of the package that contains dir, declared in the closest
// Cargo.toml or inherited from its workspace. Packages that declare none use the 2015 edition.
func rustEdition(dir string) rust.Edition {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if e, ok := manifestEditions[dir]; ok {
		return e
	}
	e := rust.Edition2015
	if data, err := os.ReadFile(filepath.Join(dir, "Cargo.toml")); err == nil {
		switch v := manifestEdition(string(data), "package"); v {
		case "workspace":
			e = workspaceEdition(filepath.Dir(dir))
		case "":
		default:
			e = parseEdition(v)
		}
	} else if parent := filepath.Dir(dir); parent != dir {
		e = rustEdition(parent)
	}
	manifestEditions[dir] = e
	return e
}

// workspaceEdition returns the edition that the closest workspace above dir declares for its
// packages.
func workspaceEdition(dir string) rust.Edition {
	for {
		if data, err := os.ReadFile(filepath.Join(dir, "Cargo.toml")); err == nil {
			if v := manifestEdition(string(data), "workspace.package"); v != "" && v != "workspace" {
				return parseEdition(v)
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return rust.Edition2015
		}
		dir = parent
	}
}

// manifestEdition returns the edition in a section of a Cargo manifest: a year, "workspace" if
// the edition is inherited from the workspace, or "" if the section declares none.
func manifestEdition(manifest, section string) string {
	var current string
	for _, line := range strings.Split(manifest, "\n") {
		line = strings.TrimSpace(line)
		if m := sectionRE.FindStringSubmatch(line); m != nil {
			current = m[1]
			continue
		}
		if current != section {
			continue
		}
		if m := editionRE.FindStringSubmatch(line); m != nil {
			return m[1]
		}
		if inheritedEditionRE.MatchString(line) {
			return "workspace"
		}
	}
	return ""
}

func parseEdition(s string) rust.Edition {
	switch s {
	case "2015":
		return rust.Edition2015
	case "2018":
		return rust.Edition2018
	case "2021":
		return rust.Edition2021
	}
	return rust.Edition2024
}

func (f file) tryParse(ctx context.Context) string {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("%v: recovered: %v\n", f.name, r)
		}
	}()

	switch f.ext() {
	case "js", "jsx":
		return parseJS(ctx, f, js.Javascript)
	case "ts":
		return parseJS(ctx, f, js.Typescript)
	case "tsx":
		return parseJS(ctx, f, js.TypescriptJsx)
	case "tm":
		return parseTM(ctx, f)
	case "rs":
		return parseRust(ctx, f)
	}

	return "no_parser"
}

func preloadAll(root string) ([]file, error) {
	var ret []file
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			if info.Name() == ".git" || info.Name() == "target" {
				fmt.Printf("skipping %v\n", path)
				return filepath.SkipDir
			}
			return nil
		}

		if ext := strings.TrimPrefix(filepath.Ext(path), "."); !supportedExts[ext] {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !utf8.Valid(data) {
			fmt.Printf("skipping a non-utf8 file: %v\n", path)
			return nil
		}
		ret = append(ret, file{path, string(data)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ret, nil
}

func main() {
	ctx := context.Background()
	files, err := preloadAll(os.Args[1])
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Printf("loaded %v files\n", len(files))

	results := map[string]int{}
	for _, f := range files {
		outcome := f.tryParse(ctx)
		results[outcome+" ("+f.ext()+")"]++
	}

	var keys []string
	for k := range results {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	fmt.Println()
	for _, k := range keys {
		fmt.Printf("%10v %v\n", results[k], k)
	}
}
