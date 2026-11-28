package ast_test

import (
	"context"
	"testing"

	"github.com/inspirer/textmapper/parsers/rust"
	"github.com/inspirer/textmapper/parsers/rust/ast"
	"github.com/inspirer/textmapper/parsers/rust/selector"
)

func parse(t *testing.T, src string, edition rust.Edition) *ast.Tree {
	t.Helper()
	tree, err := ast.ParseEdition(context.Background(), "test.rs", src, edition, rust.StopOnFirstError)
	if err != nil {
		t.Fatalf("ParseEdition(%q) failed: %v", src, err)
	}
	return tree
}

func TestTypedTree(t *testing.T) {
	src := `fn f(x: Option<u8>) -> u8 { g(); if let Some(y) = x && y > 0 { y } else { 0 } }`
	tree := parse(t, src, rust.Edition2024)
	file := ast.ToRustNode(tree.Root()).(*ast.SourceFile)
	fn := ast.ToRustNode(file.Child(selector.Fn)).(*ast.Fn)
	if got := fn.Name().Text(); got != "f" {
		t.Errorf("Name() = %q, want f", got)
	}
	body, ok := fn.Body()
	if !ok {
		t.Fatal("Body() is missing")
	}
	list := body.StmtList()
	if got := len(list.Stmt()); got != 1 {
		t.Errorf("len(Stmt()) = %d, want 1", got)
	}
	tail, ok := list.TailExpr()
	if !ok {
		t.Fatal("TailExpr() is missing")
	}
	ifExpr := tail.(*ast.IfExpr)
	cond := ifExpr.Condition().(*ast.BinExpr)
	if got := cond.Lhs().RustNode().Text(); got != "let Some(y) = x" {
		t.Errorf("Lhs() = %q, want the let expression", got)
	}
	if got := cond.Rhs().RustNode().Text(); got != "y > 0" {
		t.Errorf("Rhs() = %q, want y > 0", got)
	}
	if els, ok := ifExpr.ElseBranch(); !ok || els.RustNode().Text() != "{ 0 }" {
		t.Errorf("ElseBranch() = %v, want { 0 }", els)
	}
}

func TestParseEdition(t *testing.T) {
	src := `fn f(dyn: u8) -> Box<dyn Tr> { let async = dyn; }`
	tree := parse(t, src, rust.Edition2015)
	var types []rust.NodeType
	for _, n := range tree.Root().Child(selector.Fn).Children(selector.Any) {
		types = append(types, n.Type())
	}
	if len(types) != 4 || types[0] != rust.Name || types[3] != rust.BlockExpr {
		t.Errorf("children of Fn = %v, want Name ParamList RetType BlockExpr", types)
	}
	if _, err := ast.ParseEdition(context.Background(), "test.rs", src, rust.Edition2018, rust.StopOnFirstError); err == nil {
		t.Errorf("ParseEdition(%q) succeeded in 2018, where `dyn` and `async` are keywords", src)
	}
}

// TestNodes checks that every node of a tree converts to its typed form and lies inside its
// parent, after its previous sibling.
func TestNodes(t *testing.T) {
	src := `
		#![allow(x)]
		use a::{b, c as d};
		struct S<T: ?Sized>(T);
		impl<T> Tr for S<T> where T: Copy {
			fn m(&self, (a, b): (u8, u8)) -> impl Fn() + '_ { move || a + b }
		}
		fn main() {
			let v = [1, 2, 3];
			for x in &v[1..] { match x { 1 | 2 => {} n if *n > 2 => println!("{n}"), _ => {} } }
			'l: loop { break 'l; }
		}`
	tree := parse(t, src, rust.Edition2024)
	var walk func(n *ast.Node)
	walk = func(n *ast.Node) {
		ast.ToRustNode(n) // panics on unknown node types
		end := n.Offset()
		for _, c := range n.Children(selector.Any) {
			if c.Offset() < end || c.Endoffset() > n.Endoffset() {
				t.Errorf("%v at %d..%d is not inside %v at %d..%d after %d", c.Type(), c.Offset(), c.Endoffset(), n.Type(), n.Offset(), n.Endoffset(), end)
			}
			end = c.Endoffset()
			walk(c)
		}
	}
	walk(tree.Root())
}
