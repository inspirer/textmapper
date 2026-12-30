package rust_test

import (
	"context"
	"testing"

	"github.com/inspirer/textmapper/parsers/parsertest"
	"github.com/inspirer/textmapper/parsers/rust"
)

// Inputs are parsed with the 2024 edition unless they start with "//@ edition:YYYY". All nodes
// of the tested type are marked with «», syntax errors with §.
var parseTests = []struct {
	nt     rust.NodeType
	inputs []string
}{
	{rust.SourceFile, []string{
		`«»`,
		`«fn main() {}»`,
		`«#![no_std]»`,
		`«#!/usr/bin/env run-cargo-script
fn main() {}»`,
		`«// Only a comment.»`,
		`«---
[package]
---
fn main() {}»`,
	}},
	{rust.Name, []string{
		`fn «f»(«x»: u8) -> u8 { let «y» = x; y }`,
		`struct «S»<«T»> { «a»: T }
enum «E» { «A», «B»(u8), «C» { «x»: u8 } }`,
		`fn «r#match»() {}`,
		`macro_rules! «m» {}
extern crate a as «b»;
use c as «d»;`,
	}},
	{rust.NameRef, []string{
		`use «a»::«b»::{«c», «self»};`,
		`fn f() { «x».«y».«z»(); «x».«0»; «crate»::«f»(); «super»::«g»(); «Self»::«h»(); }`,
		`fn f() { «S» { «a»: 1, «b», «0»: 2 }; }`,
	}},
	{rust.Lifetime, []string{
		`fn f<«'a», «'b»: «'a»>(x: &«'a» u8, y: &«'static» u8, z: &«'_» u8) {}`,
		`fn f() { «'outer»: loop { break «'outer»; } }`,
		`//@ edition:2021
fn f<«'r#a»>(x: &«'r#a» u8) {}`,

		// `'static` and `'_` are valid lifetimes; other reserved keywords are not.
		`fn f<«'static», «'_»>() {}`,
		`/*no expectations*/ type T = &§'fn u8;`,
		`/*no expectations*/ type T = &§'async u8;`,
		`/*no expectations*/ type T = &§'gen u8;`,
		`//@ edition:2015
type T = &«'async» u8;`,
		`//@ edition:2021
type T = &«'gen» u8;`,
	}},
	{rust.Fn, []string{
		`«fn f() {}»`,
		`«pub(crate) const async unsafe extern "C" fn f() {}»`,
		`trait T { «fn f(&self);» «fn g() {}» }`,
		`extern "C" { «safe fn f();» «unsafe fn g();» «k#safe fn h();» }`,
		`impl S { «default fn f() {}» «k#default fn g() {}» }`,

		// In front of a block, `async`, `unsafe` and `const` start a block expression.
		`«fn f() { «async fn g() {}» «unsafe fn h() {}» «const fn i() {}» async {}; unsafe {}; const {}; }»`,

		// `default` is a qualifier only in front of an item.
		`impl S { «default fn f() {}» «fn g() { default(); }» }`,

		// A function can omit its body anywhere; later passes decide where that is allowed.
		`«fn f();» «fn g() { «fn h();» }» impl S { «fn i();» } trait T { «fn j();» }`,

		// `default` combines with the other qualifiers.
		`impl T for S { «default async fn f() {}» «default unsafe fn g() {}» }`,

		// `default`, `final` and the other qualifiers combine in a fixed order.
		`impl T for Foo { «default async unsafe fn foo() {}» } trait Tr { «final fn f() {}» }`,

		// `default` applies to functions without bodies in traits.
		`trait X { «default fn f1();» «default fn f2() {}» }`,

		// `const` cannot immediately precede `safe`, unless `async` or `gen` intervenes.
		`«const async safe fn f() {}»`,
		`const safe §«fn f() {}»`,

		// Unforced `default` and `safe` do not start an item at statement start without a visibility.
		`«fn f() { «pub default fn g() {}» «pub safe fn h() {}» «k#default fn i() {}» «k#safe fn j() {}» «final safe fn k() {}» «async safe fn l() {}» }»`,
		`«fn f() { default §«fn g() {}» }»`,
		`«fn f() { safe §«fn g() {}» }»`,
		`/*no expectations*/ fn §k#union() {}`,
		`/*no expectations*/ fn §k#default() {}`,
		`/*no expectations*/ fn §k#pin() {}`,
		`/*no expectations*/ fn §k#reuse() {}`,
	}},
	{rust.ParamList, []string{
		`fn f«(x: u8, y: u8,)» {}`,
		`fn f«(&self, x: u8)» {}`,
		`fn f«()» { let c = «|x, y|» x; let d = «||» 1; let e = «|_: u8|» -> u8 { 0 }; }`,
		`type F = fn«(u8, ...)»;`,
		`extern "C" { fn printf«(f: *const u8, ...)»; }`,
	}},
	{rust.Param, []string{
		`fn f(«x: u8», «(a, b): (u8, u8)», «#[attr] mut y: u8») {}`,
		`fn f() { let c = |«x», «y: u8»| x; }`,
		`type F = fn(«u8», «name: u8»);`,
		`extern "C" { fn printf(«f: *const u8», «...»); }`,

		// A parameter of a function pointer type is a type unless a name and a colon precede it.
		`type Foo = fn(«Bar::Baz»); type Qux = fn(«baz: Bar::Baz»);`,

		// A C variadic parameter can be followed by more parameters; later passes reject this.
		`fn foo(«...», «(x, y): (i32, i32)») {} extern "C" { fn printf(«format: *const i8», «...», «_: u8») -> i32; }`,

		// A C variadic parameter can have a name.
		`extern "C" { fn printf(«f: *const u8», «args: ...»); } type F = fn(«_: u8», «...»);`,

		// Parameters take several attributes, also in front of `...`.
		`fn g1(«#[attr1] #[attr2] pat: Type») {} extern "C" { fn printf(«format: *const i8», «#[attr] ...») -> i32; }`,

		// Parameters of trait methods and impls take any pattern.
		`trait T { fn f1(«(a, b): (usize, usize)») {} fn f2(«S { a, b }: S») {} fn f3(«NewType(a): NewType») {} fn f4(«&&a: &&usize») {} }`,

		// A variadic parameter can be named with a pattern and followed by a comma.
		`extern "C" { fn a(«_: *mut u8», «...»,); fn b(«_: *mut u8», «_: ...»); fn c(«_: *mut u8», «#[cfg(never)] [w, t, f]: ...»,); }`,

		// Trailing commas are allowed in every list.
		`fn f<T,>(«_: T»,) {} impl Bar { fn g(self, «_: isize»,) {} fn h(self,) {} }`,

		// A named variadic parameter can precede others; later passes object.
		`fn f2_3(«_: ...», «x: isize») {} extern { fn e_f1(«...»); fn e_f2(«...», «x: isize»); }`,

		// Function pointer parameters accept `mut`, `&` and `&&` before a name or wildcard.
		`type F = fn(«mut x: u8», «&y: &u8», «&&z: &&u8», «&_: u8», «&&_: u8»);`,
	}},
	{rust.SelfParam, []string{
		`impl S { fn a(«self») {} fn b(«&self») {} fn c(«&mut self») {} fn d(«&'a self») {} fn e(«mut self») {} fn f(«self: Box<Self>») {} }`,

		// A self parameter is valid syntax in a free function, with attributes and a type.
		`fn f(«self») {} fn g(«&'a mut self») {} fn h(«mut self: u8») {} fn i(«#[attr] self») {}`,

		// Function pointer types accept `mut self` and typed `self` as their first parameter.
		`type A = fn(«mut self»); type B = fn(«self: u8», x: u8); type C = fn(«mut self: u8»);`,
		`/*no expectations*/ type D = fn(a: u8, mut §self);`,
		`/*no expectations*/ type E = fn(a: u8, self§: u8);`,
	}},
	{rust.RetType, []string{
		`fn f() «-> u8» { 0 }`,
		`type F = fn() «-> !»;`,
		`fn f() { let c = || «-> u8» { 0 }; }`,
		`fn f<F: Fn(u8) «-> u8»>() {}`,

		// A path in a return type extends as far as possible: `Fn() -> a::B` returns `a::B`.
		`type A = dyn Fn() «-> a::B»;
type B = dyn Fn() «-> &a::B»;
type C = dyn Fn() «-> <T>::A::B»;
type D = dyn Fn() «-> &dyn a::B»;
type E = dyn Fn() «-> &m!()»;`,

		// A return type that ends with generic arguments can close an outer list with `>>`.
		`fn foo() «-> Option<fn() «-> Option<bool>»>» { Some(|| Some(true)) }`,
	}},
	{rust.Abi, []string{
		`«extern "C"» fn f() {}
«extern» fn g() {}`,
		`unsafe «extern "C"» { }
«extern» { }`,
		`type F = «extern "system"» fn();`,
		`«extern r"C"» fn f() {}`,

		// ABI strings cannot carry a suffix.
		`/*no expectations*/ extern §"C"x fn f() {}`,
		`/*no expectations*/ extern §r"C"x fn f() {}`,
	}},
	{rust.Const, []string{
		`«const X: u8 = 1;»
«const _: () = ();»`,
		`trait T { «const C: u8;» «const D: u8 = 1;» }`,
		`impl S { «pub const C: u8 = 1;» }`,

		// A constant can omit its value, have generic parameters, or put a where clause after the value.
		`«const X: u8;» «const C<T>: u32 = 0 where T: Copy;» trait T { «const D: u8 where u8: Copy;» }`,
		`impl S { «const C<'a>: &'a () = &();» }`,

		// `default` and `final` apply to constants.
		`trait T { «default const f: u8 = 0;» «final const g: u8 = 1;» } impl T for Foo { «default const f: u8 = 0;» }`,
	}},
	{rust.Static, []string{
		`«static X: u8 = 1;»
«static mut Y: u8 = 1;»
«pub static Z: u8 = 1;»`,
		`unsafe extern "C" { «safe static A: u8;» «unsafe static B: u8;» «static C: u8;» }`,

		// A static can omit its value; unforced `safe` requires a visibility at statement start.
		`«static X: u8;» fn f() { «pub safe static Y: u8 = 1;» }`,
		`fn f() { safe §«static X: u8 = 1;» }`,
	}},
	{rust.TypeAlias, []string{
		`«type A = u8;»
«pub type P = u8;»
«type B<T> where T: Copy = Vec<T>;»`,
		`trait T { «type A;» «type B: Copy where Self: Sized;» «type C = u8;» }`,
		`impl T for S { «type A = u8;» }`,

		// Outside a trait, a type alias can still have bounds, which later passes reject.
		`«type A: Ord;» «type B: Ord = u8;» «type C<T>: Ord where T: Copy = u8;»`,
		`trait T { «default type T = Bar;» «final type U = u8;» } impl T for Foo { «default type T = Bar;» }`,
		`trait X { «default type D;» «default type C: Ord;» }`,
	}},
	{rust.Struct, []string{
		`«struct A;»
«struct B(u8, pub u8);»
«struct C { x: u8 }»
«struct D<T> where T: Copy { x: T }»
«struct E<T>(T) where T: Copy;»`,

		// `union` is a name everywhere but in front of an item name.
		`mod m { «pub struct union { pub union: u32 }» static union: union = union { union: 0 }; }`,
	}},
	{rust.RecordFieldList, []string{
		`struct C «{ x: u8, y: u8, }»`,
		`union U «{ a: u8 }»`,
		`enum E { V «{ x: u8 }» }`,
	}},
	{rust.RecordField, []string{
		`struct C { «pub x: u8», «#[attr] y: u8», «unsafe z: u8», «w: u8 = 0» }`,
	}},
	{rust.TupleFieldList, []string{
		`struct B«(u8, pub u8,)»;`,
		`enum E { V«(u8)» }`,
	}},
	{rust.TupleField, []string{
		`struct B(«u8», «pub(crate) u8», «#[attr] u8»);`,
	}},
	{rust.Enum, []string{
		`«enum E {}»`,
		`«pub enum E<T> where T: Copy { A(T), B }»`,

		// An item in a block can be followed by an empty statement.
		`fn f() { «enum E { A }»; struct S {}; }`,
	}},
	{rust.VariantList, []string{
		`enum E «{ A, B, }»`,
	}},
	{rust.Variant, []string{
		`enum E { «A», «B(u8)», «C { x: u8 }», «D = 1», «#[attr] E», «pub F» }`,
		`enum E { «_ = 1», «A», «_» }`,

		// Variants with fields can have discriminants too.
		`enum E { «X(i32) = 10», «Y { a: u8 } = 11» }`,
	}},
	{rust.Union, []string{
		`«union U { a: u8, b: u16 }»`,

		// `union` starts an item only in front of a name.
		`fn f() { «union U { a: u8 }» union::g(); let union = 1; }`,

		// `union` names a union, its lifetime and its field; `k#union` is a keyword only.
		`fn f() { «union union<'union> { union: &'union union<'union>, }» «k#union U { a: u8 }» }`,
	}},
	{rust.Trait, []string{
		`«trait T {}»`,
		`«pub unsafe auto trait T: Super where Self: Sized {}»`,
		`«k#auto trait U {}»`,
		`«const trait T {}»`,
		`«trait A = B + C where Self: D;»
«trait E = ;»`,
		`«impl(crate) trait T {}»`,

		// `auto` starts an item only in front of `trait`.
		`fn f() { «auto trait T {}» auto::g(); «unsafe trait U {}» }`,

		// A trait alias can have only a where clause.
		`«trait Z<U> = where Self: T<U>;»`,
	}},
	{rust.AssocItemList, []string{
		`trait T «{ fn f(); }»`,
		`impl S «{ #![attr] const C: u8 = 0; }»`,
	}},
	{rust.Impl, []string{
		`«impl S {}»`,
		`«impl<T> Trait for S<T> where T: Copy {}»`,
		`«unsafe impl !Send for S {}»`,
		`«const impl Trait for S {}»`,
		`«default unsafe impl<T> Trait for T {}»`,
		`«pub default impl Trait for S {}» «final impl S {}» «final impl Trait for S {}»`,
		`/*no expectations*/ default impl S §{}`,
		`/*no expectations*/ impl <§Self>::A {}`,
		`«impl <T> S<T> {}»`,

		// `<` after `impl` starts generic parameters only if the next tokens confirm it.
		`«impl <T as Tr>::X {}» «impl <Vec<u8>>::Y {}» «impl <*const u8>::Z {}» «impl <T> ::a::B<T> {}»`,
		`«impl dyn Trait {}»`,
		`«impl<T> for<'a> Fn(&'a T) {}»`,

		// Without `for`, `!` is the never type, not a negative implementation.
		`«impl ! {}»`,

		// `impl (` starts a type unless a restriction follows.
		`«impl () {}» «impl (i32) {}»`,

		// The qualified path after `impl` can start with a lifetime bound or another qualified path.
		`«impl <'a + Trait>::AssocTy {}» «impl <<Type>::AssocTy>::AssocTy {}»`,
		`«impl union { pub fn union<'union>() -> &'union union { &union } }»`,

		// A doc comment is not among the tokens after `impl<` that start generic parameters, so
		// the angle bracket starts a qualified path, where a doc comment is an error.
		`/*no expectations*/ impl<§/** doc */ T> Foo<T> {}`,

		// In 2015, `dyn` followed by `for` is a keyword: `impl dyn for Foo {}` is a trait
		// object whose binder lacks `<`, not an implementation of a trait named `dyn`.
		`/*no expectations*/ //@ edition:2015
impl dyn for §Foo {}`,

		// The trait of a trait implementation is a path, not any type.
		`«impl ::Tr for S {}» «impl Fn(u8) -> u8 for S {}» «impl Tr for impl X {}»`,
		`/*no expectations*/ impl &T §for S {}`,
		`/*no expectations*/ impl (T) §for S {}`,
		`/*no expectations*/ impl Tr + Send §for S {}`,
		`/*no expectations*/ impl dyn Tr §for S {}`,
		`/*no expectations*/ impl <T as A>::B §for S {}`,
	}},
	{rust.ImplRestriction, []string{
		`pub «impl(crate)» trait T {}`,
		`«impl(in a::b)» trait T {}`,
		`«impl(self)» trait A {}
«impl(super)» trait B {}`,
	}},
	{rust.MutRestriction, []string{
		`struct S { «mut(crate)» x: u8, pub «mut(self)» unsafe y: u8 }
struct T(pub(crate) «mut(super)» u8, «mut(in a::b)» (u8, u8), *mut u8);`,
	}},
	{rust.ExternBlock, []string{
		`«extern "C" {}»`,
		`«unsafe extern "C" { fn f(); }»`,
		`«#[link(name = "c")]
extern { static X: u8; }»`,

		// Extern blocks take a visibility like other items; it is rejected after parsing.
		`«pub extern "C" {}» «pub(crate) unsafe extern "C" {}»`,
	}},
	{rust.ExternItemList, []string{
		`extern "C" «{ #![attr] fn f(); m!(); static X: u8; type T; }»`,
	}},
	{rust.ExternCrate, []string{
		`«extern crate std;»
«extern crate std as s;»
«extern crate self as this;»`,
	}},
	{rust.Rename, []string{
		`extern crate std «as s»;
use a «as b»;
use c «as _»;`,
	}},
	{rust.Module, []string{
		`«mod m;»
«mod n {}»
«pub mod o { fn f() {} }»`,

		// Rejected later, but syntactically valid.
		`«unsafe mod p;»`,
	}},
	{rust.ItemList, []string{
		`mod m «{ #![attr] fn f() {} struct S; }»`,
	}},
	{rust.Use, []string{
		`«use a;»
«pub use a::b;»
«use ::c::*;»
«use {d, e};»`,
	}},
	{rust.UseTree, []string{
		`use «a::b::{«c», «d::*», «e as f», «self», «g::{«h»}»}»;`,
		`use «::a»;
use «*»;
use «::{«b»}»;`,

		// `::*` can appear inside a use tree list.
		`use «::*»; use «std::{«::*»}»; use «std::{«*»}»;`,
	}},
	{rust.UseTreeList, []string{
		`use a::«{b, c::«{d, e}»}»;
use «{f, g,}»;
use ::«{}»;`,
	}},
	{rust.MacroRules, []string{
		`«macro_rules! m { () => {} }»`,
		`«macro_rules! m ( () => {} );»
«macro_rules! n [ () => {} ];»`,
		`«#[macro_export]
macro_rules! r#m { ($x:expr) => { $x }; }»`,
		`fn f() { «macro_rules! inner { () => {} }» }`,

		// `macro_rules` followed by `!` starts a definition; elsewhere it is a name.
		`fn f() { «macro_rules! m {}» macro_rules(); }`,

		// Weak keywords are identifiers elsewhere.
		`/*no expectations*/ fn macro_rules() {}
fn g() { macro_rules(); let macro_rules = 1; }`,

		// In 2015, `try` is an identifier and can name a macro.
		`//@ edition:2015
«macro_rules! try { () => {} }» fn f() { try!(x); }`,

		// `k#macro_rules` starts a definition and cannot invoke a macro.
		`«k#macro_rules! m { () => {} }»`,
		`/*no expectations*/ k#macro_rules! §{}`,
	}},
	{rust.MacroDef, []string{
		`«macro m($x:expr) { $x }»`,
		`«pub macro m { () => {} }»`,
		`«pub(crate) macro n() {}»`,
	}},
	{rust.MacroCall, []string{
		`«m!();»
«a::m! {}»
«::b::m![];»`,
		`fn f() { «m!()»; «n![]»; «o! {}» let x = «p!(1)»; }`,
		`type T = «m!()»;`,
		`fn f() { match x { «m!()» => {} } }`,

		// `macro_rules!` defines a macro only if a name follows; otherwise it invokes one.
		`«macro_rules! {}» «macro_rules! ();» fn f() { let x = «macro_rules!()»; }`,

		// A macro invocation item can start with a path keyword.
		`«super::baz! {}» «foo::bar!();»`,

		// Macros can be invoked in impl and trait bodies.
		`impl S { «m!();» «n! {}» } trait T { «m![];» }`,
	}},
	{rust.TokenTree, []string{
		`m!«(a b «(c)» «[d]» «{e}»)»;`,
		`macro_rules! m «{ «($x:expr)» => «{}»; }»`,
		`#[attr«(a, b)»]
fn f() {}`,

		// Tokens inside a token tree are preserved verbatim, including forced-only keywords.
		`m!«(&&x a::<T> 'fn 'static '_ k#union k#catch k#contract_requires k#contract_ensures)»;`,
		`/*no expectations*/ fn f() { m!(§'r#a'b'); }`,
	}},
	{rust.Attr, []string{
		`«#![allow(dead_code)]»
«#[derive(Debug)]»
struct S;`,
		`«#[cfg(test)]»
«#[unsafe(no_mangle)]»
fn f() {}`,
		`fn f() { «#[a]» let x = 1; «#[b]» g(); }`,
	}},
	{rust.PathMeta, []string{
		`#[«test»]
#[«a::b»]
#[«::c»]
fn f() {}`,
		`#[unsafe(«no_mangle»)]
fn f() {}`,
	}},
	{rust.KeyValueMeta, []string{
		`#![«doc = "text"»]
#[«path = concat!("a", "b")»]
mod m;`,
		`#[unsafe(«export_name = "x"»)]
fn f() {}`,
	}},
	{rust.TokenTreeMeta, []string{
		`#[«derive(Debug, Clone)»]
#[«cfg_attr(test, derive(Debug))»]
#[«a::b[c]»]
#[«d{}»]
struct S;`,
	}},
	{rust.UnsafeMeta, []string{
		`#[«unsafe(no_mangle)»]
#[«unsafe(export_name = "f")»]
#[«unsafe(link_section(".text"))»]
fn f() {}`,
	}},
	{rust.DocComment, []string{
		`«//! Inner.»
«/*! Block inner. */»
«/// Outer.»
«/** Block outer. */»
fn f() {}`,
		`fn f(
    «/// A parameter.»
    x: u8,
) {}`,
	}},
	{rust.Visibility, []string{
		`«pub» fn a() {}
«pub(crate)» fn b() {}
«pub(self)» fn c() {}
«pub(super)» fn d() {}
«pub(in a::b)» fn e() {}`,

		// In a tuple field, `pub (` starts a type, unless a restriction follows.
		`struct S(«pub» (u8, u8), «pub» (crate::A));
struct T(«pub(crate)» u8);`,

		// `macro_rules!` takes no visibility.
		`/*no expectations*/ macro_rules! m { () => {} }`,

		// A parenthesized type that starts with a path keyword is still a type.
		`struct B(«pub» (super::A)); struct C(«pub» (crate::A,)); struct D(«pub» ());`,
		`«pub(in super::A)» struct S; «pub(in crate)» struct T;`,
	}},
	{rust.VisibilityInner, []string{
		`pub«(crate)» fn b() {}
pub«(self)» fn c() {}
pub«(super)» fn d() {}
pub«(in a::b)» fn e() {}`,
		`impl«(crate)» trait T {}`,
	}},
	{rust.GenericParamList, []string{
		`fn f«<T, 'a, const N: usize>»() {}
struct S«<T,>»;`,
		`impl«<T>» S<T> {}`,

		// After `impl`, `<#` and `<const` start generic parameters.
		`impl«<#[a] T, const N: u8>» S {}`,
		`fn f() { let c = for«<'a>» |x: &'a u8| x; }`,
		`type F = for«<'a>» fn(&'a u8);`,

		// A binder can be empty or end with a comma.
		`type A = for«<>» fn(); type B = for«<'a,>» fn();`,
	}},
	{rust.TypeParam, []string{
		`fn f<«T», «U: Copy», «V: ?Sized + 'a», «W = u8», «#[attr] X»>() {}`,

		// The bounds after a colon can be empty.
		`fn f<«T:»>() {}`,
	}},
	{rust.LifetimeParam, []string{
		`fn f<«'a», «'b: 'a», «'c: 'a + 'b», «#[attr] 'd»>() {}`,
		`fn f<«'a:»>() {}`,
	}},
	{rust.ConstParam, []string{
		`fn f<«const N: usize», «const M: u8 = 3», «const L: i32 = -1», «const K: bool = { true }»>() {}`,
		`struct A<«const N: i32 = MAX», «const M: usize = Self», «const K: usize = const { 1 }»>;`,

		// Path defaults in const parameters cannot contain `::`.
		`struct A<«const N: i32 = i32»§::MAX>;`,
		`/*no expectations*/ struct A<const N: i32 = §::MAX>;`,
	}},
	{rust.WhereClause, []string{
		`fn f<T>() «where T: Copy,» {}`,
		`struct S<T> «where T: Copy» { x: T }
struct U<T>(T) «where T: Copy»;`,
		`impl<T> S<T> «where T: Copy» {}
trait Tr «where Self: Sized» {}`,
	}},
	{rust.WherePred, []string{
		`fn f<T>() where «T: Copy», «'a: 'b + 'c», «for<'a> F: Fn(&'a u8)», «Vec<T>: Clone», «<T as Tr>::A: Copy» {}`,
		`fn f<T>() where «T:» , «'a:» {}`,

		// The binder belongs to the predicate, and the type can have one of its own.
		`fn f<T>() where «for<'a> for<'b> fn(&'a T, &'b T): Copy», «for<'a> T: Tr<'a>» {}`,

		// A binder can precede any type in a where clause.
		`fn f<F>() where «for<'a> &'a F: Debug», «for<'a> (&'a F): Fn(&'a str)», «for<'a> [&'a F]: Eq», «for<'a> <&'a T as Baz>::Foo: Iterator» {}`,

		// A single colon after a type path starts the bounds, even right before another path.
		`fn f<path>() where «path:to::somewhere» {} fn h() where «a::path:to::nowhere» {}`,
	}},
	{rust.TypeBoundList, []string{
		`fn f<T: «Copy + Clone + 'static + ?Sized»>() {}`,
		`fn f<T: «Copy +»>(x: impl «Fn() + Send», y: &dyn «Trait») {}`,
		`struct S<T: «Clone +»= (), U: «Copy +»=u8>;`,

		// A colon without bounds has no list.
		`/*no expectations*/ fn f<T:, 'a:>() where T: {}`,
		`trait A: «B + C» {}
trait D = «E + F»;`,

		// A return type takes no bounds, so `+` continues the outer list.
		`fn f() -> impl «Fn() -> u8 + Send» {}`,
	}},
	{rust.TypeBound, []string{
		`fn f<T: «Copy» + «?Sized» + «'a» + «for<'b> Fn(&'b u8)» + «(Clone)»>() {}`,
		`fn f<T: «[const] Tr» + «~const Tr2» + «const Tr3» + «async Fn()»>() {}`,
		`fn f() -> impl «Sized» + «use<'a, T>» {}`,
		`type A = «for<'a> Tr<'a>» + «Send»; type B = «'a» + «Tr»; type C = «Tr» + «'b»;`,

		// `Self` can be captured.
		`fn f() -> impl «Sized» + «use<'b, T, Self>» {}`,
		`fn foo<T: «for<'a> [const] async Trait»>() {}`,

		// Modifiers come in a fixed order: a binder, the constness, then `async`. A `?` or `!`
		// makes a bound negative and takes neither of them.
		`fn f<T: «const async Tr» + «!Tr2» + «?Tr3»>() {}`,
		`fn f<T: «?std::marker::Sized» + «!a::B»>() {}`,
		`/*no expectations*/ fn f<T: ? §? Sized>() {}`,
		`/*no expectations*/ fn f<T: ?§const Tr>() {}`,
		`/*no expectations*/ fn f<T: async §const Tr>() {}`,
		`/*no expectations*/ fn f<T: for<'a> §?Sized>() {}`,
		`/*no expectations*/ fn f<T: const §?Tr>() {}`,
		`/*no expectations*/ fn f<T: async §?Tr>() {}`,
	}},
	{rust.ForBinder, []string{
		`fn f<T>() where «for<'a>» T: Tr<'a> {}`,
		`fn f<T: «for<'a>» Fn(&'a u8)>() {}`,
		`type F = «for<'a>» fn(&'a u8);`,
		`fn f() { let c = «for<'a>» |x: &'a u8| x; }`,
	}},
	{rust.UseBoundGenericArgs, []string{
		`fn f<'a, T>() -> impl Sized + use«<'a, T>» {}
fn g() -> impl use«<>» + Sized {}`,
	}},
	{rust.Path, []string{
		`use «««a»::b»::c»;`,
		`fn f() { ««a»::b»(); ««<«T»>»::c»(); ««<«T» as «U»>»::d»(); }`,
		`type T = «««a»::b<«c»>»::d»;`,
	}},
	{rust.PathSegment, []string{
		`use «a»::«b»::«c»;`,
		`fn f() { «a::<«u8»>»::«b»(); «x».y(); }`,
		`type T = «a<«b»>»::«Fn(«u8») -> «u8»»;`,
		`type U = «<«T» as «Tr»>»::«A»;`,
	}},
	{rust.GenericArgList, []string{
		`type T = Vec«<u8>»;
type U = a::b«<'a, T, 1, A = u8, B: Copy>»;`,
		`fn f() { g«::<u8>»(); h«::<>»(); x.i«::<u8>»(); }`,
		`type V = Vec«<Vec«<u8>»>»;
fn g() { let x: Vec«<Vec«<u8>»>»= Vec::new(); }`,
		`fn f() { Vec«::<Vec«<u8>»>»::new(); x.f«::<Vec«<u8>»>»(); }`,

		// Constraints can precede other generic arguments.
		`fn f() { foo«::<T = u8, T: Ord, String>»(); }`,
		`fn f() { String«::<>»::from«::<>»("><>").chars«::<>»(); }`,

		// `>>=` splits into `>`, `>` and `=` after a type.
		`static S1: S«<S«<usize>»>»=S(S(0));`,

		// `<<` at the start of generic arguments starts a qualified path.
		`trait Foo { fn foo() -> Box«<<Self as Foo>::T>»; }`,
	}},
	{rust.TypeArg, []string{
		`type T = Vec<«u8»>;
type U = A<«B», «&'a C», «[D]»>;`,
		`fn f() { g::<«u8», «Vec<«u8»>»>(); }`,
		`type V = Fn(«u8», «u16») -> u8;`,
	}},
	{rust.LifetimeArg, []string{
		`type T = A<«'a», «'static», «'_»>;`,
	}},
	{rust.ConstArg, []string{
		`type T = A<«1», «-1», «{ N + 1 }», «true», «'c'»>;`,

		// A block, a literal or a negated literal is a constant; a path is a type.
		`type T = A<«{ N }», «-1», N>;`,
		`fn f<T: Tr<N = «1»>>() {}`,
		`struct A<const N: i32 = «MAX»>;`,
		`type T = A<«const { 1 }»>;`,
		`enum E { A = «1», B = «1 + 1» }`,
		`struct S { x: u8 = «1» }`,
		`type U = [u8; «4»];
fn f() { let x = [0; N]; }`,
	}},
	{rust.AssocTypeArg, []string{
		`type T = dyn Iterator<«Item = u8»>;
fn f<T: Tr<«A: Copy», «B<'a> = u8», «C = 1»>>() {}`,
		`fn f<T: Tr<«method(..): Send»>>() {}`,

		// The name of a constraint takes the arguments of a path segment.
		`fn f<T: Tr<«m(i32): Send», «n(..) = u8», «p::<>: X», «q(u8) -> u8: Copy»>>() {}`,
		`fn f<F: Foo<«N = {TEST}»>>() {}`,
		`fn g(_: impl Take<«path:to::somewhere»>) {} fn i(_: impl Take<«path::<>:to::somewhere»>) {}`,
	}},
	{rust.ParenthesizedArgList, []string{
		`type T = dyn Fn«(u8, u16)» -> u8;
type U = dyn FnMut«()»;`,
		`fn f<F: Fn«(&u8,)»>() {}`,
		`type F = Start«::(Middle)» -> (Middle)::End;`,

		// Parenthesized generic arguments with `::` also appear in expression/pattern paths and method calls.
		`fn f() { Fn«::(u8)»(); Fn«::(u8)» -> u8«()»; Foo«::(u8)»::bar(); x.foo«::(u8)»(); let Foo«::(u8)» = x; }`,
	}},
	{rust.ReturnTypeSyntax, []string{
		`fn f<T: Tr<method«(..)»: Send>>() where T::method«(..)»: Send {}`,
		`fn f<T: Tr<method«::(..)»: Send>>() {}`,
		`fn f() { Foo«::(..)»; x.foo«::(..)»(); let Foo«::(..)» = x; }`,
	}},
	{rust.TypeAnchor, []string{
		`type T = «<u8 as Tr>»::A;
type U = «<Vec<u8>>»::B;`,
		`fn f() { «<T>»::g(); «<T as Tr<u8>>»::h(); }`,
	}},
	{rust.PathType, []string{
		`type T = «a::B<«u8»>»;
type U = «Self»;
type V = «<«T» as «Tr»>::A»;`,

		// In 2015, `dyn` is a keyword only in front of a bound.
		`//@ edition:2015
type W = «dyn::B»;
fn f(x: «Box<«Trait» + «Send»>») {}`,
		`type T = «<«<«A»>::B»>::C»;`,
		`//@ edition:2015
type G = «dyn<«Path»>»;`,
	}},
	{rust.RefType, []string{
		`type T = «&u8»;
type U = «&'a mut [u8]»;
type V = «&«&u8»»;`,
		`type A = «& «&usize»»; type B = «&«&«&usize»»»;`,
	}},
	{rust.PtrType, []string{
		`type T = «*const u8»;
type U = «*mut «*const u8»»;`,
	}},
	{rust.ArrayType, []string{
		`type T = «[u8; 4]»;
type U = «[«[u8; 2]»; N + 1]»;`,
	}},
	{rust.SliceType, []string{
		`type T = «[u8]»;
type U = &«[«[u8]»]»;`,
	}},
	{rust.TupleType, []string{
		`type T = «()»;
type U = «(u8,)»;
type V = «(u8, «(u16, u32)»)»;`,
	}},
	{rust.ParenType, []string{
		`type T = «(u8)»;
type U = &«(dyn Tr + Send)»;`,

		// A trait object with several bounds needs parentheses behind `&`, `*` and `->`.
		`type A<'a> = &'a «(dyn Send + Sync)»; type B = *const «(dyn Send + Sync)»; type C = fn() -> «(dyn Send + 'static)»;`,
		`fn f() { let b = (&a) as &«(dyn Add<Other, Output = Addable> + Other)»; }`,
	}},
	{rust.NeverType, []string{
		`fn f() -> «!» { loop {} }
type T = Result<«!», «!»>;`,
	}},
	{rust.InferType, []string{
		`fn f() { let x: Vec<«_»> = Vec::new(); let y = x as «_»; }`,
	}},
	{rust.FnPtrType, []string{
		`type T = «fn()»;
type U = «unsafe extern "C" fn(u8) -> u8»;
type V = «fn(u8, ...)»;`,

		// `safe` is rejected after parsing; elsewhere it is an identifier.
		`type W = «safe extern "C" fn()»; type X = Vec<safe>;`,
	}},
	{rust.ForType, []string{
		`type T = «for<'a> fn(&'a u8)»;
type U = Box<dyn for<'a> Fn(&'a u8)>;`,
		`impl<T> «for<'a> Fn(&'a T)» {}`,
		`type A = «for<'a> unsafe extern "C" fn(&'a ()) -> ()»; type B = Box<dyn for<'a> PartialEq<&'a i32>>;`,
		`type C = dyn Fn() -> «for<'a> a::B<'a>»;`,

		// Only function pointers and path types can follow `for<...>` in a type.
		`/*no expectations*/ type T = for<'a> §&'a u8;`,
		`/*no expectations*/ type T = for<'a> §!;`,
		`/*no expectations*/ type T = for<'a> §(Tr<'a>);`,
		`/*no expectations*/ type T = for<'a> §dyn Tr;`,
		`/*no expectations*/ type T = for<'a> §<T as A>::B;`,
		`/*no expectations*/ type T = for<'a> §for<'b> fn();`,
		`/*no expectations*/ fn f() where for<'a> for<'b> §&'a &'b u8: Copy {}`,
	}},
	{rust.ImplTraitType, []string{
		`fn f(x: «impl Copy») -> «impl Iterator<Item = u8> + 'static» { x }`,
		`fn g() -> «impl Fn() -> u8» {}`,

		// Without bounds, rejected after parsing.
		`type E = «impl»; type F = &«impl»; fn f(x: Box<dyn>) -> «impl» { let _ = x as &«impl» + 1; }`,
		`type F = &«impl» §+ Send;`,

		// A bound list can start with `for`.
		`fn f(x: «impl for<'a> Fn(&'a u8)») {} impl «impl for<'a> Fn(&'a u8)» {}`,

		// `impl` with a single bound is a type wherever a type without bounds is expected.
		`fn f(x: &«impl Tr», y: *const «impl Tr2», z: &«impl (Tr)», w: &«impl for<'a> Tr<'a>») {}`,
		`fn f(x: &«impl ?Tr», y: &«impl !Tr», z: &«impl ::Tr», w: &«impl [const] Tr») {}`,
	}},
	{rust.DynTraitType, []string{
		`type T = «dyn Tr + Send + 'static»;
type U = &«dyn Fn(u8) -> u8»;
type E = &«dyn»;
type G = &«dyn (Tr)»;
type H = &«dyn for<'a> Tr<'a>»;`,
		`type T = (&«dyn ?Tr», &«dyn !Tr», &«dyn ::Tr», &«dyn [const] Tr»);`,
		`type F = &«dyn» §+ Send;`,
		`//@ edition:2015
type V = Box<«dyn Tr»>;
type W = Box<«Tr + Send»>;`,

		// In 2015, `dyn` is a keyword only in front of a bound, and only in types.
		`//@ edition:2015
fn dyn() {}
fn f(x: Box<«dyn (Tr) + Send»>) { dyn(); a::dyn(); let dyn = 1; dyn?; }`,
		`type X = Box<«dyn for<'a> Tr<'a>»>;`,
		`impl «dyn for<'a> Fn(&'a u8)» {}`,

		// So does a path with a `for` binder.
		`type A = «for<'a> Test<'a> + Send»;`,

		// A lifetime followed by `+` also starts a trait object without `dyn`.
		`type A = «'static + Tr»; type B = S<'a, «'static + Tr»>; fn f<T: Tr<A = «Send + Sync»>>() where «'a + Tr»: Copy {}`,

		// In 2015, `dyn` starts a trait object only in front of a bound.
		`//@ edition:2015
type Q = «dyn ?Path»; type L = «dyn 'a + Path»; type P = «dyn(Path)»;`,

		// A parenthesized bound can have a return type and be followed by more bounds.
		`type A = Box<«dyn (Fn(u8) -> u8) + 'static + Send + Sync»>;`,
	}},
	{rust.MacroType, []string{
		`type T = «m!()»;
type U = «a::m![u8]»;
fn f(x: «m! {}») {}`,

		// A macro can stand for a generic argument.
		`type A = Foo<«syn::Token![_]»>;`,
	}},
	{rust.IdentPat, []string{
		`fn f(«x»: u8, «mut y»: u8) { let «ref z» = x; let «ref mut w» = y; let «v @ Some(_)» = o; }`,

		// A single identifier in a range is an identifier pattern.
		`fn f() { match x { «A»..=«B» => {} _ => {} } }`,
		`fn f() { let («a», «mut b») = c; let &mut «d» = e; let &(«mut e») = g; }`,
		`fn f() { let «ref mut a @ Some(_)» = b; let «mut c @ 1..=5» = d; }`,

		// Bindings nest with `@`.
		`fn f() { let «ref mut f @ «g @ _»» = (); }`,
	}},
	{rust.WildcardPat, []string{
		`fn f(«_»: u8) { let «_» = 1; let («_», x) = y; }`,
	}},
	{rust.RestPat, []string{
		`fn f() { let [a, «..», b] = x; let (c, «..») = y; let S(«..») = z; let [d @ «..»] = w; }`,
		`fn f() { let («..») = x; }`,

		// A rest pattern can appear anywhere a pattern can, even more than once; later passes object.
		`fn f() { let «..» = (); let (a, «..»,) = (); let («..», «..») = (); let [a, «..», «..», b] = (); }`,
	}},
	{rust.LiteralPat, []string{
		`fn f() { match x { «1» | «-1» | «'c'» | «"s"» | «b'b'» | «true» | «1.5» => {} } }`,

		// Negative literals nest inside other patterns.
		`fn f() { match x { Some(«-1») | Some((«-1», «-1»)) | A::B(«-1», «-1») => () } }`,
	}},
	{rust.RangePat, []string{
		`fn f() { match x { «0..=9» | «'a'..='z'» | «-1..=1» | «..=5» | «5..» | «0..5» | «A::B..=C» | «X..Y» => {} } }`,
		`//@ edition:2018
fn f() { match x { «0...9» => {} } }`,
		`fn f() { match x { [a, b @ «1..», ..] => {} } }`,

		// A half-open range ends before a type annotation, a guard, `|` or `)`.
		`fn f() { let «0..» = 1; let «0..»: u8 = 1; match x { «0..» if y => {} _ => {} } let &(«0..» | _) = z; }`,

		// Ranges nest inside other patterns.
		`fn f() { match x { S { a: «1..» } | [«..=2»] | («1..», _) | Some(«1..») => {} } }`,
		`fn f() { let «0 ..= <<A>::B>::C» = x; }`,
	}},
	{rust.RefPat, []string{
		`fn f(«&x»: &u8) { let «&mut y» = z; let «&«&w»» = v; let «&(a, b)» = c; }`,
		`fn f() { let «&mut x» = y; let «& mut z» = w; }`,

		// A range needs parentheses after `&`, except for the obsolete `...` form.
		`//@ edition:2018
fn f() { match x { «&0...9» | «&mut 'a'...'z'» | «&(0..=9)» => {} } }`,

		// A path that starts with `self` is a pattern, not the self parameter.
		`fn g(«&self::S»: &S) {} fn h(«&mut self::S»: &mut S) {}`,
		`fn f() { let «&«&_»» = & & 1; let «& «&«&_»»» = x; }`,
	}},
	{rust.RecordPat, []string{
		`fn f() { let «S { a, b: c, .. }» = x; let «T {}» = y; let «a::U { 0: x }» = z; }`,
	}},
	{rust.RecordPatFieldList, []string{
		`fn f() { let S «{ a, b: c, .. }» = x; let T «{}» = y; let U «{ #[cfg(x)] a, }» = z; }`,
		`fn f() { let S «{ .. }» = x; }`,
	}},
	{rust.RecordPatField, []string{
		`fn f() { let S { «a», «b: c», «ref d», «mut e», «ref mut f», «#[attr] h», «0: i», .. } = x; }`,
	}},
	{rust.TupleStructPat, []string{
		`fn f() { let «S(a, b)» = x; let «a::T()» = y; let «U(.., z)» = w; }`,
	}},
	{rust.TuplePat, []string{

		// `(..)` is a tuple with a rest element.
		`fn f(«(a, b)»: (u8, u8)) { let «()» = x; let «(c,)» = y; let «(d, e, ..)» = z; let «(..)» = w; }`,
	}},
	{rust.ParenPat, []string{

		// Only a bare `..` in parentheses makes a tuple pattern.
		`fn f() { let «(x)» = y; let &«(mut z)» = w; let «(.. | a)» = b; }`,
	}},
	{rust.SlicePat, []string{
		`fn f() { let «[]» = x; let «[a, b,]» = y; let «[c, .., d]» = z; }`,
		`fn f() { let «[_, _, .., _,]» = x; let «[_, _, _, ..,]» = y; }`,
	}},
	{rust.PathPat, []string{
		`fn f() { match x { «A::B» | «::C» | «Self::D» | «<T>::E» | «<T as Tr>::F» | «G::<u8>» | «crate::H» => {} } }`,

		// A single identifier is an identifier pattern, but `Self` is a path.
		`fn f() { let None = x; let «Self» = y; }`,

		// Path keywords are path patterns, but `self` in function parameters is the self parameter.
		`fn f(«super»: u8) { let «self» = 1; let «crate» = 2; let c = |«self»| 3; }`,
		`impl S { fn f(self, «self::A»: u8) {} }`,

		// A qualified path can start with `_` or with another qualified path (`<<` is split).
		`fn f() { let «<_>::Foo» = (); let «<<A>::B>::C» = (); }`,
		`fn f() { let «::Bar» = (); let «foo::Bar» = (); }`,
	}},
	{rust.OrPat, []string{
		`fn f() { match x { «A | B» => {} «| C | D» => {} } let («Ok(e) | Err(e)») = r; }`,

		// Parameters do not take top-level alternatives.
		`/*no expectations*/ fn f(A §| B: u8) {}`,

		// A leading `|` is allowed in a field pattern.
		`fn f() { let R { a: «| 1 | 2» } = 0; }`,

		// Alternatives nest in parentheses, references, tuples and slices.
		`fn f() { match () { («_ | _») => (), &(«_ | _») => (), («_ | _»,) => (), [«_ | _»,] => () } }`,

		// A leading `|` is allowed in tuple, tuple struct and slice elements.
		`fn f() { let («| a | a», «| b») = x; let S(«| a») = y; let [«| a», ..] = z; }`,
	}},
	{rust.MacroPat, []string{
		`fn f() { match x { «m!()» => {} «a::n![1]» => {} } }`,
		`fn f() { let «m!(x)» = 0; }`,
	}},
	{rust.StmtList, []string{
		`fn f() «{}»
fn g() «{ #![attr] let x = 1; x }»`,
		`fn f() «{ unsafe «{}» async «{}»; 'a: «{}» }»`,

		// Blocks in expressions take inner attributes too.
		`fn f() «{ let x = «{ #![a] 1 }»; }»`,
	}},
	{rust.LetStmt, []string{
		`fn f() { «let x;» «let y: u8;» «let z = 1;» «let w: u8 = 1;» «#[attr] let v = 1;» }`,
		`fn f() { «let Some(x) = y else { return };» }`,
		`fn f() { «super let x = 1;» }`,

		// `super let` is a statement, a path that starts with `super` is an expression.
		`fn f() { «super let y;» super::foo; }`,
	}},
	{rust.LetElse, []string{
		`fn f() { let Some(x) = y «else { return }»; let Ok(z) = w «else { panic!() }»; }`,

		// The else block cannot have inner attributes.
		`fn f() { let Some(x) = y «else { #§![a] }»; }`,
	}},
	{rust.ExprStmt, []string{
		`fn f() { «x;» «y = 1;» «g();» «if a {}» «match b {}» «{}» «loop {}» z }`,

		// At the end of a block, a block-like expression is its value.
		`fn f() { «if x {}» if y {} } fn g() { {} } fn h() { «{}» match x {} }`,

		// A block-like expression ends the statement, unless `.` or `?` follows.
		`fn f() { «if x {} else {}» «- 1;» }`,
		`fn f() { «{}» «*x;» «match y {}» «(1, 2);» «{}» «|| 1;» «m! {}» «- 1;» }`,
		`fn f() { «match x {}.f() + 1;» «m! {}.g();» }`,

		// A semicolon right after a block-like expression belongs to it.
		`fn f() { «match x {};» «m! {}» «n!();» }`,
		`fn f() { «unsafe { a } .b();» «{ c }? ;» }`,

		// `.` continues a block-like statement, and the result is an operand like any other.
		`fn f() { «{p}.x = 10;» }`,

		// Empty statements can appear anywhere, also inside a block statement.
		`fn f() { ;;«a();»;«{;;};»;b() }`,

		// Attributes start statements of every kind.
		`fn f() { «#[a] g();» «#[b] m!{}» «#[c] #[d] {}» «#[e] return ();» }`,

		// After a block statement, `&` is a borrow, not a binary operator.
		`fn f() { «{1}» «&2;» }`,
	}},
	{rust.SyntaxProblem, []string{

		// The broken part of a statement becomes a node, and parsing resumes at the next one.
		`fn f() { «let x =» §; g(); }`,
		`fn f() { «x» §y; }`,
		`fn f() { «let x = 1» §let y = 2; }`,

		// Items recover the same way, even at the end of the input.
		`§«1» fn f() {}`,
		`«fn f() {»§`,

		// Comparisons and ranges do not chain.
		`fn f() { «a == b §==» c; }`,
		`fn f() { «a..b»§..c; }`,

		// After `&dyn A`, a `+` needs parentheses.
		`fn f() { «let x: &dyn A §+» B; }`,

		// After `as`, `<` starts generic arguments.
		`fn f() { «a as usize < b»§; }`,

		// An incomplete statement ends at the closing brace of its block.
		`fn f() { «x.» §} fn g() {}`,
		`fn f() { «if x {} else» §} fn g() {}`,
		`fn f() { if x { «let» §} y(); }`,
		`fn f() { «let c = |x|» §; g(); }`,

		// Recovery stays inside the innermost brackets, assuming they are balanced. A broken
		// element of a list is reported in its place, and the list continues after it.
		`fn f() { foo(a, «b §c»); g(); }`,
		`fn f() { foo(«1 +§»); x.foo(«1 §2»).bar(); g(); }`,
		`fn f() { let v = [1, «2 §3»]; a[«1 §2»]; g(); }`,
		`fn f() { let t = (1, «2 §3»); let p = («a +§»); g(); }`,
		`fn f() { let s = S { a: 1, «b:» §}; g(); }`,
		`fn f() { match x { «A => §,» B => 1 } match y { A => 1, «B» §} g(); }`,
		`struct S { a: u8, «b:» §} struct T { «a:» §, b: u8 } fn g() {}`,
		`struct U(u8, «pub» §); fn g() {}`,
		`enum E { A, «B =» §, C } fn g() {}`,
		`fn f(a: u8, «b» §) {} fn g(a: u8, «§: u8») {}`,
		`impl S { fn f(&self) {} «fn» §} fn g() {}`,
		`trait T { «type §;» fn f(); } extern "C" { fn f(); «static §;» } fn g() {}`,
		`use a::{b, «c::» §}; fn g() {}`,
		`#[«§=»] fn f() {} fn g() {}`,
		`fn f() { let [a, «b §c»] = x; let (d, «e §f») = y; let S { g, «h:» §} = z; let T(«i §j») = w; }`,
		`fn f() { foo(|x| { «let» §}); let s = S { «a: 1 §b: 2» }; let a = [«1;» §]; g(); }`,
		`fn f(x: (u8, «u8 §u8»), y: [«u8 §u8»]) {} type F = fn(«u8 §u8»); fn g<F: Fn(«u8 §u8»)>() {}`,

		// A problem covers at least one token: an extra separator is part of it.
		`fn f() { foo(a,«§, b»); g(); }`,

		// Brackets with nothing to report inside become part of the enclosing problem.
		`«#![§]» «#[]» fn g() {}`,
		`«type T = [§];» fn g() {}`,

		// Attributes with nothing to annotate are a problem of their own.
		`fn f() {«#[attr]»§} struct S {«#[attr]»§} enum E {«#[attr]»§} fn g() {}`,

		// Incomplete arguments, fields and elements.
		`fn f() { foo(«bar::»§); foo(«bar§:»); foo(«bar+»§); «foo.bar::<>»§; g(); }`,
		`fn f() { S { «field §= foo» }; S { «..»§, }; (§«,»); (a, §«, b»); let (§«,») = x; g(); }`,
		`fn f(«x §y: i32», «z», t: i32) {} struct S { «f §pub g: ()» } struct T(A,§«,B»); fn g() {}`,
		`use {a ,§«, b»}; type T = [«() §92»]; fn g() {}`,

		// Items and statements that start with a keyword they cannot start with.
		// Errors right after a recovery are not reported, but still recovered from.
		`fn f() { «pub» §92; g(); } «unsafe §{ }» «const C = 0;» fn g() {}`,

		// Code in the middle of an edit: an unfinished operand ends at the next separator.
		`fn f() { «let x = foo.»§; «foo::»; «let y:» §; «z as» ; g(); }`,
		`fn f() { «x.0.»§; «x.await.»§; g(); }`,
		`fn f() { foo(«|x|» §); let v = («1 +» §) * 2; g(); }`,
		`fn f() { «let x = if a { 1 } else { 2 }» §let y = 3; «g(1)» §h(2); }`,
		`fn f() { «a + b» §c; d(); }`,
		`fn f() { for x in 0..10 { «if x > { }» §} g(); }`,

		// An unfinished item in an impl or trait ends at the next item or the closing brace.
		`impl S { «fn f(&self) -> §{}» fn g(&self) {} } trait T { «fn f(&self)» §} fn g() {}`,

		// An unfinished element ends at the closing bracket of its list.
		`struct S { «a: Vec<u8, b: u8» §} enum E { A(u8, ), B { «x:» §} , C } fn g() {}`,
		`fn f() { match x { Some(y) => y, «None =>» §} match z { «Some(y) if §=>» «y,» _ => 0 } g(); }`,
		`use a::{«b §c»}; fn f(«x: u8 §y: u8») {} fn g() {}`,
		`fn f() { let x = [1, 2,§«, 3»]; x.foo(1,§«, 2»); let S(a,§«, b») = x; g(); }`,
		`«#[cfg(test)] #[§]» fn f() {} fn g() {}`,
	}},
	{rust.Literal, []string{
		`fn f() { «1»; «1.5»; «'c'»; «"s"»; «b'b'»; «b"bs"»; «c"cs"»; «r"raw"»; «true»; «false»; «1u8»; }`,
		`fn f() { match x { «1» => {} } }`,
		`type T = A<«1»>;`,

		// Attributes can precede elements of argument lists, arrays and tuples.
		`fn f() { foo(«#[attr] 92»); let a = [«1», «#[cfg(x)] 2»]; let t = («1», «#[cfg(x)] 2»); }`,
	}},
	{rust.PathExpr, []string{
		`fn f() { «a»; «a::b»; «::c»; «Self::d»; «<T>::e»; «<T as Tr>::f»; «g::<u8>»; «self»; «super::h»; }`,
		`fn f() { S { «a» }; }`,

		// Attributes in front of a binary expression belong to its left operand.
		`fn f() { «#[a] x» + «y»; }`,
		`fn f() { let _ = «<<A>::B>::C»; «<<A>::B>::C»; }`,

		// A qualified path continues with any number of segments.
		`fn f() { «<T>::A::b»; «<T as Tr>::A::B::c»(); }`,
	}},
	{rust.ParenExpr, []string{
		`fn f() { «(a)»; «(«(b)»)»; «(c + d)» * e; }`,

		// Parentheses allow struct expressions in conditions.
		`fn f() { if «(S {})».x {} }`,
	}},
	{rust.TupleExpr, []string{
		`fn f() { «()»; «(a,)»; «(b, c)»; «(d, e,)»; }`,
		`fn f() { «#[a] (1, 2)»; }`,
	}},
	{rust.ArrayExpr, []string{
		`fn f() { «[]»; «[a]»; «[b, c,]»; «[d; 4]»; }`,
		`fn f() { «#[a] [1]»; }`,
	}},
	{rust.UnderscoreExpr, []string{
		`fn f() { «_» = g(); («_», x) = h(); S { a: «_», .. } = s; }`,

		// `_` can be assigned to, also inside a call (destructuring assignment).
		`fn f() { Some(«_») = None; «_» = 0; }`,
		`fn f() { «#[a] _» = 1; }`,
	}},
	{rust.RecordExpr, []string{
		`fn f() { «S {}»; «T { a: 1, b }»; «a::U { 0: x, ..Default::default() }»; «<V>::W { c }»; «X { .. }»; }`,
		`fn f() { if x == («S {}») {} for y in («T { a }») {} }`,

		// A path followed by `{` starts a struct expression, except where a block follows.
		`fn f() { «S {}».a; if S == T {} match U {} }`,
		`fn f() { «#[a] S {}»; «#[b] <T>::U {}»; }`,
	}},
	{rust.RecordExprFieldList, []string{
		`fn f() { S «{}»; T «{ a: 1, b, }»; U «{ ..base }»; V «{ #[attr] c, .. }»; }`,
	}},
	{rust.RecordExprField, []string{
		`fn f() { S { «a: 1», «b», «0: c», «#[attr] d: 2», ..e }; }`,
		`fn f() { S { «x: ::default()» }; }`,
	}},
	{rust.MacroExpr, []string{
		`fn f() { «m!()»; let x = «n![1]»; «o! {}»; «p!(1)».q(); }`,

		// Attributes belong to the outermost expression.
		`fn f() { «#[a] m!()»; }`,
	}},
	{rust.OffsetOfExpr, []string{
		`fn f() { «k#offset_of(Foo, bar)»; «k#offset_of(Foo<u8>, a.b.0.1,)»; }`,
		`fn f() { «#[a] k#offset_of(S, f)»; «k#offset_of(S, self.a)»; «k#offset_of(S, a.self)»; «k#offset_of(S, 0e1)»; «k#offset_of(S, 0.1e1)»; if x {} «k#offset_of(S, f)»; }`,
		`/*no expectations*/ fn f() { k#offset_of(S, §0u8); }`,
	}},
	{rust.BlockExpr, []string{
		`fn f() «{ «{}» «unsafe {}» «const {}» «async {}»; «async move {}»; «gen {}»; «async gen {}»; «try {}»; «'a: {}» }»`,
		`fn f() «{ let x = «try bikeshed Option<u8> {}»; let y = «try k#bikeshed u8 {}»; }»`,
		`fn f() «{ «#[attr] {}» «#[a] unsafe {}» «#[b] const {}» «#[c] try {}» «#[d] 'l: {}» }»`,
		`fn f() «{ «#[a] async {}»; }»`,
		`fn f() «{ foo(«async move { 12 }») }»`,
	}},
	{rust.TryBlockModifier, []string{
		`fn f() { «try» {}; «try bikeshed Option<u8>» {}; «try k#bikeshed u8» {}; }`,
	}},
	{rust.IfExpr, []string{
		`fn f() { «if a {}» «if b {} else {}» «if c {} else «if d {} else {}»» «#[a] if e {}» }`,
		`fn f() { let x = «if a { 1 } else { 2 }»; }`,

		// The blocks of `if` and `else` cannot have inner attributes, unlike other blocks.
		`fn f() { «if a { #§![a] }» }`,
		`fn f() { «if a {} else { #§![a] }» }`,
		`fn f() { «if a {} else «if b { #§![a] }»» }`,
		`/*no expectations*/ fn f() { loop { #![a] } while a { #![a] } unsafe { #![a] } 'l: { #![a] } || { #![a] }; }`,

		// A condition cannot contain a struct expression outside of parentheses.
		`fn f() { «if x == S {}» {} }`,

		// `else` belongs to the closest `if`, even in a let statement.
		`fn f() { let x = «if a {} else { return }»; let y = «if b {} else «if c {} else {}»»; }`,

		// A block can be the condition, a path followed by a block is a path.
		`fn f() { «if S {}»; «if { true } { } else { }»; }`,

		// Outside the first position of a statement, `if` is an operand: it can be indexed, called and combined.
		`fn f() { x & «if true { 10u32 } else { 20u32 }» & x; x = «if true { [1, 2, 3] } else { [2, 3, 4] }»[0]; x = «if true { i1 as F } else { i2 as F }»(); }`,

		// A block statement can be the condition of an if.
		`fn f() { «if { «if true { return; } else { return; }»; } {}» }`,
	}},
	{rust.MatchExpr, []string{
		`fn f() { «match x {}» let y = «match z { _ => 1 }»; }`,
		`fn f() { «match S {}» {} }`,

		// Attributes in front of a block-like receiver belong to the outermost postfix expression.
		`fn f() { #[a] «match x {}».f(); «#[a] match x {}» }`,

		// A block can be the scrutinee of a match.
		`fn f() { «match { } { _ => () }»; «match { S {} } {}»; }`,
	}},
	{rust.MatchArmList, []string{
		`fn f() { match x «{ #![attr] }» match y «{ a => 1, b => {} }» }`,
	}},
	{rust.MatchArm, []string{
		`fn f() { match x { «a => 1,» «b => {}» «c if d => e,» «#[attr] f => {},» «| g | h => i» } }`,

		// A block body ends the arm.
		`fn f() { match x { «a => {}» «- 1 => {}» } }`,

		// A macro invocation with braces does not end an arm body.
		`fn f() { match x { «a => m! {} | y,» «b => m! {}.f(),» «c => if x {}» «| d => {}» } }`,

		// `.` and `?` continue a block body.
		`fn f() { match x { «a => {}.f(),» «b => if c {} else {}?,» } }`,

		// A block body ends the arm, so `()` and `[]` start the next pattern.
		`fn f() { match x { «_ => {}» «() => {}» «[] => {}» } }`,
	}},
	{rust.MatchGuard, []string{
		`fn f() { match x { a «if b» => {} c «if let Some(d) = e && f» => {} } }`,

		// A guard allows struct expressions.
		`fn f() { match () { () «if let Foo {} = Foo {}» => {} } }`,

		// A guard can compare with a struct expression.
		`fn f() { match () { _ «if Test > Test{field: 0}» => (), _ «if let foo = bar» => () } }`,
	}},
	{rust.LoopExpr, []string{
		`fn f() { «loop {}» «'a: loop { break 'a; }» «#[a] loop {}» }`,

		// Loops are operands like any other inside parentheses.
		`fn f() { foo(«loop {}»); Some(«loop { break; }»); }`,

		// After `break`, a lifetime is the label of the break unless `:` follows: then it starts
		// a labeled loop that is the value of an unlabeled break.
		`fn f() { «loop { break 'a «'b: loop {}»; break «'c: loop {}»; }» }`,
	}},
	{rust.WhileExpr, []string{
		`fn f() { «while a {}» «'b: while let Some(x) = y {}» «while c && let Some(d) = e {}» «#[a] while d {}» }`,
		`fn f() { «while x < S {}» {} }`,
		`fn f() { «while { true } {}»; }`,
		`fn f() { Some(«while true {}»); }`,
	}},
	{rust.ForExpr, []string{
		`fn f() { «for x in y {}» «'a: for (b, c) in d.iter() {}» «for e in 0.. {}» «#[a] for z in w {}» }`,
		`fn f() { «for x in S {}» {} }`,

		// After `for`, `<` starts a closure binder only if generic parameters follow.
		`fn f() { «for <T as Tr>::C in x {}» «for y in <T>::C {}» }`,
		`/*no expectations*/ fn f() { for <§Self>::C §in x {} }`,
		`fn f() { Some(«for _ in [1].into_iter() {}»); }`,
	}},
	{rust.Label, []string{
		`fn f() { «'a:» loop {} «'b:» while x {} «'c:» for y in z {} «'d:» {} «'r#static:» loop {} }`,

		// Reserved keywords (including `'static` and `'_`) cannot be labels.
		`/*no expectations*/ fn f() { §'static: loop {} }`,
		`/*no expectations*/ fn f() { §'_: loop {} }`,
		`/*no expectations*/ fn f() { loop { break §'static; } }`,
		`/*no expectations*/ fn f() { loop { continue §'_; } }`,
	}},
	{rust.ClosureExpr, []string{
		`fn f() { «|| 1»; «|x| x + 1»; «|x: u8, y| -> u8 { x }»; «move || {}»; «async move |x| x»; }`,
		`fn f() { «for<'a> |x: &'a u8| x»; «static || {}»; «const || {}»; }`,
		`fn f() { «for <T> || {}»; «for<> || 1»; }`,
		`fn f() { «async gen |x| x»; «async gen move || {}»; async gen {}; }`,

		// `gen` can follow `for<...>` or `static`, and `const` needs `static` before a coroutine qualifier.
		`fn f() { let _ = «for<'a> gen || 1»; let _ = «static gen || 1»; let _ = «const static gen || 1»; let _ = «const static async || 1»; }`,
		`fn f() { let _ = const §«async || 1»; }`,
		`fn f() { let _ = for<'a> const §«async || 1»; }`,
		`fn f() { let _ = gen §«|| 1»; }`,
		`fn f() { g(«|x| x», «|| {}»); h(&«|x| x»); }`,
		`fn f() { let c = «|x| «|y| x + y»»; }`,

		// An optional operand can be a closure.
		`fn f() { return «|| {}»; let r = x.. «|| y»; loop { break «|| 1»; } a || b; }`,

		// The body extends as far as possible, unless the closure has a return type.
		`fn f() { «|x| x = 1»; «|| a as u8»; «|| a..b»; «|| a || b»; «|a| b | c»; «|| -> u8 { 1 }»(); }`,

		// A closure body can be an assignment to `_`; a closure binder can precede `||`.
		`fn f() { «|| _ = 0»; «for<'a> || ()»; }`,

		// At the start of a statement, `static` followed by `async` starts a static item.
		`fn f() { «static move || {}»; let c = «static async || {}»; let d = «static async move || {}»; }`,

		// A space can separate the bars of an empty parameter list.
		`fn f() { «#[a] || -> u8 { 1 }»; «| | 1»; }`,
		`fn f() { let val = !((«|(..):(_,_),__@_|__»)((&*"\\",'x'),{})=={&[..=..][..];}); }`,
		`fn f() { let dont = {«||the(i)»}; }`,
	}},
	{rust.ReturnExpr, []string{
		`fn f() { «return»; «return 1»; «return a + b»; }`,

		// A jump without an operand is a primary expression.
		`fn f() { let x = «return».f(); let y = !«return 1»; }`,
		`fn f() { match x { _ => «return» } }`,

		// A jump takes an operand whenever the next token can start one: `return (x)` returns `x`.
		`fn f() { «return -1»; «return *x»; «return &y»; «return (z)»; «return [w]»; «return <T>::C»; «return |x| x»; }`,
		`fn f() { «return» + 1; «return»?; «#[a] return -1»; «#[b] return» + 1; }`,

		`fn f() { «return {}»; «return <T>::C»; «return &x»; «return *x»; «return |x| x»; «return || x»; «return ..»; «return ..=x»; «return (x)»; «return [x]»; }`,
		`fn f() { «#[a] return {}»; «#[a] return <T>::C»; «#[a] return &x»; «#[a] return *x»; «#[a] return |x| x»; «#[a] return || x»; «#[a] return ..»; «#[a] return ..=x»; «#[a] return (x)»; «#[a] return [x]»; }`,

		// A jump with an operand absorbs everything to its right.
		`fn f() { «return a = b»; x + «return 1 + 2»; }`,
		`fn f() { «return a && b»; «return a != b»; «return a <= b»; «return a ^ b»; «return a << b»; «return a / b»; «return a % b»; }`,
		`fn f() { «return a &= b»; «return a |= b»; «return a ^= b»; }`,

		// A labeled loop is an operand like any other.
		`fn f() { «return 'a: loop {}»; }`,

		// Attributes can precede the operand.
		`fn f() { «return #[attr] 1»; }`,

		// A jump without an operand is an operand of its own, even in a condition or an argument list.
		`fn f() { let _x: bool = «return true»; g(«return»); while («return») { if («return») {} } }`,
		`fn f() { «return while !x.get() { x.set(true); }»; }`,

		// `<<` after an optional operand starts a nested qualified path; `become` and `k#offset_of` do not start one.
		`fn f() { «return <<T as A>::B as C>::D»; «return #[a] become g()»; «return #[a] k#offset_of(S, a)»; }`,
		`/*no expectations*/ fn f() { return << §1; }`,
		`/*no expectations*/ fn f() { return §become g(); }`,
		`/*no expectations*/ fn f() { return §k#offset_of(S, a); }`,
	}},
	{rust.BreakExpr, []string{
		`fn f() { loop { «break»; «break 'a»; «break 1»; «break 'a 1»; «break <<T as A>::B as C>::D»; } }`,
		`/*no expectations*/ fn f() { loop { break << §1; } }`,
		`fn f() { loop { «break -1»; «break 'a (x)»; «break» + 1; «#[a] break -1»; «#[b] break 'c -1»; «break a + b»; } }`,
		`fn f() { loop { «break {}»; «break <T>::C»; «break &x»; «break *x»; «break |x| x»; «break || x»; «break ..»; «break ..=x»; «break (x)»; «break [x]»; } }`,
		`fn f() { loop { «#[a] break {}»; «#[a] break <T>::C»; «#[a] break &x»; «#[a] break *x»; «#[a] break |x| x»; «#[a] break || x»; «#[a] break ..»; «#[a] break ..=x»; «#[a] break (x)»; «#[a] break [x]»; } }`,

		// In a condition, `break` takes no block.
		`fn f() { loop { if «break» {} if «break 'a» {} while «break» {} } }`,

		// In the head of `for` and `match`, `break` takes no block either.
		`fn f() { for i in «break» {} match «break» {} }`,

		// But a value that has started is an ordinary expression, so it can be a struct literal.
		`fn f() { loop { if «break S {}» {} match «break S {}» {} if «break» {} {} } }`,

		// After a label, `break` takes an operand, which can start with another label.
		`fn f() { 'b: loop { «break 'b 'c: loop {}»; «break 'b loop {}»; } }`,
		`fn f() { loop { «#[a] break»; «#[b] break 'c»; } }`,
	}},
	{rust.ContinueExpr, []string{
		`fn f() { loop { «continue»; «continue 'a»; «continue» << 1; } }`,
		`fn f() { loop { «#[a] continue»; «#[b] continue 'c»; } }`,
		`fn f() { loop { match («continue») { 1 => { }, _ => panic!("wat") } } }`,
	}},
	{rust.YieldExpr, []string{
		`fn f() { «yield»; «yield 1»; let x = «yield»; «yield <<T as A>::B as C>::D»; }`,
		`fn f() { «yield -1»; «yield» + 1; «#[a] yield -1»; «yield a + b»; }`,
		`fn f() { «yield {}»; «yield <T>::C»; «yield &x»; «yield *x»; «yield |x| x»; «yield || x»; «yield ..»; «yield ..=x»; «yield (x)»; «yield [x]»; }`,
		`fn f() { «#[a] yield {}»; «#[a] yield <T>::C»; «#[a] yield &x»; «#[a] yield *x»; «#[a] yield |x| x»; «#[a] yield || x»; «#[a] yield ..»; «#[a] yield ..=x»; «#[a] yield (x)»; «#[a] yield [x]»; }`,
		`fn f() { «#[a] yield»; }`,
	}},
	{rust.YeetExpr, []string{
		`fn f() { «do yeet»; «do yeet 1»; «do yeet -1»; «do yeet» + 1; yeet; «do k#yeet»; «do k#yeet 1»; }`,
		`fn f() { «#[a] do yeet -1»; «do yeet a + b»; «do yeet <<T as A>::B as C>::D»; }`,
		`fn f() { «do yeet {}»; «do yeet <T>::C»; «do yeet &x»; «do yeet *x»; «do yeet |x| x»; «do yeet || x»; «do yeet ..»; «do yeet ..=x»; «do yeet (x)»; «do yeet [x]»; }`,
		`fn f() { «#[a] do yeet {}»; «#[a] do yeet <T>::C»; «#[a] do yeet &x»; «#[a] do yeet *x»; «#[a] do yeet |x| x»; «#[a] do yeet || x»; «#[a] do yeet ..»; «#[a] do yeet ..=x»; «#[a] do yeet (x)»; «#[a] do yeet [x]»; }`,
		`fn f() { «#[a] do yeet»; }`,
	}},
	{rust.BecomeExpr, []string{
		`fn f() { «become g()»; «become a + b»; «become «become g()»»; «become k#offset_of(S, a)»; let _ = S { ..«become g()» }; if x {} «become h()»; }`,
	}},
	{rust.LetExpr, []string{
		`fn f() { if «let Some(x) = y» {} while «let A = b» && «let C = d» {} }`,

		// Let chains.
		`fn f() { if a && «let Some(b) = c» && d {} }`,
		`fn f() { match x { y if «let Some(z) = w» => {} } }`,

		// The scrutinee binds tighter than `&&`, but not tighter than a comparison.
		`fn f() { if «let A = a == b» && «let B = c» {} }`,
		`fn f() { if a && b && «let C = c» {} while «let Some(x) = it.next()» {} }`,

		// A `let` is an operand of `&&` at the top of a condition and nothing else: `||`, ranges,
		// assignments and other operators cannot apply to it, and it cannot be their operand.
		// (After a misplaced `let`, the parser resumes with a let statement.)
		`/*no expectations*/ fn f() { if let x = 1 §..2 {} }`,
		`/*no expectations*/ fn f() { if let x = a §= b {} }`,
		`/*no expectations*/ fn f() { if let x = §let y = z {} §}`,
		`/*no expectations*/ fn f() { if 1 + §let x = y {} §}`,
		`/*no expectations*/ fn f() { if a == §let x = y {} §}`,
		`/*no expectations*/ fn f() { if a = §let x = y {} §}`,
		`/*no expectations*/ fn f() { match a { _ if 1 + §let x = y => {} } }`,
		`/*no expectations*/ fn f() { if a || §let x = y {} §}`,
		`/*no expectations*/ fn f() { if let x = y §|| z {} }`,
		`fn f() { if «let x = y» && a §|| b {} }`,
		`/*no expectations*/ fn f() { if a || b && §let x = y {} §}`,
	}},
	{rust.PrefixExpr, []string{
		`fn f() { «-a»; «!b»; «*c»; «- «-d»»; «-e.f()»; «!g?»; }`,
		`fn f() { «#[attr] -x»; «#[attr] *y»; «#[attr] !z»; }`,

		// Prefix operators bind weaker than postfix ones and tighter than everything else.
		`fn f() { «-a» * b; «!c.d?»; «*e» = f; «-1.max(2)»; «*&i»; &«*j»; }`,
		`fn f() { «*«*&1»»; «!«!true»»; «-«-1»»; }`,
		`/*no expectations*/ fn f() { -{}§[0]; }`,
		`/*no expectations*/ fn f() { - -{}§(1); }`,
		`fn f() { 1 + «*&2» + 3; «*&1» as u64; «*x(1)»; «-1»..2; }`,

		// A prefix operator applies to a range that starts with `..`, which takes the operators to
		// its right: `-..5 + 1` is `-(..(5 + 1))`, while `-.. + 1` adds 1 to `-(..)`.
		`fn f() { «-..5»; «!..5»; «*..5»; «-..» + 1; «-..5 + 1»; «-..» = 3; }`,
	}},
	{rust.RefExpr, []string{
		`fn f() { «&a»; «&mut b»; «&raw const c»; «&raw mut d»; «&k#raw const c»; «&k#raw mut d»; «&«&e»»; «&mut «&f»»; }`,
		`fn f() { «#[a] &b»; «#[a] &mut c»; «#[a] &raw const d»; «#[a] &raw mut e»; }`,
		`/*no expectations*/ fn f() { let §k#raw = 1; }`,

		// `raw` is a weak keyword.
		`fn f() { let raw = 1; «&raw»; }`,

		// A borrow applies to a range that starts with `..`.
		`fn f() { «&..»; «&mut ..x + 1»; «&x»..y; }`,

		// An `&&` that cannot be an operator is two borrows.
		`fn f() { a && «&b»; «&«&c»»; a&&«&b»; }`,

		// After a path, `&&` is an operator, even after `union` at the start of a statement,
		// where a name would start a union item.
		`fn f() { union && x; union && «&y»; }`,

		// `&raw` followed by a field is a borrow of the field of `raw`.
		`fn f() { let _ = «&raw.0»; let _ = «&mut «&f()»»; }`,

		// At the start of a statement, a block-like expression ends it, and `&` starts a borrow.
		`fn f() { if true { 10u32; } else { 20u32; } «&x» }`,

		// `&&` splits into borrows wherever it cannot be an operator.
		`fn f() { let _: & & usize = «&«&1»»; let _: &&&usize = «& «& «& 1»»»; let _ = «& «&«&1»»»; }`,

		// An optional operand starts with `&&` too, so these return and break double borrows.
		`fn f() { return «&«&x»»; loop { break «&«&y»»; } 'a: loop { break 'a «&«&z»»; } }`,

		// At the start of a statement or a match arm body, a block-like operand of a prefix
		// operator ends the operand, unless `.` or `?` follows; the prefix expression itself can
		// be continued.
		`fn f() { «&{}» - 1; «&{}.f()(1)»; «&{}?»; x = «&{}(1)»; }`,
		`/*no expectations*/ fn f() { &{}§(1); }`,
		`/*no expectations*/ fn f() { &mut {}§[0]; }`,
		`/*no expectations*/ fn f() { match x { _ => &{}§(1), } }`,
	}},
	{rust.BinExpr, []string{
		`fn f() { «a + «b * c»»; ««d - e» - f»; «««g == h» && i» || j»; «k = «l = m»»; «n += 1»; «o >>= 2»; ««p << q» >> r»; }`,
		`fn f() { «a < b»; «c > d»; «e <= f»; «g >= h»; «i != j»; ««k & l» | «m ^ n»»; ««o % p» / q»; }`,

		// Glued operators stay glued where the parser accepts them.
		`fn f() { «x = «y >= z»»; «v = «w >> 1»»; }`,
		`fn f() { «a - -b»; «a << «b + c»»; ««a & b» == c»; «a | «b ^ «c & d»»»; ««a && b» || «c && d»»; }`,

		// `&&` and `<<` after a path are operators, even after `union` at the start of a
		// statement, where a name would start a union item.
		`fn f() { «union && x»; «union << 1»; }`,

		// Inside an expression, a block-like expression is an operand like any other.
		`fn f() { let y = «if a {1} else {2} - 1»; }`,

		// Async blocks are not block-like.
		`fn f() { «async {} - 1»; }`,

		// `<-` is not an operator.
		`fn f() { «a<-b»; }`,

		// Outside the first position of a statement, a block is an ordinary operand.
		`fn f() { «v = «{1}&2»»; let _ = «{1} & 2»; }`,

		// Without a turbofish, `<` and `>` compare.
		`fn f() { let _ = («the<guardian», «stands>(resolute)»); }`,

		// Every compound assignment operator.
		`fn f() { «a -= 1»; «a *= 2»; «a /= 3»; «a %= 4»; «a &= 5»; «a |= 6»; «a ^= 7»; «a <<= 8»; «a >>= 9»; }`,

		// Assignments compare like other operands when parenthesized.
		`fn f() { let _y = «(«_x = 0») == («_x = 0»)»; let _a = «(«_x += 0») == («_x = 0»)»; let _b = («assert!(true) == («println!() == (return 0)»)»); }`,

		// Assignments are right associative and bind weaker than everything else.
		`fn f() { «a = «b += «c -= d»»»; «a = «b *= «c /= «d %= e»»»»; «a = «b <<= «c >>= d»»»; ««a + b» = «c += ««d * e» = f»»»; }`,

		// Blocks are operands anywhere but at the start of a statement.
		`fn f() { let v2 = «1 + «{ 2 } * { 3 }»»; let v9 = { «1 + «if «1 > 2» { 1 } else { 2 } * { 3 }»» }; }`,
	}},
	{rust.CastExpr, []string{
		`fn f() { «a as u8»; ««b as u8» as u16»; «-c as i32»; «d as *const u8»; «e as &dyn Tr»; }`,

		// After `as`, `<` starts generic arguments.
		`fn f() { «a as Vec<u8>»; «b as a::B<u8>»; }`,

		// `as` binds tighter than binary operators and weaker than prefix ones.
		`fn f() { a + «b as u8»; «&d as *const u8»; «!e as bool»; }`,

		// `<=` after a cast is a comparison; only `<` starts generic arguments.
		`fn f() { «81 as i8» + 1; «79 as i16» - 1; «0x36 as u8» <= 0x37; }`,

		// `!=` after a cast is a comparison.
		`fn f() { if «1.0f32.floor() as i64» != «1.0f32.floor() as i64» {} }`,

		// A parenthesized type ends a cast like any other.
		`fn f() { «3 as (usize)» * 3; «3 as usize» + 3; }`,

		// After a type path in a cast, `<<` splits to start generic arguments, not a shift.
		`fn f() { «x as Box<<T as Tr>::A>»; «x as Box<u8>» << 1; «x as (u8)» << 1; «x as !» << 1; }`,
		`/*no expectations*/ fn f() { let _ = x as T << §1; }`,
		`/*no expectations*/ fn f() { let _ = x as *const u8 << §1; }`,
		`/*no expectations*/ fn f() { let _ = x as fn() -> u8 << §1; }`,
	}},
	{rust.RangeExpr, []string{
		`fn f() { «a..b»; «c..»; «..d»; «..»; «e..=f»; «..=g»; }`,

		// The end of a range cannot be a block in a condition.
		`fn f() { for x in «0..» {} for y in «..z» {} if «a..b == c» {} }`,
		`fn f() { let h = &«..»; let i = &«..=j»; }`,

		// An operand starts after `..` wherever it can, even with a prefix operator.
		`fn f() { «a..-1»; «..-2»; «b..*c»; «..&d»; «e..<T>::C»; «f.. «..g»»; }`,
		`fn f() { x = «a..-1»; x = «b..*c»; x = «d.. «..»»; x = «e.. «..=f»»; x = «g..|x| x»; return «h..|| x»; }`,
		`fn f() { x = «..-1»; x = «..*c»; x = «..<T>::C»; x = «..{}»; x = «.. «..=f»»; x = «..|x| x»; return «..|| x»; }`,

		// A range binds weaker than `||` and tighter than `=`. A range that starts with `..` takes
		// the operators to its right.
		`fn f() { «a || b..c»; d = «e..f»; g + «..h + i»; }`,

		// Ranges bind weaker than arithmetic and stronger than nothing else here.
		`fn f() { let x = «1+3..4+5»; let y = «a.foo..a.bar()»; let z = «[1]..[2]»; for _ in «2+4..10-3» {} }`,

		// A range ends before `]` and before the block of a match.
		`fn f() { xs[«..»]; xs[«1..»]; match «1..» { _ => () } match «a.b()..S» { _ => () } }`,

		// Attributes can precede a range that starts with `..`.
		`fn f() { «#[a] ..x»; }`,

		// A range is never the left operand of an operator or a cast.
		`/*no expectations*/ fn f() { 1.. §+ 2; }`,
		`/*no expectations*/ fn f() { 1.. §as u8; }`,
		`fn f() { «..» §as u8; }`,
		`/*no expectations*/ fn f() { 1.. §== 2; }`,
		`fn f() { «..» §+ 1; }`,
		`fn f() { «a..b» §= c; }`,
		`fn f() { «..x» §= y; }`,
		`fn f() { «a..b» §+= c; }`,

		// So `&&` and `||` after an open range start its end: `1.. && x` is `1..(&(&x))`.
		`fn f() { «1.. && true»; a = «1.. && b»; «1.. || true»; }`,

		// Inside an operand, a range that starts with `..` is an ordinary operand.
		`fn f() { a == «..b»; a == «..» + b; a + «.. «..b»»; }`,

		// At the start of a statement, a block-like end of a range ends the range, unless `.` or
		// `?` follows.
		`fn f() { «x..{}»; «..{}.f()»; y = «x..{} - 1»; }`,
		`fn f() { «x..{}» §- 1; }`,
		`/*no expectations*/ fn f() { ..{}§(1); }`,

		// A cast binds tighter than a range.
		`fn f() { «0 as usize ..»; «1 + 2 as usize ..»; }`,

		// A full range can be the scrutinee of a match.
		`fn f() { match «..» { } }`,

		// A range that starts with `..` can be the operand of another one.
		`fn f() { «.. «.. «..»»»; «..=«..=«.. «..»»»»; }`,

		// In destructuring assignments, `..` is a range expression.
		`fn f() { (b, a, «..») = (a, b); (_) = «..»; Some(«..») = Some(0); [a, «..», b] = [1, «..», 2]; }`,

		// `<<` after `..` starts a nested qualified path; `become` and `k#offset_of` do not end a range.
		`fn f() { let _ = «a..<<T as A>::B as C>::D»; }`,
		`/*no expectations*/ fn f() { let _ = a.. << §1; }`,
		`/*no expectations*/ fn f() { let _ = 0..§become g(); }`,
		`/*no expectations*/ fn f() { let _ = 0..=§become g(); }`,
		`/*no expectations*/ fn f() { let _ = 0..§k#offset_of(S, a); }`,
	}},
	{rust.MethodCallExpr, []string{
		`fn f() { «a.b()»; «c.d::<u8>(1, 2)»; ««e.f()».g()»; «h.0.i()»; «x.foo::(u8)()»; «x.foo::(..)()»; }`,
		`/*no expectations*/ fn f() { x.foo::(u8) §-> u8(); }`,

		// Attributes belong to the outermost expression, including on block-like receivers.
		`fn f() { «#[a] x.y()»; «#[a] match x {}.f()»; «#[a] {}.f()»; «#[a] m! {}.f()»; }`,

		// Block-like statements continue with `.`.
		`fn f() { «if a {} else {}.b()»; «match c {}.d()»; }`,

		// An integer followed by a dot and a name is a receiver.
		`fn f() { «1.max(2)»; «1.0.max(2.0)»; «x.0.max(1)»; }`,

		// A method name can start with an underscore after an integer.
		`fn f() { «42._method_on_numbers()»; }`,
	}},
	{rust.FieldExpr, []string{
		`fn f() { «a.b»; ««c.d».e»; «f.0»; ««g.0».1»; «h().i»; «self.j»; }`,

		// A float after a dot is split into tuple fields, including unsigned exponents; suffixes are rejected.
		`fn f() { ««x.0».1» = 2; «««y.1».2».3»; «x.0e1»; ««x.0».1e1»; }`,
		`/*no expectations*/ fn f() { let _ = x.§0u8; }`,
		`/*no expectations*/ fn f() { let _ = x.§0e+1; }`,
		`/*no expectations*/ fn f() { let _ = x.§0.1f32; }`,
		`/*no expectations*/ fn f() { let _ = S { §0u8: 1 }; }`,
		`/*no expectations*/ fn f() { let _ = S { §0e1: 1 }; }`,

		// In 2015, `await` is a field.
		`//@ edition:2015
fn f() { «x.await»; }`,

		// Path keywords can be field names.
		`fn f() { «x.self»; «x.Self»; ««x.0». bar»; }`,

		// Attributes in front of a field access belong to it.
		`fn f() { «#[a] x.y»; «#[b] x.0»; }`,
	}},
	{rust.AwaitExpr, []string{
		`fn f() { «a.await»; «b().await»?; ««c.await».await»; }`,

		// `.await` applies to tuple fields and calls, and spaces around the dot do not matter.
		`fn f() { «x.0.await»; «x.0().await»?.hello(); «x.0.0.await»; «x.0. await»; }`,
		`fn f() { «#[a] x.await»; }`,
	}},
	{rust.TryExpr, []string{
		`fn f() { «a?»; ««b()?»?»; «c.d()?».e; }`,

		// Attributes belong to the outermost expression.
		`fn f() { «#[attr] x.y()?»; }`,

		// Attributes in an operand belong to its outermost expression.
		`fn f() { («#[a] lhs?» + #[b] rhs.await) }`,
		`fn f() { #[A] { «#[B] bar!()?» } #[C] &(); «#[D] {}?» }`,
	}},
	{rust.CallExpr, []string{
		`fn f() { «a()»; «b(1, 2,)»; ««c()»()»; «d::e::<u8>()»; «(f)()»; «g.0()»; }`,
		`fn f() { «#[attr] g()»; let _ = «#[a] if x {}()»; }`,

		// A field that holds a closure is called through parentheses.
		`fn f() { «(a.b)()»; c.d(); }`,

		// Calls chain, and a qualified path can be an argument.
		`fn f() { «««f()»(1)»(1, 2,)»; «g(«<Foo>::func()»)»; }`,
		`fn f() { «f::<isize,>(0,)»; «Bar::f(0,)»; }`,
	}},
	{rust.ArgList, []string{
		`fn f() { a«()»; b«(1, 2,)»; c.d«(e)»; }`,
	}},
	{rust.IndexExpr, []string{
		`fn f() { «a[0]»; ««b[1]»[2]»; «c.d[e..f]»; }`,
		`fn f() { «#[attr] x[0]»; let _ = «#[a] match x {}[0]»; }`,

		// Indexing binds tighter than prefix operators.
		`fn f() { -«x[0]»; &«y[1]»; «z()[2]»; }`,
	}},
}

func TestParser(t *testing.T) {
	var s rust.TokenStream
	var p rust.Parser

	seen := map[rust.NodeType]bool{}
	ctx := context.Background()
	for _, tc := range parseTests {
		seen[tc.nt] = true
		for _, input := range tc.inputs {
			edition, err := lexerEdition(input)
			if err != nil {
				t.Fatal(err)
			}
			test := parsertest.New(t, tc.nt.String(), input)
			onError := func(se rust.SyntaxError) bool {
				test.ConsumeError(t, se.Offset, se.Endoffset)
				return true
			}
			listener := func(nt rust.NodeType, offset, endoffset int) {
				if offset == endoffset && nt != rust.SourceFile {
					t.Errorf("empty %v at %d in `%s`", nt, offset, test.Source())
				}
				if nt == tc.nt {
					test.Consume(t, offset, endoffset)
				}
			}
			s.Init(test.Source(), listener)
			s.SetEdition(edition)
			p.Init(onError, listener)
			err = p.Parse(ctx, &s)
			if err == nil {
				listener(rust.SourceFile, 0, len(test.Source()))
			}
			test.Done(t, err)
		}
	}
	for n := rust.NodeType(1); n < rust.NodeTypeMax; n++ {
		if !seen[n] {
			t.Errorf("%v is not tested", n)
		}
	}
}

// TestSyntaxErrorLine checks the line reported for a syntax error, also where the token stream
// has read past the broken token (after `::`, to tell a turbofish from a path separator).
func TestSyntaxErrorLine(t *testing.T) {
	tests := []struct {
		input string
		line  int
	}{
		{"fn f() {\n\n  x y\n}", 3},
		{"struct ::\n\n\n;", 1},
		{"fn f() {\n    let x = 1 ::\n\n\n    bar;\n}", 2},
		{"fn f() { a::\n<b>\n; ::\nc d }", 4},
	}
	var s rust.TokenStream
	var p rust.Parser
	for _, tc := range tests {
		s.Init(tc.input, func(rust.NodeType, int, int) {})
		p.Init(rust.StopOnFirstError, func(rust.NodeType, int, int) {})
		err := p.Parse(context.Background(), &s)
		se, ok := err.(rust.SyntaxError)
		if !ok {
			t.Errorf("Parse(%q) = %v, want a syntax error", tc.input, err)
			continue
		}
		if se.Line != tc.line {
			t.Errorf("Parse(%q) reports line %d, want %d", tc.input, se.Line, tc.line)
		}
	}
}

// TestNodeOrder checks that nodes are reported in post-order, children before their parent and
// siblings from left to right: the end offsets of the reported nodes never decrease.
func TestNodeOrder(t *testing.T) {
	var s rust.TokenStream
	var p rust.Parser
	ctx := context.Background()
	for _, tc := range parseTests {
		for _, input := range tc.inputs {
			edition, err := lexerEdition(input)
			if err != nil {
				t.Fatal(err)
			}
			test := parsertest.New(t, tc.nt.String(), input)
			src := test.Source()
			var last rust.NodeType
			var lastEnd int
			listener := func(nt rust.NodeType, offset, endoffset int) {
				if endoffset < lastEnd {
					t.Errorf("%v at %d..%d is reported after %v ending at %d in `%s`", nt, offset, endoffset, last, lastEnd, src)
				}
				last, lastEnd = nt, endoffset
			}
			s.Init(src, listener)
			s.SetEdition(edition)
			p.Init(func(rust.SyntaxError) bool { return true }, listener)
			p.Parse(ctx, &s)
		}
	}
}

const parserBenchmarkCode = `
//! A small cache with expiring entries.

use std::collections::HashMap;
use std::hash::Hash;
use std::time::{Duration, Instant};

/// An entry and the moment it expires.
#[derive(Debug, Clone)]
struct Entry<V> {
    value: V,
    expires: Instant,
}

pub struct Cache<K, V> {
    entries: HashMap<K, Entry<V>>,
    ttl: Duration,
}

impl<K: Eq + Hash + Clone, V: Clone> Cache<K, V> {
    pub fn new(ttl: Duration) -> Self {
        Self { entries: HashMap::new(), ttl }
    }

    pub fn get(&mut self, key: &K) -> Option<V> {
        match self.entries.get(key) {
            Some(e) if e.expires > Instant::now() => Some(e.value.clone()),
            Some(_) => {
                self.entries.remove(key);
                None
            }
            None => None,
        }
    }

    pub fn insert(&mut self, key: K, value: V) -> Option<V> {
        let expires = Instant::now() + self.ttl;
        self.entries.insert(key, Entry { value, expires }).map(|e| e.value)
    }

    pub fn retain<F>(&mut self, mut f: F)
    where
        F: FnMut(&K, &V) -> bool,
    {
        let now = Instant::now();
        self.entries.retain(|k, e| e.expires > now && f(k, &e.value));
    }
}

pub trait Weigh {
    fn weight(&self) -> usize { 1 }
}

impl<V: AsRef<[u8]>> Weigh for Entry<V> {
    fn weight(&self) -> usize {
        self.value.as_ref().len().max(1)
    }
}

fn total<'a, I>(items: I) -> usize
where
    I: IntoIterator<Item = &'a dyn Weigh>,
{
    let mut sum = 0;
    for (i, item) in items.into_iter().enumerate() {
        if let Some(w) = item.weight().checked_mul(i + 1) {
            sum += w;
        } else {
            return usize::MAX;
        }
    }
    sum
}
`

func BenchmarkParser(b *testing.B) {
	var s rust.TokenStream
	var p rust.Parser
	listener := func(rust.NodeType, int, int) {}
	ctx := context.Background()
	p.Init(rust.StopOnFirstError, listener)
	for i := 0; i < b.N; i++ {
		s.Init(parserBenchmarkCode, listener)
		if err := p.Parse(ctx, &s); err != nil {
			b.Fatal(err)
		}
	}
	b.SetBytes(int64(len(parserBenchmarkCode)))
}
