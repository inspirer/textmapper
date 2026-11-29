// Dump prints the syntax trees that parsers/rust builds for Rust files. src/bin/dump.rs does the
// same with the parser generated from testing/rust/rust/rust.tm; the outputs must be identical.
//
//	go run ./testing/rust/rust/dump [--edition 2015|2018|2021|2024] [--hash] FILE...
//	go run ./testing/rust/rust/dump [--hash] --list LIST
//
// A list has one file per line, preceded by its edition ("2021 path/to/file.rs"). The parser
// recovers from syntax errors. For each file, the output has a header line, the nodes as an
// indented tree with their byte ranges and the start of their text, the syntax errors, and the
// result of parsing. With --hash, it has one line per file instead: the 64-bit FNV-1a hash of the
// full output for the file, and the file name.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/inspirer/textmapper/parsers/rust"
)

var (
	editionFlag = flag.Int("edition", 2024, "edition of the files given on the command line")
	listFlag    = flag.String("list", "", "file with lines of the form \"EDITION PATH\"")
	hashFlag    = flag.Bool("hash", false, "print a hash of the output for each file")
)

type node struct {
	t          rust.NodeType
	start, end int
	index      int
}

type input struct {
	path    string
	edition int
}

func main() {
	flag.Parse()
	var inputs []input
	for _, path := range flag.Args() {
		inputs = append(inputs, input{path, *editionFlag})
	}
	if *listFlag != "" {
		list, err := readList(*listFlag)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		inputs = append(inputs, list...)
	}
	if len(inputs) == 0 {
		fmt.Fprintln(os.Stderr, "usage: dump [--edition N] [--hash] (FILE... | --list LIST)")
		os.Exit(2)
	}

	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	var s rust.TokenStream
	var p rust.Parser
	for _, in := range inputs {
		data, err := os.ReadFile(in.path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		text := dump(&s, &p, in, string(data))
		if *hashFlag {
			h := fnv.New64a()
			h.Write([]byte(text))
			fmt.Fprintf(out, "%016x %s\n", h.Sum64(), in.path)
		} else {
			out.WriteString(text)
		}
	}
}

func readList(path string) ([]input, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ret []input
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		edition, path, ok := strings.Cut(line, " ")
		year, err := strconv.Atoi(edition)
		if !ok || err != nil {
			return nil, fmt.Errorf("%s: bad line %q", path, line)
		}
		ret = append(ret, input{path, year})
	}
	return ret, nil
}

func dump(s *rust.TokenStream, p *rust.Parser, in input, src string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "== %s (%d)\n", in.path, in.edition)
	if !utf8.ValidString(src) {
		b.WriteString("invalid UTF-8\n")
		return b.String()
	}

	var nodes []node
	var errors []rust.SyntaxError
	listener := func(t rust.NodeType, start, end int) {
		nodes = append(nodes, node{t, start, end, len(nodes)})
	}
	s.Init(src, listener)
	switch in.edition {
	case 2015:
		s.SetEdition(rust.Edition2015)
	case 2018:
		s.SetEdition(rust.Edition2018)
	case 2021:
		s.SetEdition(rust.Edition2021)
	default:
		s.SetEdition(rust.Edition2024)
	}
	p.Init(func(err rust.SyntaxError) bool {
		errors = append(errors, err)
		return true
	}, listener)
	err := p.Parse(context.Background(), s)

	// Nodes come in post-order. Sort them by start offset, enclosing nodes first.
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].start != nodes[j].start {
			return nodes[i].start < nodes[j].start
		}
		if nodes[i].end != nodes[j].end {
			return nodes[i].end > nodes[j].end
		}
		return nodes[i].index > nodes[j].index
	})
	var ends []int // end offsets of the enclosing nodes
	for _, n := range nodes {
		for len(ends) > 0 && ends[len(ends)-1] <= n.start && !(ends[len(ends)-1] == n.start && n.start == n.end) {
			ends = ends[:len(ends)-1]
		}
		fmt.Fprintf(&b, "%s%v %d..%d %s\n", strings.Repeat("  ", len(ends)), n.t, n.start, n.end, snippet(src[n.start:n.end]))
		ends = append(ends, n.end)
	}
	for _, e := range errors {
		fmt.Fprintf(&b, "syntax error: line %d %d..%d\n", e.Line, e.Offset, e.Endoffset)
	}
	if se, ok := err.(rust.SyntaxError); ok {
		fmt.Fprintf(&b, "result: syntax error: line %d %d..%d\n", se.Line, se.Offset, se.Endoffset)
	} else if err != nil {
		fmt.Fprintf(&b, "result: %v\n", err)
	} else {
		b.WriteString("result: ok\n")
	}
	return b.String()
}

// snippet returns the first 40 bytes of s (cut at a character boundary) as a quoted string, with
// "..." after it if s is longer.
func snippet(s string) string {
	cut := min(len(s), 40)
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut--
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s[:cut] {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\x%02x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	if cut < len(s) {
		b.WriteString("...")
	}
	return b.String()
}
