package js_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/inspirer/textmapper/parsers/js"
	"github.com/inspirer/textmapper/parsers/js/ast"
	"github.com/inspirer/textmapper/parsers/parsertest"
)

var parseTests = []struct {
	dialect js.Dialect
	nt      js.NodeType
	inputs  []string
}{
	{js.Javascript, js.SingleLineComment, []string{
		` «// abc»
		  «// abc2»
		  var i = 1;     «// 8»
		  «// abc2»`,

		// Annex B: in scripts, "<!--" starts a comment, and so does "-->" as the first token of
		// a line (multi-line comments with line breaks count as line breaks).
		"/*asscript*/ «--> first line»\n x = 1; «<!-- c»\n y = a «<!--b»\n «-->c»\n /*\n*/ «-->d»\n z;",
		"/*asscript*/ x = a\r«-->c»\u2028«-->d»\n /**/ «-->e»\n f;",
		// They end at any line terminator, but not at other characters with similar encodings.
		"/*asscript*/ «<!-- a»\r b; «<!-- c \u2013\u22a8 c»\u2028 d; «<!-- e»\u2029 f;",
	}},
	{js.Javascript, js.MultiLineComment, []string{
		`const a «/* te ** / st */» = 5;`,
		`var a = 5;  «/* abc */»`,
	}},
	{js.Javascript, js.IdentExpr, []string{
		`/*asscript*/ «await»(«x»);`,
		`«a» = «a» + 5;`,
		`«a».foo = «a»[5];`,
		`«let» = 5;`,
		`«let».x; «let»(); «let»++; «let» in «x»; «let» + 1; «x» = «let»[0];`,
		`for («async» of «foo») {}`,

		// soft keywords
		`let x = «private»;`,
		`let x = «interface»;`,
		`let x = «private»;`,
		`let x = «protected»;`,
		`let x = «public»;`,
		`let x = «satisfies»;`,
		`let x = «as»;`,
		`let x = «assert»;`,
		`let x = «asserts»;`,
		`let x = «from»;`,
		`let x = «get»;`,
		`let x = «set»;`,
		`let x = «static»;`,
		`let x = «target»;`,
		`let x = «accessor»`,

		// A line break after async does not force ASI inside expressions or before member access
		// (both V8 and tsc treat async as an identifier here).
		`const x = («async»
		 ); «f»(«async»
		 ); «async»
		 .x;`,
	}},
	{js.Javascript, js.ReferenceIdent, []string{
		`/*no expectations*/ const a = 15;`,
		`/*no expectations*/ var b = 7;`,
		`var e = «aa»;`,
		`var e = «let»;`,
		`var e = «out»;`,
		`for (; «b» < «a»; «b»++) { };`,
		`/*no expectations*/ var c = (function() {})();`,

		// V8 runtime functions.
		`let a = «%StringBuilderConcat»(«parts», «len» + 1, "")`,

		// IdentifierName rules
		`const a = {cc: 5}.«cc»;`,
		`import {«a» as b} from './Test1';`,
		`import {«a»} from './Test1';`,
		`export {«a», «b» as c} from "aa/bb"`,

		// async, yield, of
		`for («async» of [1,2,3]) { «console».«log»(«async»); }`,
		`for («yield» of [1,2,3]) { «console».«log»(«yield»); }`,
		`for(var a /*binding*/ = (async/*kw*/ of/*binding*/=>5)(); «a» != null; «a» = null) {
		    «a».«then»(of/*binding*/=>«console».«log»(«of»)); 0;
		 }`,
		`/*no expectations*/ for(async of=>5;;) {}`,
		`@«a».«default» class a{}`,
		`function assert(actual: «f».«default», a: any): asserts «actual» is «foo» {}`,
		`function foo(a) : typeof «a».«b».«c» {}`,
		`class A { isFoo(): «this» is «T» }`,
	}},
	{js.Javascript, js.NameIdent, []string{
		`const «a» = 15;`,
		`var «b» = 7;`,
		`var «e» = aa;`,
		`/*no expectations*/ for (; b < a; b++) { }`,
		`var «c» = (function() {})();`,
		`import {a as «b»} from './Test1';`,
		`class «A» {
		   [«a»:string] : int;
		   [«key»:number] : string;
		 }`,
		`class «A» { get «#someValue»() { return 1; } }`,

		// IdentifierName rules
		`const «a» = {«cc»: 5}.cc;`,
		`export {«a», b as «c»} from "aa/bb"`,

		// Catch parameter
		`try {} catch («e») {
		   throw e
		 }`,

		`var «x»: {«new»: number }`,
	}},
	{js.Javascript, js.LabelIdent, []string{
		`«A»: for (;;) {continue «A»; }`,
		`«out»: for (;;) {continue «out»; }`,
		`«abstract»: for (;;) { break «abstract»; }`,
		`«constructor»: for (;;) { break «constructor»; }`,
		`break «B»;`,
	}},
	{js.Javascript, js.This, []string{
		`const c = «this».e;`,
		"`ab${ «this» }${ «this» }c`",
		`function assert(actual: any): asserts «this» is number {}`,
	}},
	{js.Javascript, js.ThisExpr, []string{
		`const c = «this».e;`,
		"`ab${ «this» }${ «this» }c`",
	}},
	{js.Javascript, js.Regexp, []string{
		`«/abc/i».test('aaa')`,
		`1 / ++«/^[a-z]+\//ii».lastIndex`,
		`var a = «/abc/g», b = («/abc/g»)`,
		`var a = {regexp: «/abc/g»}`,

		// After ')', '}', await and yield, a slash starts a regular expression only where an
		// operand is expected.
		`if (a) «/re/».test(b); if (a) «/=re/».test(b);`,
		// It starts one after the keywords that an operand follows.
		`delete «/a/»; void «/a/»; b instanceof «/a/»; b in «/a/»; do «/a/».b; while (0);`,
		`if (b) c; else «/a/».test(b); switch (b) { case «/a/»: throw «/a/»; }`,
		`class A extends «/re/» {} x = class extends «/re/» {};`,
		`{} «/re/g».test(b)`,
		`await «/x.y/g»;`,
		`function* g() { yield «/re/»; }`,
		`/*no expectations*/ x = {} / a / g; x = function() {} / 2 / 1; x = (a) / 2 / 1;`,
		`/*no expectations*/ /*asscript*/ await / 2 / 1;`,

		// Both V8 and tsc lex '/' as a regex after export default, for-of's of, and statements
		// ended by ASI (break, continue, debugger, import, export).
		`export default «/abc/g»;`,
		`for (const x of «/abc/g») {}`,
		`for (;;) { break
		 «/abc/g» } for (;;) { continue
		 «/abc/g» }`,
		`debugger
		 «/abc/g»`,
		`import "a"
		 «/abc/g»`,
		`import {x} from "a"
		 «/abc/g»`,
		`export {x} from "a"
		 «/abc/g»`,

		// After '++', '--' and '!', the parser decides whether an operand or an operator follows.
		`if (x) ++«/re/».lastIndex; if (x) --«/re/».lastIndex; x = !«/re/».test(s);`,
		"/*no expectations*/ x = y++ / 2 / 1; x = `a\nb`++ / 2 / 1;",
	}},
	{js.Javascript, js.Parenthesized, []string{
		`c = «(1+2)»;`,
		`x = a ? «(b)» : c => d; switch (x) { case «(y)»: z => 1; }`,
	}},
	{js.Javascript, js.Literal, []string{
		`c = «1» | a[«2»] | «true» | «false» | «1e4»;`,

		// 055 is parsed as an octal literal in 055.5
		`«055»§.5`,
		`«059.5»`,
		`«09.9»`,
		`«011»`,

		// parse as expr
		` «1»+«"a"» /*asexpr*/ `,

		`«123n»`,
	}},
	{js.Javascript, js.ArrayLiteral, []string{
		`c = «[4]».concat(«[1, 2, 3]»);`,
	}},
	{js.Javascript, js.NoElement, []string{
		`c = [4,«,»«,»«,» ...a];`,
		`let [«,» [A],«,»«,» {a},«,»] = y;`,
	}},
	{js.Javascript, js.SpreadElement, []string{
		`c = [4,,,, «...a»];`,
	}},
	{js.Javascript, js.ObjectLiteral, []string{
		`(«{}»);`,
		`a = «{}»;`,
		`for (let {} of «{}»);`,
		`a = «{a: [], c: 1}»;`,
		`a = «{a: «{}»,}»;`,
		`a = foo(«{name,text}»);`,
	}},
	{js.Javascript, js.ShorthandProperty, []string{
		`{} ({«a»,b: 1 in {}, f() {}, });`,

		// Shorthand properties with an initializer turn object literals into patterns.
		`({ «a = 1», «b» } = obj); [{ «c = 2» }] = arr; for ({ «d = 3» } of x);`,
		// Elsewhere, they are left to a later pass.
		`{a=b;} ({«a = b»}); let a = {«b = 5»};`,
	}},
	{js.Javascript, js.Property, []string{
		// Keywords with line break rules are names here.
		"x = {«return\n: 1»}; y = {«throw\n: 2»};",
		`{} ({a,«b: 1 in {}», f() {}, });`,
		"console.log(`${Object.keys({a,«b: a/a», «c: /abc/g»})}`)",
	}},
	{js.Javascript, js.LiteralPropertyName, []string{
		`{} ({a,«b»: 1 in {}, «f»() {}, get «d»() { return 1;}});`,
		`{} ({* «d»() { yield 1;}});`,
		`class A { «#createdBy»; }`,
	}},
	{js.Javascript, js.ComputedPropertyName, []string{
		`{} ({* «["a"+i]»() { yield 1;}});`,
	}},
	{js.Javascript, js.Initializer, []string{
		`({a «= b», yield «= {yield}»});`,
		`var a «= 4», b «=[]»;`,
	}},
	{js.Javascript, js.TemplateLiteral, []string{
		"print «`abc`»",
		"«`ab${ expr }${ expr2 }c`»",
		"var a = «`Method call: \"${foo({name,text})}\"`»",
	}},
	{js.Javascript, js.NoSubstitutionTemplate, []string{
		"print «`abc`»",
		"print `ab${«``»}c`", // we also parse nested template literals

		// While recovering:
		"a.§«``» b; foo()",
		"a. §. «``» b; foo()",
	}},
	{js.Javascript, js.TemplateHead, []string{
		"print «`ab${»123}c`",
		"print «`ab${» «`as${»q}p`}c`", // we also parse nested template literals
	}},
	{js.Javascript, js.TemplateMiddle, []string{
		"/*no expectations*/ print `a${123}bc`",
		"print `a${123«}${»234}bc`",
		"print `a${123«}abc${»234}bc`",
		"print `a${12«}abc1${»3«}abc2${»234}bc`",
	}},
	{js.Javascript, js.TemplateTail, []string{
		"print `a${123«}bc`»",
	}},
	{js.Javascript, js.TaggedTemplate, []string{
		"«tpl`ab${ expr }${ expr2 }c`»",
		"«tpl?.foo`ab${ expr }${ expr2 }c`»",
	}},
	{js.Javascript, js.OptionalTaggedTemplate, []string{
		"«tpl?.`abc`»",
	}},
	{js.Javascript, js.IndexAccess, []string{
		"«a.continue\n[0]»;",
		"class A { x = «a.async\n[b]»; y = «async\n[b]»; }",
		"«async\n[0]»;",
		`«super[10]»();`,
		`«super()[10]»();`,
		`«s.a()[10]»();`,
		`««s.a()[10]»[10]»();`,
		`««s?.a()[10]»[10]»();`,

		// parse as expr
		` «a[10]» /*asexpr*/ `,
	}},
	{js.Javascript, js.OptionalIndexAccess, []string{
		`«foo?.[10]»();`,
		`««s?.a()?.[10]»?.[10]»();`,
	}},
	{js.Javascript, js.PropertyAccess, []string{
		// A keyword after a dot is a property name, whatever its line break rules.
		"x = ««a.return»\n.b»;",
		`for (««let.a».b» in b);`,
		`«a.b»();`,
		`«a().b»();`,
		`«a().#b»();`,
		`«a()[10].b»();`,
		`«super.me»();`,
		`«foo?.foo.bar»();`,
		`«foo?.foo.#bar»();`,
		`«import.meta.bar»();`,
	}},
	{js.Javascript, js.OptionalPropertyAccess, []string{
		`«foo?.foo»();`,
		`«««s?.a»()?.foo»?.bar»();`,
	}},
	{js.Javascript, js.SuperExpr, []string{
		`«super».me();`,
	}},
	{js.Javascript, js.NewExpr, []string{
		`«new A»;`,
		`«new A.b[10]»;`,
		`«new A()»;`,
		`«new A.b[10]()».a();`,
		`«new A.b[10]()»[10];`,

		// parse as expr
		` «new A» /*asexpr*/ `,
		` «new A()» /*asexpr*/ `,
	}},
	{js.Javascript, js.NewTarget, []string{
		`«new.target»;`,
	}},
	{js.Javascript, js.ImportMeta, []string{
		`«import.meta»;`,
		`x = «import.meta».url; new «import.meta».ctor();`,

		// Phase imports call import.defer and import.source.
		`«import.defer»("x"); «import.source»("y");`,
	}},
	{js.Javascript, js.CallExpr, []string{
		"x = «a.return\n(1)»; «a.break\n(x)»;",
		`«a()»;`,
		`«let()»;`,
		`«super(123)»;`,
		`«aa[123]()»;`,
		`««aa()».bbb()»;`,
		`««aa()»()»;`,
		`««aa()»[123]()»;`,
		`««super()»[123]()»;`,
		`««let()»[123]()»;`,
		`««super()»()»;`,
		`«a?.()()»;`,

		// Both V8 and tsc parse async followed by a line break and '(' as a call expression
		// (only an async arrow rejects a line break after async).
		`x = «async
		 (1)»; «async
		 (1)»;`,

		// JSX elements are primary expressions, so the arguments can be on the next line.
		"x = «<a/>\n(b)»; x = «<a></a>\n(b)»;",
	}},
	{js.Javascript, js.OptionalCallExpr, []string{
		`«a?.()»;`,
		`«a?.()»();`,
	}},
	{js.Javascript, js.Arguments, []string{
		`aa«()».bbb«()»«()»;`,
		`aa«(1,2)»;`,
	}},
	{js.Javascript, js.PostInc, []string{
		`a(«b++», c)`,
		// These characters share the first bytes of U+2028 and U+2029, which separate lines.
		"«a /* \u2013\u22a8 */ ++»;",
	}},
	{js.Javascript, js.PostDec, []string{
		`a(«b--», c)`,
		`/*asscript*/ «b--»`,
	}},
	{js.Javascript, js.PreInc, []string{
		`a(«++b», c)`,
	}},
	{js.Javascript, js.PreDec, []string{
		`a(«--b», c)`,
		// Modules have no HTML-like comments, and "--" does not start one in scripts.
		`x = a <!«--b»;`,
		"/*asscript*/ «--a»\n«--b»;",
	}},
	{js.Typescript, js.PreDec, []string{
		// TypeScript has no HTML-like comments, not even in scripts.
		`/*asscript*/ x = a <!«--b»;`,
	}},
	{js.Javascript, js.UnaryExpr, []string{
		`«delete a»
		 «void 1»
		 «typeof s» == "string"
		 a = b
		 ++c;
		 «+1» + «-2» & «~0»
		 if (!(«typeof s» === "string")) {}`,
	}},
	{js.Javascript, js.NotExpr, []string{
		`if («!(typeof s === "string")») {}`,
	}},
	{js.Javascript, js.ExponentiationExpr, []string{
		`/*no expectations*/ 1;`,
		`«1**2»;`,
		`«1**«2**3»»;`,
		`«1**«2**--a»»;`,
		`«--1**«2**a++»»;`,
	}},
	{js.Typescript, js.ExponentiationExpr, []string{
		`x = «y as const ** 2»;`,
		// An assertion of an update expression can be the left operand of **.
		`x = «y as T ** 2»; x = «y satisfies T ** «2 ** 3»»; x = «y++ as T as U ** 2»;`,
		`x = a == «y as T ** 2»; x = «(-y) as T ** 2» + 1;`,
	}},
	{js.Javascript, js.MultiplicativeExpr, []string{
		// After a dot, keywords are names, so a slash is a division.
		`x = «a.delete / 2»; y = «a?.new / 2»; z = «x.in / 2»; w = «a.return / b»;`,
		`«a.void / 2»; «a.typeof / 2»; «a.instanceof / 2»; «a.do / 2»; «a.case / 2»; «a.throw / 2»;`,
		`«a.else / 2»; «a.extends / 2»;`,
		`/*no expectations*/ 1;`,
		`«1*2»;`,
		`1+«2/3»;`,
		`«-1%~2» << 3;`,
	}},
	{js.Javascript, js.AdditiveExpr, []string{
		`/*no expectations*/ 1;`,
		`«1+2»;`,
		`a ^ «1+2*3»;`,
		`«1-2» << 3;`,
	}},
	{js.Javascript, js.ShiftExpr, []string{
		`/*no expectations*/ 1;`,
		`«1<<2»;`,
		`«1>>2+3»;`,
		`«1>>>1» < 3;`,
	}},
	{js.Javascript, js.RelationalExpr, []string{
		// After ')' and '}', '<' is an operator where the parser expects one, and starts a JSX
		// element elsewhere.
		`if («{valueOf: 1} < 1» !== true) {} x = («(a) < b»);`,
		`/*no expectations*/ 1;`,
		`«1<2*4»;`,
		`«1>2» != true;`,
		// Unlike in types, '>=' does not close type arguments: these are comparisons (tsc).
		`x = ««a < b» >= c»; if (««a<b»>=c») {} x = ««f<T»>= 1»;`,
		// JavaScript has no type arguments in expressions.
		`x = ««a < b» > (c)»; f(«a < b», «c > (d)»); x = ««a < b» > ` + "`c`" + `»; x = ««a<b»>/c/»;`,
		`if («1 >= 1» && «1 <= 1» && a instanceof Window) alert('true');`,
	}},
	{js.Javascript, js.InExpr, []string{
		// Private names can be tested with in (and only there in expressions).
		`class A { #x; m(o) { return «#x in o» && ««#x in o» in p»; } }`,
		`class A { #x; m(o) { return «#x in o» < 1; } }`,
		"«async\nin x»;",
		// Precedence makes this invalid; it is left to a later pass.
		`class A { #x; m(o) { return 1 + «#x in o»; } }`,
		`«1 in {}»;`,
	}},
	{js.Javascript, js.InstanceOfExpr, []string{
		`if (1 >= 1 && «a instanceof Window») alert('true');`,
		"«async\ninstanceof x»;",
	}},
	{js.Javascript, js.EqualityExpr, []string{
		`if («a === b»);`,
		`(«c !== 1+1»)`,
		`(«c != 1/2»)`,
		`(«a == 1»)`,
		// Left associative.
		`(««a == 5» === true»)`,
	}},
	{js.Javascript, js.BitwiseAND, []string{
		`(«a&1»)`,
		`(«a==7 & 3+3»)`,
		// Left associative.
		`(««a&7» & 3»)`,
	}},
	{js.Javascript, js.BitwiseXOR, []string{
		`(«a^1»)`,
		`(«a&7 ^ 3»)`,
		`(«7 ^ a==3»)`,
		// Left associative.
		`(««a^7» ^ 4»)`,
	}},
	{js.Javascript, js.BitwiseOR, []string{
		`(«a|1»)`,
		`(«a&7 | 1»)`,
		`(a & («7|1»))`,
		// Left associative.
		`(««a|7» | 1»)`,
	}},
	{js.Javascript, js.LogicalAND, []string{
		`(«a && true»)`,
		`(«a && a==5»)`,
		// Left associative.
		`(««a && b» && c»)`,
	}},
	{js.Javascript, js.LogicalOR, []string{
		`(«a || true»)`,
		// Left associative.
		`(««a || b» || c»)`,
	}},
	{js.Javascript, js.CoalesceExpr, []string{
		`(«a ?? true»)`,
		`(««a ?? b» ?? c»)`,
		`(«a ?? b» ? a : b)`,

		// Mixing with || and && needs parentheses; a later pass reports it. Here ?? binds like ||.
		`(«a || b ?? c»); («a ?? b && c»);`,
	}},
	{js.Javascript, js.ConditionalExpr, []string{
		`(«a ? b : c»)`,

		// In the true branch, a parenthesized expression followed by the colon wins over an arrow
		// function with a return type, unless that arrow function is followed by a colon.
		`x = «a ? (b) : c => d»; y = «a ? (b, c) : d => e»; switch (x) { case (y): z => 1; }`,
		`(«a ? «b1 ? b : c» : «b2 ? b : c»»)`,
		`(«false ? «true ? 1 : 2» : 3») == 3;`,
		`«a.b==4 ? (a) : a.b=6»`,
	}},
	{js.Javascript, js.AssignmentExpr, []string{
		`{ «a = 5» }`,
		`{ «a ^= 5» }`,
		`{ «a >>>= 5» }`,
		`{ «a |= 5» }`,
		`{ «a **= 5» }`,
		`{ «a ??= b» }`,
		`{ «a ||= b» }`,
		`{ «a &&= b» }`,
	}},
	{js.Javascript, js.CommaExpr, []string{
		`{ «a = 5, b = 6» }`,
		`{ a = («5,  6») }`,
		`{ a((«5, 6»), 9) }`,
	}},
	{js.Javascript, js.AssignmentOperator, []string{
		` a«+=»1`,
		` a«**=»2`,
		` a«<<=» b «+=» 1`,
		` a «??=» b `,
	}},
	{js.Javascript, js.Block, []string{
		`«{}»`,
		`«{  «{1+2}»  ({a:b}) }»`,
		`switch(a) «{}»`,
		`switch(a) «{case 1: case 2: default: case 3:}»`,
		`function a() { while (true) «{ let a = a.§ }» }`, // error recovery
	}},
	{js.Javascript, js.LexicalDecl, []string{
		`«let a;»`,
		`«let a = 5;»`,
		`«let [a] = [5];»`,
		`«const {b: [c]} = a;»`,

		// using declares resources disposed at the end of the block.
		`«using a = f(), b = g();»`,
		`async function f() { «await using a = g();» }`,
		`«await using a = g();»`,
		`/*no expectations*/ using(a); using = 1; using[0]; using.x; await using;`,

		// No line break may follow using (nor separate await from using).
		`«using as = x;» «await using satisfies = y;»`,
		`/*no expectations*/ using
		 a = 1; using
		 .x; using
		 in x;`,
	}},
	{js.Javascript, js.LexicalBinding, []string{
		`let «a»;`,
		`let «a = 5»;`,
		// After let, as and satisfies are binding names, also on the next line.
		`let «as = 1»; let «satisfies»; let
		 «as = 2»;`,
		`let «[a] = [5]»;`,
		`const «{b: [c]} = a»;`,
	}},
	{js.Javascript, js.VarStmt, []string{
		`«var a;»`,
		`«var a, b;»`,
		`«var a = 5, b;»`,
		`«var [a, b, c] = x, b;»`,
		`«var q, {names: [name1, name2, ...others],} = param»`,
	}},
	{js.Javascript, js.VarDecl, []string{
		`var «q», «{obj1: {a,b,c}} = param»`,
	}},
	{js.Javascript, js.ObjectPattern, []string{
		`const «{b: [c]}» = a;`,
		`const «{}» = a;`,
		`const «{name}» = a;`,
		`for (const «{b,}» in a);`,
	}},
	{js.Javascript, js.PropertyBinding, []string{
		`const {name, «a: {}»} = a;`,
	}},
	{js.Javascript, js.ElementBinding, []string{
		`let [oth, «[A]», «{a}»] = y;`,
	}},
	{js.Javascript, js.SingleNameBinding, []string{
		`const {«name»} = a;`,
		`let [«name»] = a;`,
		`let [«oth», [«A»], {«a»}] = y;`,
	}},
	{js.Javascript, js.ArrayPattern, []string{
		`var «[]» = x;`,
		`let «[x]» = y;`,
		`let «[x, ...rest]» = y;`,
	}},
	{js.Javascript, js.BindingRestElement, []string{
		`let [x, «...rest»] = y;`,
		`let [«...oth»] = y;`,
		`let [«...[a, «...b»]»] = y;`,
		`function f([«...{length}»], ...[«...c»]) {}`,
		`for (const [«...[x]»] of y) {}`,
	}},
	{js.Javascript, js.EmptyStmt, []string{
		`«;»`,
		`for(;;)«;»`,
		`declare module "m" { «;» } declare namespace N { «;» export const x: number; «;» }`,
		`while(true)«;»`,
		`do«;» while(true);`,
	}},
	{js.Javascript, js.ExprStmt, []string{
		`«1+2;» «v();»`,
		`function a() {
			«yield»
			«yield()»
		}`,
	}},
	{js.Javascript, js.IfStmt, []string{
		`«if (a in b); else continue;»`,
		`«if (a in b); else «if (true) a(); else b();»»`,
		`«if (a in b) {«if(a);»} else continue;»`,

		// Function declarations in branches (non-strict code only).
		`«if (a) function f() {} else function g() {}»`,
		`«if (a) b; else function g() {}»`,
	}},
	{js.Javascript, js.DoWhileStmt, []string{
		`«do {} while(a < 5);»`,
		`«do; while(a < 5);»`,
	}},
	{js.Javascript, js.WhileStmt, []string{
		`«while(false in a);»`,
	}},
	{js.Javascript, js.ForStmt, []string{
		`«for (a=0; a < 5; a++);»`,
	}},
	{js.Javascript, js.ForStmtWithVar, []string{
		`«for (var a; a < 5; );»`,
		`«for (var {a,b} = c; a < 5;);»`,
	}},
	{js.Javascript, js.ForCondition, []string{
		`for (a=0; «a < 5»; a++);`,
		`for (var a; «a < 5»; );`,
		`for (var {a,b} = c; «a < 5»;); /*no condition*/ for (;;);`,
	}},
	{js.Javascript, js.ForFinalExpr, []string{
		`for (a=0; a < 5; «a++»);`,
		`for (var a; a < 5; «c++, d++»); /*no final expression*/ for (;;);`,
	}},
	{js.Javascript, js.Var, []string{
		`declare «var» a = 5;`,
		`for («var» a=0; a < 5; a++);`,
		`for («var» a of b);`,
		`for («var» a in b);`,
	}},
	{js.Javascript, js.Let, []string{
		`for («let» a in b) continue;`,
		`for («let» a of b);`,
		`declare «let» a = 5;`,
	}},
	{js.Javascript, js.Using, []string{
		`«using» a = f();`,
		`for («using» a of b);`,
		`for («using» a = f(); ;);`,
		`/*no expectations*/ for (using of b);`,
		// After using, as and satisfies are binding names, and so is of before '=', ';' or ':'.
		`«using» as = x; «using» satisfies = y; «using» of = z; for («using» of = x;;) {}`,
		`for («using» as of x) {} for («using» as = 0;;) {} for (await using as of y) {}`,
		`/*no expectations*/ for (using of x) {} x = using as T; using.x;`,
		`/*no expectations*/ for (using of
		 x) {}`,
	}},
	{js.Javascript, js.AwaitUsing, []string{
		`«await using» a = f();`,
		`for await («await using» a of b);`,
		`for await («await using» of of b);`,
		`for («await using» as of y) {} for («await using» satisfies = x;;) {}`,
		`/*no expectations*/ await using; await using
		 .x;`,
	}},
	{js.Javascript, js.Const, []string{
		`for («const» a in b) continue; for (var a in b) continue;`,
		`declare «const» a = 5;`,
	}},
	{js.Javascript, js.FnArrow, []string{
		`var x: () «=>» number`,
		`let x: {a: new() «=>» never};`,
		`(a «=>» a + 1)(1);`,
		`((a,b) «=>» { return a*b; })(1);`,
		`for(async of«=>»5;;) {}`,
	}},
	{js.Javascript, js.ForInStmt, []string{
		`«for (a in b) continue;»`,
		`«for (let.a in b);»`,
		`«for (let in b);»`,
	}},
	{js.Javascript, js.ForInStmtWithVar, []string{
		`«for (let [a] in b);»`,
		`«for (let a in b);»`,
		`«for (var a in b);»`,
		`«for (var [a] in b);»`,
		// Annex B: an initializer of a variable (not a pattern) in non-strict code.
		`«for (var a = 1 in b);» «for (var c = d ? e : f in g);»`,
	}},
	{js.Javascript, js.Await, []string{
		`async function f() { for «await» (a of b); }`,
		`async function f() { for «await» (async
		 of y) {} }`,
	}},
	{js.Javascript, js.ForOfStmt, []string{
		// A line break after using or a modifier does not end a for-of target.
		"«for (using\nof x) ;» «for (abstract\nof x) ;» «for (readonly\nof x) ;» «for (private\nof x) ;»",
		"«for (type\nof x) ;» «for (static\nof x) ;» «for await (async\nof x) ;» «for await (using\nof x) ;»",
		`«for (a of b);»`,
		`async function f() { «for await (a of b);» }`,
		`«for await (a of b);»`,
		`/*asscript*/ async function f() { «for await (a of b);» }`,
	}},
	{js.Typescript, js.ForOfStmt, []string{
		// The target can be under type assertions.
		`«for (x as T of y) ;» «for (a.b as T as U of y) ;» «for (x satisfies T of y) ;»`,
		`«for (<T>x of y) ;» «for (<T><U>a[0] of y) ;» «for (<T>x as U of y) ;» «for ((x as T) of y) ;»`,
		`«for await (x as T of y) ;» «for await (<T>x of y) ;» «for (x! of y) ;» «for (x! as T of y) ;»`,
		`«for (async as T of y) ;» «for (type as T of y) ;» «for (x as type of y) ;»`,
		"«for (x as T\nof y) ;» «for (x as type\nof y) ;» «for (x as asserts\nof y) ;»",
		"«for (<T>async\nof y) ;» «for (<T>type\nof y) ;» «for (<T><U>using\nof y) ;»",
	}},
	{js.Typescript, js.ForInStmt, []string{
		`«for (x as T in y) ;» «for (a[b in c] satisfies T in y in z) ;» «for (<T>x in y) ;»`,
	}},
	{js.Typescript, js.ForStmt, []string{
		`«for (x as T;;) ;» «for (x as T, <U>y; a as T; ) ;» «for (<T>x;;) ;» «for (x as T ? y : z;;) ;»`,
	}},
	{js.Javascript, js.ForOfStmtWithVar, []string{
		`«for (var {name:[name]} of b);»`,
		`«for (const [[name]] of b);»`,
		`async function f() { «for await (const [[name]] of b);» }`,
	}},
	{js.Javascript, js.ForBinding, []string{
		`for (var «a» in b);`,
		`for (var «[...a]» in b);`,
		`for (const «{}» in b);`,
		`for (let «[a]» in b);`,
		`for (const «[,,,,...a]» in b);`,
	}},
	{js.Javascript, js.ContinueStmt, []string{
		`for(;;){ «continue;» }`,
		`A: do «continue A;» while(false);`,
	}},
	{js.Javascript, js.BreakStmt, []string{
		`for(;;){ «break;» }`,
		`A: do «break A;» while(false);`,
	}},
	{js.Javascript, js.ReturnStmt, []string{
		`function a() { «return 1;» }`,
		`function b() { «return;» }`,
	}},
	{js.Javascript, js.WithStmt, []string{
		`«with(window) aa();» {}`,
		`«with(window) { addListener(); }» {}`,
	}},
	{js.Javascript, js.SwitchStmt, []string{
		`«switch(a) {}»`,
		`«switch(a) {case 1: case 2: default: case 3:}»`,
		`«switch(a) {default: 1; case 3:}»`,
		`«switch(a) {case 3: {} default: 1;}»`,
	}},
	{js.Javascript, js.Case, []string{
		`switch(a) {«case 1: a();»}`,
		`switch(a) {«case 1:» «case 2:» default: «case 3:»}`,
	}},
	{js.Javascript, js.Cond, []string{
		`switch(a) {case «1»: a();}`,
		`switch(a) {case «1»: case «2»: default: case «3»:}`,
	}},
	{js.Javascript, js.Default, []string{
		`switch(a) {case 1: case 2: «default:» case 3:}`,
		`function a() { switch(a) {«default: return;» case 3:} }`,
	}},
	{js.Javascript, js.LabelledStmt, []string{
		`«yield: do break yield; while(false);»`,
		`«A: for(;;) { break A; }»`,
		`«A: function q() { return; }»`,
	}},
	{js.Javascript, js.ThrowStmt, []string{
		`function a() { «throw new Error('oops!')» }`,
		`function a() { «throw a(1)» }`,
	}},
	{js.Javascript, js.TryStmt, []string{
		`«try {
       call();
     } catch (e) {
			 if (e instanceof AError) {
				 console.log('AError');
			 } else {
				 throw e
			 }
		 }»`,
	}},
	{js.Javascript, js.Catch, []string{
		`try {} «catch (e) {
		   throw e
		 }»`,
	}},
	{js.Javascript, js.Finally, []string{
		`try {} catch (e) {
		   throw e
		 } «finally {log.console('done')}»`,
		`try {
		   call();
		 } «finally {
		   log.console('done')
		 }»`,
	}},
	{js.Javascript, js.DebuggerStmt, []string{
		`«debugger;»`,
	}},
	{js.Javascript, js.Func, []string{
		`«function id() { yield = 1; }»`,
		`export default «function() { yield = 1; }»`,
		`«function sum(a,b) { return a + b; }»`,
		`export default «function () {}»`,
		`«function run(...[a, b]: [Foo, ts.Bar] | [Bar, ts.Foo]): void {}»`,
	}},
	{js.Javascript, js.FuncExpr, []string{
		`(«function() { yield = 1; }»)();`,
		`(«function id() { yield = 1; }»)();`,
		`(«function yield() { a++; }»)();`,
		`(«function as() { a++; }»)();`,
		`(«function let() { a++; }»)();`,
	}},
	{js.Javascript, js.Parameters, []string{
		`(function«(a,b,c)» { yield = 1; })();`,
		`(function«()» { yield = 1; })();`,
		`export default function«()» { yield = 1; };`,
		`function q«(...a)» {}`,

		// in arrow functions
		`a = «(a,)» => b;`,
		`a = «()» => b;`,
		`(async «(a)» => a + 1)(1);`,
		`(«(a,b)» => { return a*b; })(1);`,
	}},
	{js.Javascript, js.RestParameter, []string{
		`function q(«...a») {}`,
		`function q(b,c, «...a») {}`,
		`class C { m(«@dec ...x») {} }`,
	}},
	{js.Javascript, js.DefaultParameter, []string{
		`function q(«a», «b») {}`,
		`function q(«[id]», «{name: name}») {}`,
	}},
	{js.Javascript, js.ArrowFunc, []string{
		// In JavaScript, a parenthesized expression is followed by the colon of a case or of a
		// conditional also after a comma and after yield.
		`switch (q) { case x, (a): «b => c» } switch (q) { case x, async (a): «b => c» }`,
		`function* g() { a ? yield (b) : «c => d»; a ? yield* (b) : «c => d» }`,
		`function* g() { switch (q) { case yield (a): «b => c» } }`,
		// JavaScript has no return types, so the colon after the parameters always belongs to an
		// enclosing conditional or case, even when another colon follows the arrow function.
		// (Elsewhere, no valid JavaScript has such a colon, and the return type is accepted.)
		`x = «(a): b => c»; f(«(a): b => c»); a ? [«(b): c => d»] : e;`,
		`x = a ? b ? (c) : «d => e» : f; x = a ? b ? async (c) : «d => e» : f;`,
		// Colons inside the parameters are part of them.
		`x = a ? «({ b: c }) => d» : e; x = a ? «(b = c ? d : e) => f» : g;`,
		// The rule applies after any assignment operator.
		`a ? x -= (b) : «c => d»; a ? x *= (b) : «c => d»; a ? x /= (b) : «c => d»;`,
		`a ? x %= (b) : «c => d»; a ? x **= (b) : «c => d»; a ? x <<= (b) : «c => d»;`,
		`a ? x >>= (b) : «c => d»; a ? x >>>= (b) : «c => d»; a ? x &= (b) : «c => d»;`,
		`a ? x |= (b) : «c => d»; a ? x ^= (b) : «c => d»; a ? x &&= (b) : «c => d»;`,
		`a ? x ||= (b) : «c => d»; a ? x ??= (b) : «c => d»;`,
		`x = a ? b ? «(c) => (d)» : «e => f» : g; x = a ? b ? c = (d) : «e => f» : g;`,
		`switch (q) { case a ? (b) : «c => d»: case a ? «(b) => ({ c })» : «d => «({ e }) => f»»: }`,
		// No arrow function can start after an operator, so this async is a function, whatever
		// follows its arguments.
		"x = a ? !async\n(b) : «c => d»; x = a ? new async\n(b) : «c => d»;",
		"x = a ? b ** async\n(c) : «d => e»; switch (x) { case -async\n(b): «c => d» }",
	}},
	{js.Typescript, js.ArrowFunc, []string{
		// A conditional inside the parameters does not change the rule for the arrow function.
		`q ? (x = a ? b : c) : «T => y»; q ? ({[a ? b : c]: d}) : «T => y»;`,
		`q ? (x = function() { switch (a) { case b: } }) : «T => y»;`,
		`(«a => a + 1»)(1);`,
		"async\n«<T>(a: T) => a»;",
		// An arrow function with a return type in the true branch of a conditional is followed by
		// the colon of the conditional.
		`x = a ? «(b): string => b» : null; y = a ? «(b: number): void => c()» : «d => e»;`,
		`x = a ? «<T>(b): T => b» : null; y = a ? «<T>(b: T) => b» : c;`,
		`x = a ? (b) : «c => d»; y = a ? «() => b» : c; z = a ? «(b) => c» : d;`,
		// The same applies where an expression in the true branch ends: in its false branch,
		// assigned value, and the body of an arrow function.
		`x = c ? «y => ({ y })» : «z => ({ z })»; x = a ? «b => (c)» : «d => e»;`,
		`x = a ? «(b) => (c)»: «d => e»; x = a ? «x => «(y): T => z»» : w;`,
		`x = a ? b ? c : (d) : «e => f»; x = a ? y = (b) : «c => d»; x = a ? x += (b) : «c => d»;`,
		`x = a ? «(b): c => (d)» : «e => f»; x = a ? (b) : «c => d ? «(e) : f => g» : h»;`,
		`x = a ? «(b): T => «(c): d => e»» : f; x = a ? «(b): T => (c)» : «d => e»;`,
		`x = a ? «(b): T => x = «(c): d => e»» : f;`,
		// The arrow function after the colon needs no colon after itself, although it did in the
		// lookahead that took (b): c => for an arrow function with a return type.
		`x = a ? (b) : «c => «(d: number): e => f»»; x = a ? (b) : «c => «<T>(d?: T): e => f»»;`,
		`x = a ? (b) : «c => d = «(e: T): f => g»»; x = a ? b = (c) : «d => «(...e): f => g»»;`,
		`f(a ? (b) : «c => «(): d => e»», g); x = [a ? b ? (c) : d : «e => «(f?: T): g => h»»];`,
		`x = a ? «(b) : c => d = (e)»: «f => g»; x = a ? «<T>(b): c => «(d): e => f»» : g;`,
		`function* g() { a ? yield (b) : «c => «(d: number): e => f»»; }`,
		`switch (x) { case (a): «b => «(d: number): e => f»»; }`,
		"x = a ? !async\n(b) : «c => d»; x = a ? b || async\n<T>(c) : «d => e»;",
		// Elsewhere, including the true branch of a typed arrow function that is followed by a
		// colon, an arrow function can have a return type.
		`x = a ? («(b): c => d») : e; x = a ? f(«(b): c => d») : e; x = a ? [«(b): c => d»] : e;`,
		"x = a ? `${«(b): c => d»}` : e; x = a ? { k: «(b): c => d» } : e;",
		`x = a ? «(p = «(b): c => d») => p» : e; x = a ? «(b: number) => «(c): d => e»» : f;`,
		`function* g() { x = a ? yield «(b): c => d» : e }`,
		`(«(a,b) => { return a*b; }»)(1);`,
		`const a = «<T extends object = {}>(opts: Foo<T>) => {}»;`,
		`(«(a:A<B<C<D>>>,b) => { return a*b; }»)((a<b>c>>d));`,
		`
		 var a = async
		 «v => 1»

		 var b = async
		 «(v, c) => 1»`,

		// Semicolons are inserted inside the lookaheads that recognize arrow functions and type
		// arguments.
		`const f = «(cb = «() => { return 1 }») => cb»;`,
		`const f = «(b = function() { return 1 }) => b»;`,
		`const f = «(b = class { static x = 1 }) => b»;`,
		`const f = «(x: {
		   a: number
		   b: string
		 }) => x»;`,
		`const f = «(): {
		   a: number
		   b: string
		 } => ({ a: 1, b: "" })»;`,
	}},
	{js.Javascript, js.ConciseBody, []string{
		`(a => «a + 1»)(1);`,
	}},
	{js.Javascript, js.Getter, []string{
		`class A { «get x() { return this.x; }» set x(val) { this.x = val; }}`,
		`declare namespace foo {
		   export class Foo { «get string(): CancellationToken;» }
		 }`,
		`interface I { «get length(): number» }`,
		`interface I { «get length(): number»; }`,
	}},
	{js.Javascript, js.Setter, []string{
		`class A { get x() { return this.x; } «set x(val) { this.x = val; }»}`,
		// A comma can follow the parameter.
		`const o = { «set x(v,) {}» }; class C { «set x(v,) {}» }`,
	}},
	{js.Javascript, js.Method, []string{
		`({ private «run(){ console.log('executed'); }»}).run();`,
		`class A { «noop(input) {}»}`,
	}},
	{js.Javascript, js.ObjectMethod, []string{
		`({ «@abc run(){ console.log('executed'); }»}).run();`,
	}},
	{js.Javascript, js.GeneratorMethod, []string{
		`({«*gen(){ yield 1; yield 2; }»}).run();`,
	}},
	{js.Javascript, js.Generator, []string{
		`«function *gen(){ yield 1; yield 2; }» {}`,
		`export default «function*(){ yield 1; yield 2; }» {}`,
	}},
	{js.Javascript, js.GeneratorExpr, []string{
		`(«function*(){ yield 1; yield 2; }»)();`,
		`(«function* a(){ yield 1; yield 2; }»)();`,
	}},
	{js.Javascript, js.Body, []string{
		`(function*()«{ yield 1; yield 2; }»)();`,
		`class A { noop(input) «{}»}`,
		`function a() «{if (false) a();}»`,
		`var a = function() «{if (false) a();}»;`,
		`class a { static «{ foo(); }» }`,
		`function a() «{ let a = a.§ }»`, // error recovery

		// in arrow functions
		`((a,b) => «{ return a*b; }»)(1);`,
	}},
	{js.Javascript, js.Yield, []string{
		`function *gen(){
		   «yield»
		   a()
		   «yield»
		   +1
		   «yield +1»
		   «yield 1»; «yield»; «yield *2»;
		   [«yield»
		   ];
		   a ? «yield»
		   : b;
		   function foo(yield) {
		     yield
		     return yield + 5
		   }
		   var f = v => yield + 1
		   «yield 22»
		 } {}`,

		// A line break after yield ends its operand, not the enclosing expression (V8 and tsc).
		`function* g() { const x = («yield»
		 ); const y = [«yield»
		 , 1]; f(«yield»
		 ); const z = { a: «yield»
		 }; }`,
		`async function* f() { await («yield "a"»); await g(«yield»); }`,
		"function* g() { x = `${«yield»\n}`; y = `${«yield»\n}${z}`; }",
	}},
	{js.Javascript, js.AsyncArrowFunc, []string{
		`for(«async of=>5»;;) {}`,
		`for(«async (of)=>5»;;) {}`,
		`for(«async (of)=>{}»;;) {}`,
		`var f = «async v => await + 1»
		 await + 1
     ;
		 var a = async
		 v => 1
     ;
		 var a = «async v => 1»
     ;
		 async
		 v => 1
     ;
		 «async v => 1»
     ;
		 async
		 (v) => 1
     ;
		 «async (v) => 1»
		 `,
		`var f = «async v => await + 1»
		 await + 1`,
	}},
	{js.Typescript, js.AsyncArrowFunc, []string{
		`q ? «async (x = a ? b : c) : T => y» : z;`,
		// In the true branch of a conditional expression, a typed async arrow function is followed
		// by the colon of the conditional (and its body can await).
		`x = a ? async (b) : c => d; x = a ? «async (b): c => d» : e; x = a ? «async b => (c)» : d => e;`,
		`x = a ? «async (b): Promise<void> => { await c; }» : d; x = a ? «async (b): T => await c» : d;`,
		`x = a ? b = async (c) : d => e; x = a ? b ? c : «async (d): T => { await e; }» : f;`,
		`x = a ? (b) : «async (c) => d»;`,
		`x = a ? (b) : c => «async (d: number): e => f»; x = a ? async (b) : c => «async <T>(d: T): e => f»;`,
	}},
	{js.Javascript, js.AsyncMethod, []string{
		`class A {
		  «async a() {}»
		  «async yield() {}»
		  «async await() {}»
		  «async foo?() {}»
		  «async bar!() {}»
		}`,
		`/*no expectations*/ class A {
		  async
		  a() {}
		}`,
	}},
	{js.Javascript, js.MemberVar, []string{
		// A line break ends async before any member name, including of, in and instanceof.
		`class C {
		   «async»
		   of() {}
		   «static async»
		   of() {}
		   «async»
		   in() {}
		   «async»
		   instanceof() {}
		   «async»
		   «in»
		 }`,
		"class C { «async»\n«[x];» «async»\n«#p;» «async»\n«0;» «async»\n*g() {} «async»\n«'s';» }",
		// A member has one static modifier: the second static is a name.
		`class C {
		   «static static»
		   «static static = 1;»
		   «static static»
		   «x»
		   «static readonly static»
		   «[x]»
		   «static static: T;» static static() {} static async static() {}
		   «static»
		   «@d x»
		   «static
		   y»
		 }`,
	}},
	{js.Javascript, js.AsyncFunc, []string{
		`«async function add2(x) {
       var a = await resolveAfter2Seconds(20);
       var b = await resolveAfter2Seconds(30);
       return x + a + b;
     }»

     async++
		 function nop() {}
		 a = async
		 function nop() {}
		 async;
		 function nop() {}
		 async /* no semicolon */
		 function nop() {}`,
	}},
	{js.Javascript, js.AsyncFuncExpr, []string{
		`var a = «async function(x) {
       var a = await resolveAfter2Seconds(20);
       var b = await resolveAfter2Seconds(30);
       return x + a + b;
     }»`,
		`var a = «async function(x) {
       var a = await resolveAfter2Seconds(20);
       var b = await resolveAfter2Seconds(30);
       return x + a + b;
     }»`,
		`this.it('is a test', «async function () {
       const foo = await 3;
       const bar = await new Promise(function (resolve) {
         resolve('7');
       });
       const baz = bar * foo;
       console.log(baz);
	   }»);`,
	}},
	{js.Javascript, js.AsyncGeneratorMethod, []string{
		`let range = {
		   «async *[Symbol.asyncIterator]() {
		     for(let value = this.from; value <= this.to; value++) {
		       await new Promise(resolve => setTimeout(resolve, 1000));
		       yield value;
		     }
		   }»
		 };`,
		`class A { «async *foo?()» }`,
	}},
	{js.Javascript, js.AsyncGeneratorDeclaration, []string{
		`«async function* readLines(path) {
		   let file = await fileOpen(path);
		   try {
		     while (!file.EOF) {
		       yield await file.readLine();
		     }
		   } finally {
		     await file.close();
		   }
		 }»`,
	}},
	{js.Javascript, js.AsyncGeneratorExpression, []string{
		`var a = «async function*(x) {
		    yield await bar(1);
		    yield await bar(2);
		 }»`,
	}},
	{js.Javascript, js.AwaitExpr, []string{
		`async function gogo() {
		   var b = «await func1(10)»;
		   return b + 1;
		 }`,
		`var f = async v => «await go()»
		 «await + 1»`,

		// Modules allow await at the top level.
		`«await main()»;`,
		`const {a} = «await import('a')», b = «await «await c»»;`,
		`export default «await f()»;`,
		`export const x = «await f()»;`,
		`if (a) { «await b»; }`,

		// In scripts, await is an identifier outside of async functions.
		`/*asscript*/ var await = 1; await + 1; async function f() { «await x» }`,

		// The operand of await inherits the yield context of async generators.
		`async function* f() { «await (yield "a")»; «await import(yield "a")»; «await g(yield "a")»; }`,

		// Parameter decorators run outside of the function.
		`class C { constructor(@d(«await a») x, @(«await b») private y) {} set z(@d(«await c») v) {} }`,
		`async function f() { class C { m(@d(«await a») ...x) {} } }`,
	}},
	{js.Javascript, js.Class, []string{
		`«class A {}»`,
		`«class A extends B {; ;}»`,
		`«class A extends B { a() {} }»`,
		`export default «class extends B {}»`,
		`export default «class { get a() { return 1;}}»`,
	}},
	{js.Javascript, js.ClassExpr, []string{
		`(«class A {}»);`,
		`(«class A extends B {; ;}»);`,
		`(«class A extends B { a() {} }»);`,
		`(«class extends B {}»);`,
		`(«class { get a() { return 1;}}»);`,
	}},
	{js.Javascript, js.Extends, []string{
		`class A «extends B» {; ;}`,
		`class A «extends compose(B,C)» {}`,
		`(class «extends (A)» {});`,
		`class NonModuleBuilder «extends Foo<Bar>» {}`,
		`class F «extends foo?.Bar» {}`,
	}},
	{js.Typescript, js.Extends, []string{
		// In heritage clauses, type arguments can start on the next line.
		"class C «extends A\n<B>» {}",
		// Type arguments can follow any expression.
		`class C «extends getBase()<string, number>» {} class D «extends (foo)<T>» implements I {}`,
		`class E «extends f<T>()» {}`,
	}},
	{js.Javascript, js.ClassBody, []string{
		`class A extends B «{; ;}»`,
		`class A extends B «{
		   ;
		   a() { return 1}
		 }»`,
		`declare class A «{}»`,
		`declare class A «{  [a:number]:string; private static a; private static foo<T>() : string; }»`,
		`class A «{ x = this.§}»`, // error recovery
	}},
	{js.Javascript, js.EmptyDecl, []string{
		`class A extends B {
		   «;» «;»
		 }`,
	}},
	{js.Javascript, js.MemberMethod, []string{
		`class A<T> extends B {
		   ;
		   «static a() { return 1}»
		   «static #a() { return 1}»
		   «*a() { yield 1; yield 2}»
		   «static get x() { return this.x}»
		   «set x(val) { this.x = val}»
		   «isFoo(): this is T extends Bar ? Foo<Bar> : never»
		 }`,
	}},
	{js.Javascript, js.StaticBlock, []string{
		`class C { f() {}; «static {}» ; static #local; }`,
		`class C { «static { await go(); yield = 5; }» }`,
	}},
	{js.Javascript, js.Static, []string{
		`class A {
		   «static» b() { return 1}
		 }`,
	}},
	{js.Javascript, js.Accessor, []string{
		`class A {
		   «accessor» b: number
		 }`,
	}},
	{js.Javascript, js.File, []string{
		`«»`,
		`«
		»`,
		`« a = 4 »`,
	}},
	{js.Javascript, js.ImportDecl, []string{
		`«import './aaa'»`,
		`«import * as aaa from './aaa'»`,
		`«import {b,c,} from './aaa'»`,
		`«import aaa from './aaa'»`,
		`«import aaa, {t} from './aaa'»`,
		`«import aaa, * as oth from './aaa'»`,

		// Import phases: defer evaluation, or import the source of a module.
		`«import defer * as ns from "x";» «import source s from "y";»`,
		`«import defer from "x";» «import source, {a} from "y";»`,
	}},
	{js.Javascript, js.ImportPhase, []string{
		`import «defer» * as ns from "x"; import «source» s from "y";`,
		// Both V8 and tsc allow a source-phase import whose binding is named "from".
		`import «source» from from "m";`,
		`/*no expectations*/ import defer from "x"; import source from "y";`,
	}},
	{js.Javascript, js.NameSpaceImport, []string{
		`import «* as aaa» from './aaa'`,
		`import aaa, «* as oth» from './aaa'`,
	}},
	{js.Javascript, js.NamedImports, []string{
		`import «{}» from './aaa'`,
		`import aaa, «{t as b}» from './aaa'`,
	}},
	{js.Javascript, js.ImportSpec, []string{
		// Without as, an import specifier binds its name, which cannot be a reserved word.
		`import {«x», «if as y», «yield as z»} from "m";`,
		// (Whether await and yield are reserved depends on the context, like for other bindings.)
		`import {«await», «yield», «type await», «type yield», «type if as x»} from "m";`,
		`import {«q»,«o»,} from './aaa'`,
		`import aaa, {«t as b»} from './aaa'`,
		`import {«type q»,«o»,} from './aaa'`,
		`import aaa, {«type t as b»} from './aaa'`,
		`import {«type», «type type», «type type as type», «type as type»} from './aaa'`,
		`import {«as», «type as», «type as as as», «as as as»} from './aaa'`,
		// Names have no rules for line breaks.
		"import { «async\nas b», «using\nas c», «static\nas d», «declare\nas e» } from 'm';",

		// Exported names can be strings (but they must be renamed on import).
		`import {«"☿" as a», «default as b»} from './aaa'`,

		// type is an identifier in JavaScript: it is renamed like any other name.
		`import {«type», «type as x», «type as as», «as», «as as as»} from "m";`,
	}},
	{js.Javascript, js.ModuleSpec, []string{
		`import «'./aaa'»`,
		`import * as aaa from «'./aaa'»`,
		`import aaa = require(«'aaa'»)`,
		`export import aaa = require(«"aaa"»);`,
	}},
	{js.Javascript, js.AssertClause, []string{
		`import json from "./foo.json" «assert { type: "json" }»;`,
		`import json from "./foo.json" «with { type: "json" }»;`,
		`import "./foo.css" «with {}»;`,
		`export * from "x" «with { type: "json" }»;`,
		`import json from "./foo.json"
		 «with { type: "json" }»;`,
		`export { val } from './foo.js' «assert { type: "javascript" }»;`,
		`type T = import("./a.json", { «with: { type: "json" }» }); type U = import("a", { «assert: {}», });`,
		`/*no expectations*/
         let assert = 0;
         export { val } from './foo.js'   // missing semicolon
         assert = 5;`,
	}},
	{js.Javascript, js.AssertEntry, []string{
		`import json from "./foo.json" assert { «type: "json"», };`,
	}},
	{js.Javascript, js.AssertionKey, []string{
		`import json from "./foo.json" assert { «type»: "json", «"foo"»: "" };`,
	}},
	{js.Javascript, js.ExportDecl, []string{
		`«export * from "aa/bb"»`,
		`«export * as ns from "foo";»`,      // TS
		`«export type * as ns from "foo";»`, // TS
		"«export type\n* from 'foo';» «export type\n{ a };»",
		`«export * as default from "foo";» «export * as "a b" from "foo";» «export * as class from "foo";»`,
		`«export {} from "aa/bb"»`,
		`«export type {} from "aa/bb"»`, // TS
		`«export {a, b as c} from "aa/bb"»`,
		`«export {q, t, }»`,
		`«export var v = 5»`,
		`«export const a = 1.2345»`,
		`«export function sum (x, y) { return x + y }»`,
		`«export class A {}»`,
		`«export {};»`,
		`declare module "m" { «export * from "a";» «export { x } from "c";» «export type { T } from "d";» }`,
	}},
	{js.Javascript, js.ExportDefault, []string{
		`«export default (x) => x*x»`,
		`«export default class {}»`,
		`«export default function(x, y) { return x + y }»`,
		`«export default function*(x, y) { yield
		                                    yield z
		                                   yield y}»`,
		`«export default 5»`,
		`declare module "m" { «export default function f(): void;» «export default class C {}» }`,
		`«export default a = 5»`,
	}},
	{js.Javascript, js.ExportClause, []string{
		`export «{}» from "aa/bb"`,
		`export «{q,}» from "aa/bb"`,
		`export «{q as p, c}» from "aa/bb"`,
	}},
	{js.Javascript, js.ExportSpec, []string{
		`export {«a as b», «c», }`,
		`export {«type a as b», «type c», }`,
		`export {«type type as b», «type c», }`,
		`export {«a as "☿"», «b as default»}`,
		`export {«"☿"», «"a" as b», «"c" as "d"», «default»} from "x"`,
		`export {«type», «type as x», «type as "s"», «type as as», «as as as»} from "m";`,
		"export { «async\nas b», «type\nas c», «readonly\nas d» };",
	}},

	// JS next: https://tc39.github.io/proposal-object-rest-spread/
	{js.Javascript, js.SpreadProperty, []string{
		`let n = { x, y, «...z» };`,
	}},
	{js.Javascript, js.BindingRestElement, []string{
		`let { x, y, «...z» } = { x: 1, y: 2, a: 3, b: 4 };`,
	}},

	// Automatic Semicolon Insertion
	{js.Javascript, js.InsertedSemicolon, []string{
		/* at EOI, before '}', and after ')' */
		`var a«»
		`,
		`{ 1«»
     2«» } 3«»`,
		`do; while(true)«» 1+2;`,
		`do; while(true)«» function a(){}`,
		`{ do; while(true)«» }`,

		`{1«»} (1+2)«»`,
		`{1«»} (1+2)«»
		  3«»`,
		`{1«»} (1+2) §3«»`, /* recovers */

		/* 'for' semicolons are not insertable */
		`/*no expectations*/ for (
     ;;) {}`,
		`/*no expectations*/ for (;
     true;) {}`,
		`/*no expectations*/ for (;;
     ) {}`,
		`/*no expectations*/ for (a; b
		§)«» `, /* recovers */

		/* 'empty statement' semicolons are not insertable */
		`/*no expectations*/ if (true) /*fails*/§`,
		`if (a > b);
     else c = d«»`,
		`if (a > b)
     §else c = d«»`, /* recovers */

		/* CR, LS and PS separate lines too, also in comments */
		"a«»\r b«» /*\u2028*/ c«» //\u2029 d«»\r\n e«»",
		"a = b«»\r++\r/re/g«»",
		"a = b«»\u2028++\u2028/re/g«»",
		"x«»\r!/re/g«»",

		/* A line break ends modifiers and declaration keywords (TypeScript) */
		`abstract«»
		 class A {
		   public«»
		   private f() {}
		   accessor«»
		   x«»
		 }
		 declare«»
		 module "m" {}
		 interface«»
		 I«»
		 {}
		 type«»
		 T = 1«»
		 namespace«»
		 n.m«»
		 {}`,
		`/*no expectations*/ type
		 .x; type
		 + 1;`,
		// Such a line break counts before of too: only in the head of a for loop, of can follow the
		// name on the next line.
		`using«»
		 of = 1; await using«»
		 of = 1; async«»
		 of => 1; type«»
		 of = 1; abstract«»
		 of(); declare«»
		 of«»
		 interface«»
		 of«»
		 {}
		 namespace«»
		 of«»
		 {}
		 module«»
		 of«»`,
		`module«»
		 'm'«»
		 {}`,
		`class C {
		   async«»
		   of() {}
		   static async«»
		   of() {}
		   public«»
		   of() {}
		   readonly«»
		   of = 1;
		   async«»
		   in = 1;
		   async«»
		   instanceof = 1;
		 }`,
		// Only class members can have static on the line before.
		`static«»
		 static«»
		 class A { static
		   x; static
		   static«» }
		 x = static«»
		 class B {}
		 static«»
		 @dec class C {}`,
		`/*no expectations*/ static
		 .x; static
		 in x;`,
		// The '!' of a definite assignment assertion starts on the line of the name.
		`let a«»
		 !b; var c = 1, d«»
		 !function() {}()«»
		 let {e} = f«»
		 !g«»`,
		// tsc ends class member modifiers at a line break before any member name (computed,
		// private, numeric, generator, or index signature), turning the modifier into a field.
		`class C {
		   public«»
		   [x]() {}
		   public«»
		   #x = 1;
		   public«»
		   0 = 1;
		   public«»
		   *gen() {}
		   readonly«»
		   [x: string]: number;
		 }`,
		// tsc splits declaration keywords and modifiers across a line break even before as,
		// satisfies, in, and instanceof (neither as nor satisfies allows a preceding line break).
		`type«»
		 as = 1;
		 type«»
		 satisfies = 1;
		 class C {
		   public«»
		   as: number;
		   public«»
		   satisfies: number;
		   public«»
		   in: number;
		   public«»
		   instanceof: number;
		 }`,
		`interface I { a: B«»
		   [x: string]: C }`,
		// A decorator after a line break starts the next member.
		`class C {
		   public«»
		   @dec foo() {}
		   readonly«»
		   @dec bar: number;
		 }`,
		// The extends of a conditional type and the is of a type predicate (but not after
		// asserts x) start on the same line.
		`interface I { a?: number«»
		   extends?: string }`,
		`interface I { foo(): I«»
		   is(): boolean; bar(): this«»
		   is(): boolean; }`,
		`/*no expectations*/ function f(x): asserts x
		 is string {} type T = A extends B
		   ? C : D;`,
		// Semicolons inserted inside lookaheads are reported once.
		`const f = (cb = () => { return 1«» }) => cb;`,

		/* Can parse without a semicolon */
		`a = b + c   /* not here */
     (d + e).print()«»`,
		`++c
		 +1«»`,

		/* restricted productions: ArrowFunction */
		`a = b=>b+1«»`,
		`a = b«»
		  §=>b+1«»`, /* recovers */

		/* restricted productions: Yield */
		`function *a() { yield«» }`,
		`function *a() { yield a+b«»}`,
		`function *a() { yield«»
		                 a+b«»}`,
		// Like return\n;, yield\n; is a single statement without an extra inserted semicolon (V8 and tsc).
		`/*no expectations*/ function *a() { yield
		                 ; }`,
		`function *a() { yield«»
		                 §*l«» }`, /* recovers */

		/* restricted productions: PostfixExpression */
		`a = b«»
     ++c«»`,
		`a = b«»
     --«»§`, /* recovers */

		/* restricted productions: ReturnStatement */
		` function a(){ return«» }`,
		` function a(){
		    return«»
		  }`,
		` function a(){ return a + b«» }`,
		` function a(){ return«»
                    a + b«»
      a«»}`,
		/* a semicolon after the line break completes the statement */
		`/*no expectations*/ function a(){ return
		    ; }`,
		`/*no expectations*/ for(;;) { if (a) continue
		    ; else break
		    ; }`,

		/* restricted productions: ContinueStatement */
		`continue A«»`,
		`continue«»
     A«»`,

		/* restricted productions: BreakStatement */
		`while(true) break A«»`,
		`for(;
		     ;) break«»
     A«»`,

		/* restricted productions: ThrowStatement */
		`throw A«»`,
		`throw«»§
     A«»`, /* recovers */
	}},

	// JSX
	{js.Javascript, js.JSXElement, []string{
		`if (a) «<div/>»; x = (a) ? «<b></b>» : 1;`,
		// JSX elements are primary expressions.
		`class A extends «<B/>» {} x = new «<a/>»;`,
		`var a = «<div
		       >ABC</div>»;`,
		`var a = «<div/>»;`,
		`var a = «<Q>«<P/>»</Q>»;`,
		`var a = «<div>< / div>»;`,
		`var a = «<div / >»;`,
		`var a = «<q>{ «<a href={ {a: {b: 1}}.a.b }/>» }</q>»;`,
		`var a = «<q>{ [1,2,3].map(a => («<a href={a}/>»)) }</q>»;`,
		`var a = «<X comp=«<Y
		         text=«<h1>Title</h1>» />» />»;`,
		"var a = «<input value={`test ${index/4|0}`} disabled={foo%10 ? null : true} />»",
	}},
	{js.Javascript, js.JSXFragment, []string{
		`var a = «<>ABC</>»;`,
		`var a = <div attr=«<>foo</>»/>;`,
		`var a = <div attr="">«<></>»</div>;`,
		`var a = <div attr="">«<><span a=«<></>»/></>»</div>;`,
	}},
	{js.Javascript, js.JSXSelfClosingElement, []string{
		`var a = «<div / >»;`,
		`if (alt) return «<div boolean-attr />»;`,
	}},
	{js.Javascript, js.JSXOpeningElement, []string{
		`var a = «<div name="a">»  </div>;`,
	}},
	{js.Javascript, js.JSXClosingElement, []string{
		`var a = <div name="a">  «</div>»;`,
	}},
	{js.Javascript, js.JSXElementName, []string{
		`var a = <«a.b.c.d» />;`,
		`var a = <«a:b» />;`,
		`var a = <«Q» />;`,
	}},
	{js.Javascript, js.JSXNormalAttribute, []string{
		`var a = <div «name="a"»><div «name="b"»></div></div>;`,
	}},
	{js.Javascript, js.JSXSpreadAttribute, []string{
		`var a = <div «{...props}»/>;`,
	}},
	{js.Javascript, js.JSXAttributeName, []string{
		`var a = <div «name»="a"/>;`,
	}},
	{js.Javascript, js.JSXText, []string{
		`var a = <A:A>« ABC »</A:A>;`,
		`var a = <A:A>«bb»{1}«cc»{<abc/>}</A:A>;`,
		`/*no expectations*/ var a = <A:A></A:A>;`,
	}},
	{js.Javascript, js.JSXExpr, []string{
		`var a = <A:A>«{ 22+{a:1}.a }»</A:A>;`,
		`var a = <A:A>bb«{1}»cc«{<abc/>}»</A:A>;`,
		`var a = <a href=«{1+{a:2}.a}»/>;`,
		`/*no expectations*/ var a = <A:A></A:A>;`,
	}},
	{js.Javascript, js.JSXSpreadExpr, []string{
		`var a = <A:A>«{...[a,b,c] }»</A:A>;`,
	}},
	{js.Javascript, js.JSXLiteral, []string{
		`var a = <a href={"chrome://about"} target=«"123"»/>;`,
	}},
	{js.Javascript, js.DecoratorExpr, []string{
		// A decorator named asserts ends at a line break.
		"«@asserts»\nclass C {} class D { «@asserts»\nd; «@a.asserts»\nm() {} }",
		`«@a» «@b.c» class C {};`,

		// A parenthesized decorator can be any expression; private names can end a path.
		`«@(a[0])» «@(yield)» class C { «@C.#x» m() {} }`,
		`x = «@(f())» class {};`,

		// Decorators inherit the enclosing Await/Yield context (tsc and the decorators spec).
		`«@(await getDec())» class C {}`,
		`async function f() { «@(await getDec())» class C {} }`,
		`function* g() { «@(yield getDec())» class C {} }`,

		// TypeScript non-null assertions can end any part of the name.
		`«@x!» class C {} «@x.y!» class D {} «@x!.y» class E { «@x!» m() {} }`,
	}},
	{js.Javascript, js.DecoratorCall, []string{
		`«@foo()» «@foo.bar()» class C {};`,
		`class C { static #d() {} «@C.#d(1)» m() {} }`,
		`«@dec(await x)» class C {}`,
		`function* g() { «@dec(yield x)» class C {} }`,
	}},

	// Typescript
	{js.Typescript, js.DecoratorExpr, []string{
		// Type arguments can end a decorator before a line break, or before an asterisk.
		"«@a<T>»\nclass A { «@b.c<T, U>»\nx = 1; «@d!<T>»\n[y]; «@e<T>»\n«@f<T>» *g() {} m(«@h<T>»\nz) {} }",
		"«@a<T>»\nexport class A {} x = «@b<T>»\nclass {}; class B { «@c<T>»\n'd'; «@e<T>»\nstatic f() {} }",
	}},
	{js.Typescript, js.DecoratorCall, []string{
		// A call can be followed by non-null assertions and type arguments.
		"«@a()!» class A { «@b.c<T>()!» x = 1; «@d!()!!» [y]; «@e()!»\n«@f()!» *g() {} m(«@h()!» z) {} }",
		"«@a()<T>»\nclass A { «@b.c()<T, U>»\nx = 1; «@d()!<T>»\n[y]; «@e()<T>» *g() {} }",
	}},
	{js.Typescript, js.MultiplicativeExpr, []string{
		`var a = Math.floor(«length/2» as foo);`,
		`var a = Math.floor(««length/2» as (foo) / factor»);`,
	}},
	{js.Typescript, js.TsAsExpr, []string{
		`var a = Math.floor(«length/2 as foo»);`,
		`var a = Math.floor(«length/2 as (foo)» / factor);`,
	}},
	{js.Typescript, js.TsSatisfiesExpr, []string{
		`var a = Math.floor(«length/2 satisfies foo»);`,
		`const palette = «{
			red: [255, 0, 0],
			green: "#00ff00",
			bleu: [0, 0, 255]
	} satisfies Record<Colors, string | RGB>»;`,
		"let x = «`a\nb` satisfies string»;",
		`«x satisfies number»; «f() satisfies T»;`,
	}},
	{js.Typescript, js.LexicalBinding, []string{
		// Declaration files have ambient declarations without declare.
		`export const «{ a, b }: T», «[c]: U = d»; let «{ e }: T»;`,
	}},
	{js.Typescript, js.VarDecl, []string{
		`export var «{ a, b }: T», «[c]: U = d»;`,
		`	var «x = foo»  // <- inserted semicolon
	    as (Bar)     // <- this is a function call`,
		// Like as, satisfies does not allow a preceding line break in tsc.
		`	var «x = foo»
	    satisfies (Bar)`,
	}},
	{js.Typescript, js.Regexp, []string{
		// A slash starts an operand after the inserted semicolon.
		"a++\n«/=b/».test(c); a + b\n«/=c/».test(d);",
		// tsc lexes '/' as a regex after type declarations ended by ASI, and after unary '!' on a
		// new line (TS non-null '!' forbids a preceding line break).
		`type T = number
		 «/abc/g».test(s)`,
		`let x: number
		 «/abc/g».test(s)`,
		`x
		 !«/re/g»`,
		`function* g() { yield !«/re/».test(s) } if (x) !«/re/».test(s);`,
		`async function f() { await !«/re/».test(s); return !«/re/»; }`,
	}},
	{js.Typescript, js.IdentExpr, []string{
		// In tsc, await is a normal identifier inside namespace and declare global blocks even
		// within a module.
		`namespace N { const x = «await»; export const y = «await»; «await» = 1; }`,
		`declare global { const x = «await»; }`,
	}},
	{js.Typescript, js.ImportDecl, []string{
		`«import type * as Proto from '../protocol';»`,
		`«import type {Foo} from '../protocol';»`,
		`«import type Foo from '../protocol';»`,
	}},
	{js.Typescript, js.TsTypeOnly, []string{
		`import «type» * as Proto from '../protocol';`,
		`import «type» Foo from '../protocol';`,
		`export «type» * from "aa/bb"`,
		`export «type» {} from "aa/bb"`,
		`export «type» {A}`,
		`import { «type» "foo" as bar } from "m";`,
		`export { «type» "foo" as "bar" } from "m"; export { «type» "foo" } from "m";`,

		// type marks a specifier as type-only when a name follows it, unless that name is "as"
		// followed by another name (a rename of the import named type).
		`import { «type» as, «type» as as as, «type» x, «type» x as y, «type» as as z } from "m";`,
		`export { «type» as, «type» as as as, «type» x as y, «type» as as "s" } from "m";`,
		`/*no expectations*/ import { type, type as x, type as as } from "m";
		 export { type, type as x, type as "s", type as as } from "m";`,

		// After import, type is a modifier unless "from" follows it as the module keyword.
		`import «type» from from "m"; import «type» x = require("m"); import «type» y = A.B;`,
		`export import «type» x = require("m"); import «type» from = require("m");`,
		`/*no expectations*/ import type from "m"; import type, { x } from "m"; import type = require("m");`,
		`export {«type» type as b, «type» c, }`,
	}},
	{js.Typescript, js.TsCastExpr, []string{
		`var a = «<string>b»;`,
		`var a = «<string>b.run()»;`,
		`var a = «<T<B>>b.run()»;`,
		`var a = «<T<B<C>>>b.run()»;`,
		// In the true branch of a conditional, only an arrow function followed by a colon.
		`x = a ? «<T>(b)» : c => d;`,
	}},
	{js.Typescript, js.TsCastConstExpr, []string{
		// TS 3.4 const assertions also have the angle bracket form.
		`let x = «<const> 10»; let y = «<const>[1, 2]»; let z = «<const>«<const>{}»»;`,
	}},
	{js.Typescript, js.TsPredefinedType, []string{
		`let isDone: «boolean» = false;`,
		`let color: «string» = "blue";`,
		`let list: «number»[] = [1, 2, 3];`,
		`let x: [«string», «number»];`,
		`class A {
		   [a:«string»] : int;
		   [key:«number»] : «string»;
		 }`,
	}},
	{js.Typescript, js.TsArrayType, []string{
		`let list: «number[]» = [1, 2, 3];`,
		"type T = «`a\nb`[]»;",
		// "<<" starts type arguments and the type parameters of a function type.
		`let x: «Foo<<T>() => T>[]»;`,

		// parse as type
		` «number[]» /*astype*/ `,
	}},
	{js.Typescript, js.TsTupleType, []string{
		`let x: «[string, number]»;`,
		`let x: «[]»;`,
		`type x = «[...Strings, ...Numbers]»;`,
		`type Unbounded = «[...Strings, ...Numbers, boolean]»;`,
		`let t: «[number, string?, boolean?]»;`,
		`export type Bar = «[foo, ...(string | number)[]]»;`,
		`type Arr = readonly any[];
		 function concat<T extends Arr, U extends Arr>(arr1: T, arr2: U): «[...T, ...U]» {
		   return [...arr1, ...arr2];
		 }`,
		`type Range = «[label1: number, label2: number]»;`,
		`type Foo = «[first: number, second?: string, ...rest: any[]]»;`,
	}},
	{js.Typescript, js.TsRestType, []string{
		`type Bar = [foo, «...(string | number)[]»];`,
		`type Bar = [...b: «(string | number)[]»];`,
		`function partialCall<T extends Arr, U extends Arr, R>(f: (...args: [«...T», «...U»]) => R, ...headArgs: T) {
			return (...b: U) => f(...headArgs, ...b)
		 }`,
	}},
	{js.Typescript, js.NamedTupleMember, []string{
		`type Foo = [«first: number», «second?: string», «...rest: any[]»];`,
		`type Foo = [ // one per line
           «first: number»,
           «second?: string», «...rest: any[]»,
         ];`,
	}},
	{js.Typescript, js.TsNullableType, []string{
		`let t: [number, «string?», «boolean?»];`,
		// On the next line, '?' continues a conditional expression or type.
		`/*no expectations*/ let a = b as T
		 ? c : d; type A = B extends T[]
		 ? C : D;`,
	}},
	{js.Typescript, js.TsNonNullableType, []string{
		`let t: «a!»;`, // Note: this is valid in JSDocs only
	}},
	{js.Typescript, js.TsParenthesizedType, []string{
		`var x: «([string, number])»;`,
	}},
	{js.Typescript, js.TsTypeReference, []string{
		`var x: «abc»;`,
		`class C extends «A<«T»>» {} class D extends «a.B» implements «I» {}`,
		`var x: «asserts»;`,
		`function f(foo: «bar») {}`,
		`function f(foo: «bar»): «asserts» {}`,
		"let x: «asserts»\n = 1;",
		// An operator after a type named asserts is not the parameter of a predicate.
		`x = y as «asserts» as «T»; x = y as «asserts» satisfies «T»; x = y as «asserts» in z;`,
		`for (x as «asserts» of y) ; let m: { [K in «asserts» as «T»]: 1 };`,
		// In types, every '>' closes type arguments.
		`let x: «A<«B<«C<«D»>»>»>»= y;`,
		`interface I<T> {
	     [foo: «Bar»]: «T»;
	   }`,
		"var x: `ab${ «t» }${ «t2» }c`",
	}},
	{js.Typescript, js.TsObjectType, []string{
		`var x: «{a: string}»;`,
		`var x: «{a: string;}»;`,
		`var x: «{a: string; [a:string] : never}»;`,
	}},
	{js.Typescript, js.TsTemplateLiteralType, []string{
		"var x: «`abc`»",
		"var x: «`ab${ t }${ t2 }c`»",
	}},
	{js.Typescript, js.TsIndexSignature, []string{
		`var x: {«[a:string] : ()=>string»};`,
		`var x: {«[a:string] : <T>(a: T)=>string»};`,
		`var x: {«[a:string] : (a)=>string»};`,
		`class Foo { «static [n: string]: string | number | undefined»; }`,
		// The type is optional: any by default.
		`interface A { «[a: string]»; «readonly [b: number]», c }  type B = { «[a: string]» };`,
		"class Foo { «[a: string]»; «static readonly [b: number]»\n c; «[d: symbol]» }",
	}},
	{js.Typescript, js.TsPropertySignature, []string{
		`var x: {«a:string»;};`,
		`interface I { «a?: number»
		   «extends?: string» }`,
	}},
	{js.Typescript, js.TsCallSignature, []string{
		`var x: {«(foo) : number»,};`,
		`var x: {«<T>(foo)»,};`,
	}},
	{js.Typescript, js.TsConstructSignature, []string{
		`var x: {«new(foo) : number»,};`,
	}},
	{js.Typescript, js.TsMethodSignature, []string{
		`var x: {«bar(foo) : number»,};`,
		`var x: {«new?(foo) : number»,};`,
		`var x: {«bar<T>(foo)»};`,
		`interface I { «foo(): I»
		   «is(): boolean» }`,
		`var x: {«fun<R, TS extends any[] = []>(fn: (foo: Foo, ...args: TS) => R, ...args: TS): R»;}`,
		`interface A {
       get a(): string;
       «method1(a: A): IDisposable»;
     }`,
	}},
	{js.Typescript, js.TsConstructorType, []string{
		`let x: {a: «new() => never»};`,
		`let x: {a: «new(private x : number) => never»};`,
		`let x: {a: «new<Y extends C>(private x : number) => never»};`,
		`let x: «abstract new () => HasArea» = Shape;`,
		// Unlike arrow function expressions, tsc allows a line break before '=>' in constructor types.
		`type C = «new (x: number)
		 => void»;`,
	}},
	{js.Typescript, js.TsTypeParameters, []string{
		`function identity«<T>»(arg: T): T {}`,
		`var a : «<X, Y extends B>» (abc) => int = 5;`,
		`var x: {[a:string] : «<T>»(a: T)=>string};`,
		`interface I«<T,K>»{}`,
		`interface I«<T,K,>»{}`, // trailing comma is allowed here
	}},
	{js.Typescript, js.TsTypeArguments, []string{
		`function loggingIdentity<T>(arg: Array«<T>»): Array«<T>» {}`,
		`var a = loggingIdentity«<(A«<5>»)>»([1,2,3])`,
		`var a = loggingIdentity«<A«<5>»>»([1,2,3])`,
		`var a = loggingIdentity«<A«<B«<C«<D>»>»>»>»([1,2,3])`,
		`var a = loggingIdentity«<(private abc: number)=> number>» (num)`,
		`var a = loggingIdentity«<()=>()=>(number)>» (num)`,
		`var a = loggingIdentity«< <T>(abc: number) => number>» (num)`,
		// tsc rescans '<<', '>=' and '>>=' as '<'+'<' and '>'+'=' / '>'+'>>' in type contexts.
		`type Bar = ReturnType«<<T>(x: T) => number>»;`,
		// In expressions too, '<<' starts type arguments when they can follow.
		`f«<<T>(x: T) => T>»(g); x = f«<<T>() => T>»;`,
		`let x: A«<B>»= 1; let y: A«<B«<C>»>»= 1;`,
	}},
	{js.Typescript, js.NewExpr, []string{
		// Type arguments without arguments.
		`x = «new Set<string>»; f(«new Map<K, V>»);`,
		`const g = «new Foo<string>»`,
		`const g = «new Foo<string>»
		 const h = 1`,
		// '[' on the next line does not end the operand.
		"«new A<T>\n[0]»; «new A.b<T>\n[0]!(1)»; «new «new A<T>\n[0]<U>\n[1](2)»(3)»;",
	}},
	{js.Typescript, js.IndexAccess, []string{
		"new «A<T>\n[0]»(1); «A<T>\n[0]» = 1; «A()<T>\n[0]»;",
	}},
	{js.Typescript, js.TsInstantiationExpr, []string{
		// Type arguments without a call instantiate a generic function.
		`const f = «g<number>»; x = («a.b<T, U>»); y = [«g<T>»];`,
		`x = «g<T>» || «h<U>»; x = «g<T>» ? 1 : 2; x = { a: «g<T>» };`,
		`x = «g<T>» as G; x = «g<T>» satisfies G; x = «g<T>» == null;`,
		`x = «a()<T>»; call(«a<number>», x); const c = «A<boolean>»; «a<b>»?.();`,

		// tsc rescans '/' after type arguments as division (not a regex), and accepts EOF,
		// non-expression keywords, and compound assignment operators after type arguments.
		`const g = «f<number>» / 2; const h = «f<Array<number>>» / 2; const k = «f<number>» / 2 / 1;`,
		`const g = «f<number>»`,
		`const g = «f<number>»
		 const h = 1`,
		`const g = «f<number>» += 1;`,
		// Type arguments can end a template substitution.
		"x = `${«f<T>»}`; y = `a${«f<T>»}b${c}`; z = tag`${«a.b<T>»}`;",
		`const g = «f<{
		   a: number
		   b: string
		 }>»;`,

		// Followed by '<', '>', '+', '-' or the start of an expression, these are comparisons.
		`/*no expectations*/ x = a < b > c; x = a < b > +c; x = (a < b, c > d);`,
		`/*no expectations*/ x = new A<T>(1); f<T>(1); a.b<T>(); a?.b<T>(); f()<T>();`,
		"/*no expectations*/ x = new A<T>`a`; f<T>`a`; a.b<T>`a`; a?.b<T>`a`; f()<T>`a`;",
		"/*no expectations*/ x = new A<T>`a${b}`; f<T>`a${b}`; a?.b<T>`a${b}`; f()<T>`a${b}`;",

		// A line break after type arguments ends the expression (unless '<', '>', '+' or '-'
		// follows).
		`const g = «f<number>»
		 h(); const k = «f<number>»
		 class C {} const l = «f<number>»
		 let m = 1;`,
		`/*no expectations*/ const g = f<number>
		 +1; const h = f<number>
		 - 1;`,
	}},
	{js.Typescript, js.CallExpr, []string{
		`«a<number>()»;`,
		`«call(a<number>, x)»;`,
		`«call(a<number>)»;`,
	}},
	{js.Typescript, js.Arguments, []string{
		// Type arguments followed by '(' are part of the arguments of a call or of new.
		`x = new A«<T>(1)»; y = f«<T>(1)»; z = a.b«<T>()»; w = a?.b«<T>()»; v = f«()»«<T>()»;`,
	}},
	{js.Typescript, js.RelationalExpr, []string{
		// Type arguments are never followed by '<', '>', '+' or '-', not even on the next line.
		`const g = ««f<number»>
		 +1»; const h = ««f<number»>
		 - 1»;`,
		"««a<b» >\n<T>x»;",
		// Unlike in types, '>=' does not close type arguments.
		`x = ««f<T»>= 1»;`,
	}},
	{js.Typescript, js.TaggedTemplate, []string{
		"x = «f<T>`a`»; x = «f<T>`a${b}c`»; x = «a.f()<T>`b`»;",
		// The template belongs to the operand of new.
		"x = new «A<T>`a`»; x = new «A<T>`a${b}c`»(1);",
	}},
	{js.Typescript, js.TsConst, []string{
		// const type parameters infer literal types.
		`function f<«const» T extends string, in out «const» U>() {} class A<«const» T> {}`,
	}},
	{js.Typescript, js.ExportDefault, []string{
		`«export default interface A {}»`,
		// Unlike standalone "interface\nI {}", tsc parses export default interface across a line break.
		`«export default interface
		 I {}»`,
		// Decorators can come before export in ambient modules as well.
		`declare module "m" { «@d export default class A {}» «@d @e() export default abstract class {}» }`,
	}},
	{js.Typescript, js.TsTypeParameter, []string{
		`function foo<«T», «Q extends T»>() {}`,
		`function foo<«T», «in Q extends T»>() {}`,
		`function foo<«T», «in out Q extends T»>() {}`,
		`declare function create<«T extends Foo = Bar»>() : Baz<T>;`,
	}},
	{js.Typescript, js.TsVarianceModifier, []string{
		`function foo<T, «in» Q extends T>() {}`,
		`function foo<«in» T, «out» Q extends T>() {}`,
		`function foo<T, «in» «out» Q extends T>() {}`,
		`function f(){ const out: number; } function foo<T, «in» Q extends T>() {}`,
	}},
	{js.Typescript, js.TsTypeConstraint, []string{
		`function foo<T, Q «extends T&Foo»>() {}`,
	}},
	{js.Typescript, js.TsUnionType, []string{
		`function foo<Q extends «T | Foo»>() {}`,
	}},
	{js.Typescript, js.TsIntersectionType, []string{
		`function foo<Q extends «T & Foo»>() {}`,
		// An intersection in an as type is not a bitwise and, and an infer constraint takes all of it.
		`x = y as «A & B»; type X<T> = T extends [infer U extends «A & B»] ? U : never;`,
	}},
	{js.Typescript, js.TsThisType, []string{
		`class Foo {
		   add(operand: number): «this» {}
		 }`,
	}},
	{js.Typescript, js.TsTypeName, []string{
		`function foo<T>() : «T» {}`,
		`var x: «Foo.default»`,
		`var x: «Bool.false»; var y: «x.void»;`,
		// In heritage clauses, the names that start or predefine types elsewhere are type names.
		`class A extends «keyof» {} class B extends «unique»<«T»> implements «readonly», «infer» {}`,
		`interface A extends «unique», «infer.b» {} class C extends «string» implements «object» {}`,
	}},
	{js.Typescript, js.TsNamespaceName, []string{
		`function foo<T>() : «M.N».T {}`,
	}},
	{js.Typescript, js.TsFuncType, []string{
		`function foo<T>() : «()=>number» {}`,
		`function foo<T>() : «(abc)=>number» {}`,
		`function foo<T>() : «(abc,def)=>number» {}`,
		`function foo<T>() : «(abc:any)=>number» {}`,
		`function foo<T>() : «(abc?:"abc")=>«()=>any»» {}`,
		`type F = «(this) => void»; let g: «(cb: «(this, e: Event) => void») => void»;`,
		// Unlike arrow function expressions, tsc allows a line break before '=>' in function types.
		`type F = «(x: number)
		 => void»;`,

		// parse as type
		` «(abc?:"abc")=>«()=>any»» /*astype*/ `,
	}},
	{js.Typescript, js.TsTypeQuery, []string{
		`function foo(a) : «typeof a.b.c» {}`,
		`function foo(a) : «typeof is» {}`,
		`function foo(a) : «typeof a<b>» {}`,
		`function foo(a) : «typeof a.b<c>» {}`,
		`function foo(a) : «typeof a.b.c<d>» {}`,

		// Type arguments instantiate the queried function (on the same line).
		`let x: ReturnType<«typeof f<string | undefined>»>; let y: «typeof a.b<T, U>»[];`,
		`class C { #a = 1; b: «typeof this.#a»; }`,
		`let x: «typeof f»
		 <T>() => {}`,

		// parse as type
		` «typeof is» /*astype*/ `,
	}},
	{js.Typescript, js.TsImportType, []string{
		`function adopt(p: «import("./module").Pet») {}`,
		`function adopt(p: «typeof import("./module").const.let.typeof») {}`,
		`export declare const hash: «import("crypto").Hash»;`,
		`export declare const hash: «import("crypto").Hash<foo, Bar>»;`,
		`export declare const hash: «import("crypto")<X>»;`,

		// Import attributes (TS 5.3).
		`type T = «import("./a.json", { with: { type: "json" } }).default»;`,
		`type U = «typeof import("dep", { with: { "resolution-mode": "import", }, })»;`,
	}},
	{js.Typescript, js.TsImportTypeStart, []string{
		`function adopt(p: ««import("./module")».Pet») {}`,
		`export declare const hash: ««import("crypto")».Hash»;`,
		`export declare const hash: ««import("crypto")».Hash»<foo, Bar>;`,
		`export declare const hash: «import("crypto")»<X>;`,
	}},
	{js.Typescript, js.TsTypeOf, []string{
		`function adopt(p: «typeof» import("./module").Pet) {}`,
		`export declare const hash: «typeof» import("crypto").Hash;`,
		`export declare const hash: «typeof» import("crypto").Hash<foo, Bar>;`,
		`export declare const hash: «typeof» import("crypto")<X>;`,
	}},
	{js.Typescript, js.TsTypeAnnotation, []string{
		`var a «: T» = function (kind?«:A») «: B» {}`,
	}},
	{js.Typescript, js.TsLiteralType, []string{
		`function a(kind?:«"read"») {}`,
		`const TRUE: «true» = true;`,
		`let zeroOrOne: «0» | «1»;`,
		`let plusMinusOne: «-1» | «1»;`,
		"declare function setAlignment(value: «`${VerticalAlignment}-${HorizontalAlignment}`»): void;",
	}},
	{js.Typescript, js.TsPublic, []string{
		`function a(«public» kind?:number) {}`,
		`class a{ «public» a(kind?:number) {} }`,
	}},
	{js.Typescript, js.TsPrivate, []string{
		`function a(«private» kind?:number) {}`,
		`class a{ «private» a(kind?:number) {} }`,
	}},
	{js.Typescript, js.TsProtected, []string{
		`function a(«protected» kind?:number) {}`,
		`class a{ «protected» a(kind?:number) {} }`,
	}},
	{js.Typescript, js.TsTypeAliasDecl, []string{
		`«type Foo = bar;»`,
		`«type as = A;» «type satisfies = B;»`,
		`«type Foo = "bar";»`,
		"«type Foo = `bar`;»",
		`«type Foo<T> = T»`,
		`«type K1 = keyof Person;»`,
		`«type K3 = keyof { [x: string]: Person };»  // string`,
		`«type Partial<T> = {
       [P in keyof T]?: T[P];
     };»`,
	}},
	{js.Typescript, js.TsKeyOfType, []string{
		`type K3 = «keyof { [x: string]: Person }»;  // string`,
		`function getProperty<T, K extends «keyof T»>(obj: T, key: K) {}`,
		// A type operator wins over a type predicate.
		`let x: «keyof is»;`,
	}},
	{js.Typescript, js.TsUniqueType, []string{
		`let Bar: «unique symbol» = Symbol();`,
		`let x: «unique is»;`,
	}},
	{js.Typescript, js.TsReadonlyType, []string{
		`function foo(arr: «readonly string[]») {}`,
		`function foo(pair: «readonly [string, string]») {}`,
		`let x: «readonly is[]»;`,
	}},
	{js.Typescript, js.TsTypeVar, []string{
		// infer can constrain its variable, unless that makes a conditional type ambiguous.
		`type X<T> = T extends [«infer U extends string»] ? U : never;`,
		`type X<T> = T extends «infer U extends string» ? 1 : 2;`,
		`type X<T> = T extends «infer is» ? 1 : 2;`,
		`type ReturnType<T> = T extends (...args: any[]) => «infer R» ? R : any;`,
		`type Unpacked<T> =
       T extends («infer U»)[] ? U :
       T extends (...args: any[]) => «infer U» ? U :
       T extends Promise<«infer U»> ? U : T;`,
		"type A<T> = T extends `${«infer U»}` ? string : number;",
	}},
	{js.Typescript, js.TsIndexedAccessType, []string{
		`type P1 = «Person["name"]»;  // string
     type P2 = «Person["name" | "age"]»;  // string | number
     type P3 = «string["charAt"]»;  // (pos: number) => string
     type P4 = «string[]["push"]»;  // (...items: string[]) => number
     type P5 = «string[0]»[];  // string`,
	}},
	{js.Typescript, js.TsMappedType, []string{
		`type Partial<T> = «{ [P in keyof T]?: T[P] }»`,
		`type Readonly<T> = «{ /* */ readonly [P in keyof T]: T[P]; }»`,
		`type MutableRequired<T> = «{ -readonly [P in keyof T]-?: T[P] }»;  // Remove readonly and ?`,
		`type ReadonlyPartial<T> = «{ +readonly [P in keyof T]+?: T[P] }»;  // Add readonly and ?`,
		`type Options = «{
		    [K in "noImplicitAny" | "strictNullChecks" | "strictFunctionTypes"]?: boolean;
		 }»;`,
		`type MappedTypeWithNewKeys<T> = «{
		    [K in keyof T as NewKeyType]: T[K]
		 }»;`,
		// The type of members is optional (an implicit any).
		`type M = «{ [K in "a"] }»; type N = «{ readonly [K in keyof T]?; }»;`,
	}},
	{js.Typescript, js.TsImplementsClause, []string{
		"class C «implements A\n<B>» {}",
		`class C «implements keyof, unique<T>, readonly.a, infer» {}`,
		`class A «implements B» {}
		 class C extends A «implements B» {}`,
	}},
	{js.Typescript, js.MemberVar, []string{
		`class A {
		   «#a = 5;»
		   «static #a = 5;»
		   «private a = 5;»
		   «private b! : string;»
		   «static a : int = 5;»
		   «declare tt : foo;»
		   «declare readonly ttr : foo;»
		 }`,
		// A line break ends modifiers.
		"class A { «override»\n«a;» «private»\n«b;» «protected»\n«c;» «readonly»\n«'d';» «public»\n«['e'];» }",
		// The name of a member can be a modifier keyword, and the rest of it can be on the next line.
		"class A { «public\n= 1;» «readonly\n: T;» «abstract\n?: T;» declare\n() {} override\n<T>() {} }",
		`declare class A {
		  «a : Q<X>;»
		  «private static b;»
		 }`,
	}},
	{js.Typescript, js.TsDeclare, []string{
		`class A {
		   «declare» tt : foo;
		   private «declare» static tt : foo;
		   «declare» readonly tt : foo;
		 }`,
	}},
	{js.Typescript, js.Static, []string{
		`class A {
		   «static» a : int = 5;
		   private «static» b() { return 1}
		   «static» displayName?:string;
		 }`,
	}},
	{js.Typescript, js.TsAbstract, []string{
		`«abstract» class Base {
		   «abstract» name: string;
		   «abstract» get value();
		   «abstract» set value(v: number);
		 }`,
		`let x: «abstract» new () => HasArea = Shape;`,
	}},
	{js.Typescript, js.TsOverride, []string{
		`class Base {
		   «override» get value() { return 1; }
		 }`,
	}},
	{js.Typescript, js.TsReadonly, []string{
		`class Foo {
		   «readonly» a = 1;
		   declare «readonly» c: string;
		   «readonly» b: string;
		 }`,
		`export interface ReadonlyMap<T> {
		   forEach(action: (value: T, key: string) => void): void;
		   «readonly» size: number;
		   «readonly» [index: number]: string;
		 }`,
	}},
	{js.Typescript, js.MemberMethod, []string{
		`class A extends B {
		   ;
		   «private static a() { return 1}»
		   «public *a() { yield 1; yield 2}»
		   «protected static get x() { return this.x}»
		   «private set x(val) { this.x = val}»
		 }`,
		`declare class A {
		   «a?(x : number) : Q<X>;»
		   «private static b(abc);»
		 }`,
	}},
	{js.Typescript, js.TsIndexMemberDecl, []string{
		// Like in interfaces, a comma can end an index signature.
		`class A { «[a: string]: b,» «static readonly [c: string],» d; e() {} «[f: symbol]: g,» }`,
		`class A {
		   «[a:string] : int;»
		   «[key:number] : string;»
		 }`,
		`declare class A {
		   «[key : number] : string;»
		 }`,
	}},
	{js.Typescript, js.TsInterface, []string{
		`«interface A {}»`,
		// A declaration wins in "interface as {}".
		`«interface as {}» export default «interface as {}» export default «interface satisfies {}»`,
		`«interface A<Q> extends B { a : int, b : string }»`,
	}},
	{js.Typescript, js.TsInterfaceExtends, []string{
		"interface I «extends A\n<B>» {}",
		`interface I «extends keyof, unique<T>, readonly.a, infer» {}`,
		`interface A<Q> «extends B» { a : int, b : string }`,
	}},
	{js.Typescript, js.TsConst, []string{
		`«const» enum A {}`,
		`declare «const» enum A {}`,
		`const a = foo ? [a, b] as «const» : undefined;`,
		`let x = <«const»> 10;`,
		`declare namespace foo {
		   export const commentPragmas = {} as «const»;
		 }`,
	}},
	{js.Typescript, js.TsEnum, []string{
		`«enum A {}»
		 // but not
		 declare enum Kind { A, B }`,
		`«const enum A { X = 1, Y = 2 }»`,
		// Const enums (erased) can be embedded statements.
		`if (x) «const enum A {}» else «const enum B {}» while (0) «const enum C {}»`,
		`do «const enum D {}» while (0); for (;0;) «const enum E {}» for (let x of y) «const enum F {}»`,
		`with (w) «const enum G {}» l: «const enum H {}»`,
		`if (x) «enum A {}» else «enum B {}» while (0) «enum C {}»`,
	}},
	{js.Typescript, js.TsEnumBody, []string{
		`const enum A «{ X = 1, Y = 2 }»`,
	}},
	{js.Typescript, js.TsEnumMember, []string{
		`const enum A { «X = 1», «Y = 2», }`,
	}},
	{js.Typescript, js.TsNamespace, []string{
		`«namespace A {}»`,
		`«namespace as {}» «namespace satisfies {}» «module as {}» «module satisfies {}»`,
		`«namespace foo.bar { function a () {} }»`,
		`«namespace a.default {}» «namespace b.class.c {}»`,
		`export «module StaticServices {}»`,
	}},
	{js.Typescript, js.TsNamespaceBody, []string{
		`namespace foo.bar «{ function a () {} }»`,
	}},
	{js.Typescript, js.TsImportAliasDecl, []string{
		`«import foo = abc.foo;»`,
		`«import a = b.type.of;» «import c = keyof.await;»`,
		`«import type foo = abc.foo;»`,
	}},
	{js.Typescript, js.TsImportRequireDecl, []string{
		`«import foo = require('somefoo');»`,
		`«export import foo = require("somefoo");»`,
		`declare module "m" { «import a = require("a");» «export import b = require("b");» }`,
		`«import type foo = require("somefoo");» «export import type bar = require("bar");»`,
	}},
	{js.Typescript, js.TsExport, []string{
		`«export» import foo = require("somefoo");`,
	}},
	{js.Typescript, js.TsDynamicImport, []string{
		`const foo = «import('foo')»;`,

		// A specifier and optional options, without spread.
		`«import('foo', { with: { type: "json" } },)»; «import(a,)»;`,

		`async function getFoo(): Promise<Foo> {
    		const foo = await «import('./foo')»;
    		return foo;
		 }`,
	}},
	{js.Typescript, js.TsExportAssignment, []string{
		`«export = abc;»`,
		`«export = call1({})»`,
		`«export = class {};» «export = function () {};» «export = async function* () {};»`,
		`declare module "m" { «export = class {};» }`,
	}},
	{js.Typescript, js.TsNamespaceExportDecl, []string{
		`«export as namespace abc»`,
		`«export as namespace abc;»`,
	}},
	{js.Typescript, js.TsAmbientVar, []string{
		`«declare var a : int, b : string;»`,
		`«declare const i;»`,
		`declare namespace foo { «export const i;» }`,
		`«declare using x: Disposable;» «declare await using y: AsyncDisposable;»`,
		`«declare let {a}: T;» «declare const [b]: T, c;»`,
	}},
	{js.Typescript, js.TsAmbientBinding, []string{
		`declare var «a : int», «b : string = "a"», «c = "foo"»;`,
		`declare const «i»;`,
		// Patterns need no initializer in ambient declarations.
		`declare const «{ a, b: [c] }: T», «d: U»; declare let «[e = 1]»; declare var «{}: T = f»;`,
		`declare namespace N { export let «{ a }: T»; } declare module "m" { const «[a]: T»; }`,
	}},
	{js.Typescript, js.TsAmbientFunc, []string{
		`«declare function go();»`,
		`«declare function go<T>(a : string) : T;»`,
		`declare namespace foo { «export function go();» }`,
	}},
	{js.Typescript, js.TsAmbientClass, []string{
		`«declare class A {}»`,
		`«declare class A {  [a:number]:string; private static a; private static foo<T>() : string; }»`,
		`declare namespace foo { «export class A {}» }`,
		// Decorators come before declare, and before or after export.
		"«@d\ndeclare class A {}» «@d @e() declare abstract class B {}» export «@d declare class C {}»",
		`{ «@d declare class A {}» } namespace foo { «@d declare class B {}» export «@d declare class C {}» }`,
		`declare namespace foo { «@d export class A {}» «@d @e() export abstract class B {}» «export @d class C {}» }`,
		`declare module "foo" { «@d export class A {}» «@d @e() export abstract class B {}» «export @d class C {}» }`,
	}},
	{js.Typescript, js.TsAmbientInterface, []string{
		`«declare interface A {}»`,
		`«declare interface A {  [a:number]:string; private static a; private static foo<T>() : string; }»`,
		`declare namespace foo { «export interface A {}» }`,
	}},
	{js.Typescript, js.TsAmbientEnum, []string{
		`«declare enum Kind { A, B }»`,
		`declare namespace foo { «export enum A {}» }`,
	}},
	{js.Typescript, js.TsAmbientNamespace, []string{
		`«declare namespace a.default {}» «declare namespace b.class.c {}»`,
		`«declare namespace foo.bar {  }»`,
	}},
	{js.Typescript, js.TsAmbientImportAlias, []string{
		`declare namespace foo { «import a = foo;» }`,
		`declare namespace foo { «export import a = foo;» }`,
	}},
	{js.Typescript, js.TsAmbientExportDecl, []string{
		`declare namespace foo { «export{}» }`,
		`declare namespace foo { «export {f};» }`,
		`declare module "m" { «export type { T };» «export { U };» }`,
		`declare namespace N { «export type { X };» }`,
	}},
	{js.Typescript, js.TsAmbientTypeAlias, []string{
		`declare namespace foo { «type Abc<Foo, Bar> = Function<Foo> | typeof Bar;» }`,
		`«declare type Abc = Foo | Bar;»`,
	}},
	{js.Typescript, js.TsAmbientModule, []string{
		`«declare module "foo" { export = foo; }»`,
		`«declare module "foo";»`,
		`«declare module "m" with { type: "json" } {}» «declare module "n" with { type: "json" };»`,
		`«declare module foo.bar { export = foo; }»`,
		`declare namespace Foo { «export module bar {}» }`,

		// Ambient modules contain imports, default exports, re-exports, empty statements and
		// augmentations of the global scope.
		`«declare module "m" {
		   import a = require("a");
		   export import b = require("b");
		   import type c = require("c");
		   export default function f(): void;
		   ;
		   global { interface Window {} }
		 }»`,
		`«declare module "m" { export default class C {} }» «declare module "n" { export default interface I {} }»`,
		`«declare module "m" { export * from "a"; export * as ns from "b"; export { x } from "c"; export type { T } from "d"; export type { U }; }»`,
		`«declare module "foo" { export * from 'bar'; }»`,
		`«declare module "foo" { export type * from 'bar'; }»`,
		`«declare module "foo" { export { baz } from 'bar'; }»`,
		`«declare module "foo" { export { baz as qux } from 'bar'; }»`,
		`«declare module "foo" { export type { baz } from 'bar'; }»`,
		`«declare module "foo" { export { foo }; }»`,
		`«declare module "foo" { export function bar(): number; }»`,
		`«declare module "foo" { global {} }»`,
	}},
	{js.Typescript, js.TsAmbientGlobal, []string{
		`«declare global { export = foo; }»`,
		`«declare global;»`,
		`declare module "m" { «global { interface Window {} }» }`,
		`declare module "foo" { «global {}» }`,
	}},
	{js.Typescript, js.TsNonNull, []string{
		`var a = «a!».b
		 var c = «a!»(5)
		 var d = a
         call1(«a.getFoo()?.getBar(b)!».text)
		 !(5)`,
		`function foo() { return «foo()!»; }`,
		`a = Math.round((«foo.bar()!» / 2));`,
		`a = Math.round((«foo.bar!» / 2));`,
		`a = Math.round((«foo.let!» / 2));`,
		`a = Math.round((«foo.asserts!» / 2));`,
		"let x = «`a\nb`!»; let y = «`a\nb`!»/2;",
		// Comments between tokens do not change the previous token.
		`const r = «x /* c */ !»/ 2 / 1;`,
	}},
	{js.Javascript, js.TsNonNull, []string{
		// The Javascript dialect accepts non-null assertions too.
		`x = «x!» / 2 / 1; y = «a.b!»/2;`,
	}},
	{js.Typescript, js.TsAsExpr, []string{
		`var a = «a as b»`,
		`var a = «a as b|c»`,
		`var a = null == «a as b|c&d» && true`,
		`var a = «1 + a as b|c&d» && true`,
		`var a = x(«a as b|c»)
		 let as = 5;
		 var b = c
		 as (T1)  // <- new line`,
		`for (let as = «A as B»; as < 10; as++) {}`,
		// A multi-line token ends on the line of the next token.
		"let x = «`a\nb` as string»; let y = «`${1}\n` as string»; z = «'a\\\nb' as string»;",
		// Expression statements can start with as and satisfies expressions, except after let.
		`«foo(abc).result as item[]»; «x as number»; «declare as number»; «abstract as T»; «async as T»;`,
		`/*no expectations*/ let as = 1; let satisfies = 2; type as = A; namespace as {} module satisfies {}`,
	}},
	{js.Typescript, js.TsAsConstExpr, []string{
		`const a = foo ? «[a, b] as const» : undefined;`,
		`declare namespace foo {
		   export const commentPragmas = «{} as const»;
		 }`,
	}},
	{js.Typescript, js.TsTypePredicate, []string{
		`function isFish(pet: Fish | Bird): «pet is Fish» {}`,
		`function isFish(asserts: Fish | Bird): «asserts is Foo» {}`,
		`declare class Foo<T> {
      filter<U extends T>(predicate: (x: T) => «x is U»): Foo<U>;
     }`,
	}},
	{js.Typescript, js.TsAssertsType, []string{
		`declare function assert(value: unknown): «asserts value»;
		 declare function assert(value: unknown): «asserts this»;
		 declare function assertIsArrayOfStrings(obj: unknown): «asserts obj is string[]»;
		 declare function assertNonNull<T>(obj: T): «asserts obj is NonNullable<T>»;`,
		// A '?' after the predicate can belong to a conditional type or expression.
		`type A<F> = F extends (x: any) => «asserts x is infer U» ? U : never;`,
		`type A<F> = F extends () => «asserts this» ? 1 : 2; y = f as (x: any) => «asserts x» ? 1 : 2;`,
		`y = f as (x: any) => «asserts x» as T; y = f satisfies () => «asserts this is T»;`,
		`function f(as): «asserts as» {} let g: (satisfies: T) => «asserts satisfies is U», h: (of) => «asserts of»;`,
	}},
	{js.Typescript, js.TsThisParameter, []string{
		`function f(«this: void») {} /* 2.0 Specifying the type of this for functions */`,
		// Untyped this parameters are typed from the context.
		`const f = function («this», ...args) {}; const g = («this») => 1;`,
		// Accessors take a this parameter too.
		`class C { get x(«this: C»): number { return 1; } set x(«this: C», v: number) {} }`,
		`interface I { get x(«this: I»): number; set x(«this: I», v: number); }`,
	}},
	{js.Typescript, js.TsOptional, []string{
		`function f(a«?»: number) {}`,
		`class A { x«?»: number; }`,
		`interface I { a«?»: number; m«?»(): void; }`,
	}},
	{js.Typescript, js.Catch, []string{
		`try {} «catch { throw e }» /* 2.5 Optional catch clause variables */`,
		`try {} «catch (a: unknown) {}» /* 4.0 catch parameter types */`,
	}},
	{js.Typescript, js.TsExclToken, []string{
		`let x«!»: number; /* 2.7 definite assignment assertions */`,
		`@x«!» class C {} @x«!».y«!» class D {}`,
	}},
	{js.Typescript, js.TsConditional, []string{
		// Conditional types are allowed after as and satisfies.
		`x = a as «T extends U ? A : B»; y = a satisfies «T extends U ? A : B» ? 1 : 2;`,
		// Outside a conditional's extends clause, when '?' follows "infer U extends X", tsc
		// parses "(infer U) extends X ? A : B" as a conditional type rather than a constrained infer.
		`type X<T> = «T extends («infer U extends number ? 1 : 0») ? 1 : 0»;`,
		`type TypeName<T> =
    «T extends string ? "string" :
    «T extends number ? "number" :
    "object"»»;`,
	}},

	// Typescript + JSX.
	{js.TypescriptJsx, js.JSXElement, []string{
		`var a = «<div>ABC</div>»;`,
		`var a = «<T extends="b">c</T>»; var a = «<T extends="b"/>»;`,
		// Only one '>' closes a tag: the text starts with '='.
		`var a = «<b>= c</b>»; var a = «<B<T>>= c</B>»; var a = «<B<C<T>>>= c</B>»;`,
		`var a = «<div/>»;`,
		`var a = «<Q>«<P/>»</Q>»;`,
		`var a = «<div>< / div>»;`,
		`var a = «<div
		           abc=""/ >»;`,
		`var a = «<q>{ «<a href={ {a: {b: 1}}.a.b }/>» }</q>»;`,
		`var a = «<q>{ [1,2,3].map(a => («<a href={a}/>»)) }</q>»;`,
		`var a = «<X comp=«<Y text=«<
		                             h1
								    >Title</h1>» />» />»;`,
		"var a = «<input value={`test ${index/4|0}`} disabled={foo%10 ? null : true} />»",
		// Type arguments.
		`const x = «<GenericComponent<Props> a={10} b="hi"/>»;`, // TS 2.9
		`x = a ? (b): T => «<div/>» : c; r = m ? (item): ReactNode => «<Item {...item} />» : f;`,
		// Object, mapped and template literal types in type arguments.
		"x = «<Select<{ id: number }> a={1} />»; y = «<C<{}> />»; z = «<C<`t${A}`> />»;",
		`x = «<C<{ [K in T]: K }>>text</C>»; y = «<C<A<<T>() => T>> />»;`,
		// Type arguments close at each '>', also when the lexer sees '>>' or '>>>'.
		`x = «<Comp<Foo<Bar>> prop={1} />»; y = «<C<A<B<D>>>>text</C>»; z = «<C<T>>text</C>»;`,
		// A JSX element with an attribute named extends, rather than a generic arrow function.
		`w = «<T extends/>»; v = «<T extends />»; u = «<T extends>x</T>»;`,
		`var a = «<out>«<in a="1"/>»</out>»;`,
		`const x = «<div>(hello)</div>»;`,

		// tsc lexes '<' as JSX after export default, for-of's of, and statements ended by ASI.
		`export default «<div />»;`,
		`for (const x of «<div />») {}`,
		`import "a"
		 «<div />»`,
		`type T = number
		 «<div />»`,
		`declare function C<T>(p: T): null
		 «<C />»`,
	}},
	{js.TypescriptJsx, js.TsFuncType, []string{
		// No JSX in types.
		`x = y as («<C>(x: C) => C»); let z: («<T>() => T»);`,
		`let x: «<T>(a: T) => T»;`,
		`interface I {
		   readonly f: «<T>(a: P<T>) => P<T>»;
		 }`,
		`export function f(
		   a: A,
		   b: Omit<B, 'get'>,
		   read: «<T>(x: C<T>) => T» = d,
		 ): E {
		 }`,
		`export const e = (
		   b: Omit<B, 'get'>,
		   read: «<T>(x: C<T>) => T» = d,
		 ): E => {
		 };`,
		`let x: «<T,>(a: T) => T»;`,
		`let x: «<T, U>(a: T) => U»;`,
		`let x: «<T>
		   (a: T) => T»;`,
		`let x: «<T /*c*/>(a: T) => T»;`,
		`let x: «</*c*/T>(a: T) => T»;`,
		`let x: «<out T>(a: T) => T»;`,
		`let x: «<in out T>(a: T) => T»;`,
		`let y = <A b={(read: «<T>(a: T) => T») => <B/>}>{(read: «<T>(a: T) => T») => 1}</A>;`,
	}},
	{js.TypescriptJsx, js.TsImportType, []string{
		// In TSX (and JS), '<' after ')' in type position starts type arguments, not JSX (tsc).
		`type T = «import("a")<number>»;`,
		`let x: «import("a")<{ a: number }>»;`,
		`type U = «typeof import("a")<number>»;`,
		`const f = (x: «import("a")<number>») => 1;`,
	}},
	{js.Javascript, js.TsImportType, []string{
		`type T = «import("a")<number>»;`,
	}},
	{js.TypescriptJsx, js.TsCallSignature, []string{
		// In TSX, '<' after a type member ending in '}', ')', or void (without a semicolon) starts
		// a generic call signature, not JSX (tsc).
		`interface I {
		   a: { b: number }
		   «<T>(x: T): T»
		 }`,
		`interface I {
		   a: (number)
		   «<T>(x: T): T»
		 }`,
		`interface I {
		   a: () => void
		   «<T>(x: T): T»
		 }`,
	}},
	{js.TypescriptJsx, js.TsTypeArguments, []string{
		`const x = <GenericComponent«<Props, Foo>» a={10} b="hi"/>;`, // TS 2.9
	}},
	{js.TypescriptJsx, js.ArrowFunc, []string{
		`const a = «<T extends object = {}>(opts: Foo<T>) => {}»;`,
		// In TSX, tsc recognizes generic arrows with const or contextual-keyword type parameters
		// when disambiguated by a trailing comma or extends clause.
		`const f = «<const T,>(x: T) => x»;`,
		`const f = «<const T extends string>(x: T) => x»;`,
		`const f = «<type,>(x: type) => x»;`,
		`const f = «<T = any>(x: T) => x»;`,
		"const f = «</*a*/ T // b\n, /*c*/>(x: T) => x»;",
	}},
	{js.TypescriptJsx, js.InsertedSemicolon, []string{
		// A call, an index or a template after an element does not start on the next line.
		"x = <a/>«»\n(b as any).c = <A<T>></A>«»\n[d, e] = f; x = <></>«»\n`t`; x = <a/>«»\n`${y}`;",
		"x = <a>{<b/>}</a>«» // comment\n(c) => 1; x = y ? <a/> : <b/>«»\n(c); class C { x = -<a/>«»\n[b]; }",
		"/*no expectations*/ x = <a/>\n+ b; x = (<a/>)\n(b); x = <a b=<c/>\n/>; x = <a/>\n.b;",
	}},
	{js.TypescriptJsx, js.JSXFragment, []string{
		`var a = «<>ABC</>»;`,
		// These are not type parameters.
		`var a = «<>, b</>»; var a = «<>extends b</>»; var a = «<>= b</>»;`,
		`var a = <div attr=«<>foo</>»/>;`,
		`var a = <div attr="">«<></>»</div>;`,
		`var a = <div attr="">«<><span a=«<></>»/></>»</div>;`,
	}},
	{js.TypescriptJsx, js.SingleLineComment, []string{
		`var a = <  «//aa»
		    >ABC</>;`,
		`const x = <GenericComponent<Props,  «//aa»
		   Foo> a={10} b="hi"/>;`,
	}},
	{js.TypescriptJsx, js.MultiLineComment, []string{
		`var a = <«/*empty tag*/»>ABC</>;`,
		`const x = <GenericComponent<Props,  «/*aa
		   b*/»Foo> a={10} b="hi"/>;`,
	}},

	// Error Recovery
	{js.Javascript, js.SyntaxProblem, []string{
		// As a name, async starts no function.
		"«a.async\n(b) §=> c;»",
		// JavaScript has no type arguments, not even in JSX.
		`/* Invalid tokens are included. */ «x = <A<§T> />;»`,
		// Recovery passes '<' without looking at the parser stack.
		`«x = §) < 5;»`,

		`import {«if»§} from "m";`,
		`import {«new»§} from "m";`,
		`import {«type if»§} from "m";`,
		`import {«type new»§, a} from "m";`,

		// The names in import aliases, and in index signatures, cannot be reserved words.
		`«import a = b.§default.c;»`,
		`interface A { «[this§: string]: b» }`,
		`class A { «[this§: string]: b»; }`,
		`class A { «static [§if: string]: b»; }`,

		// Patterns need an initializer.
		`«let {a}§;»`,
		`«var a, [b]§;»`,
		// The '!' of a definite assignment follows names only.
		`«let {a}§!: T;»`,
		`«var [a]§!: T = b;»`,
		// "<<" is not split where an expression starts.
		`«x = §<<T>() => T>y;»`,

		// The names in using declarations are not patterns, also in ambient ones.
		`«declare using §{x};»`,
		`«declare using x, §[y];»`,
		`«declare await using §{x};»`,
		`«using x = y, §[z] = y;»`,

		// Only declarations and class members can go without a body (as overloads).
		`x = [{«m()» §}, {«get m()» §}, {«set m(a)» §}, {«*m()» §}, {«async m()» §}, {«async *m()» §}];`,
		`x = { a: () => «»§}`,
		`x = { a: b => «»§, «c: async () =>» §}`,
		`x = («function()»§);`,
		`«x = (function() §;»«);»`,
		`«x = (function*() §;»«);»`,
		`«x = (async function() §;»«);»`,
		`«x = (async function*() §;»«);»`,

		// await is a keyword at the top level of a module.
		`«await §= 1;»`,

		// import() takes a specifier and optional options, without spread.
		`«import(§);»`,
		`«import(§...a);»`,
		`«import(a, b, §c);»`,

		// No semicolon is inserted into the header of a for statement, so a restricted line break
		// there is an error.
		"«for (a\n§b»\nc\n«) {}»",
		"«for (a\n§++;»;«) {}»",
		"«for (x\n§=> 1;»;«) {}»",
		"«for (using\n§x of y) {}»",
		"function* g() { «for (yield\n§x;»;«) {}» }",

		// Function and class declarations need a name, except after export default.
		`«function§(){}»`,
		`«async function§(){}»`,
		`«function*§(){}»`,
		`«class §{}»`,
		`«if (a) function§(){}»`,
		"var a = async\n «function§(x) {}»",

		// The operand of await is a unary expression; yield is a keyword in async generators.
		`async function* f() { «await §yield;» }`,

		// Scripts have no imports, and await is an identifier at their top level.
		`/*asscript*/ «import x §from "x";»`,
		`/*asscript*/ «await §main();»`,

		// Parenthesized expressions
		`a = («5+»§)`,
		`a = («a.b[10].»§)`,
		`a = («(«function§,») => b»);`,

		// Semicolon insertion during recovery.
		`{1} «(1+2) §3»`,
		`function a() { §«*l;» }`, /* not needed */
		`function a() { §«*l» }`,  /* required for recovery */
		`function a() { while (true) { let a = «a.§»} }`,
		`function a() { a = 5; let a = «a.§»}`,
		`enum E{A = 42, B = «C.§»}`,
		`var a: {«x: a.§»}`,
		`interface I{«x: N.§»}`,
		`type T = {«x: N.§»}`,
		`class A{«x: N.§»}`,
		`class A{«x: N§+»}`,
		`class A{x= «N.§»}`,

		// Statements
		`function a() {
		   var a = «1+»§ /* inserted semicolon */
		   var b = «2+§»;
		   var c = «2+
		   a §= b»;
		   b = a;
		 }`,
		`var b = (function() {
       «a+§)»
     })();`,
		`var b = (function() {
       «a §b»
     })();`,

		// Binding
		`function a(i) {
		   let {b: [e,«...»§]} = i;
		   let {c: [«...»§]} = i;
		   let {c: [«... 0x» §]} = i;
		   // Invalid tokens are included into syntax problems.
		   let {c: [«... 0x /*foo*/ 0x» /*foo*/ §]} = i;
		 }`,
		`function a(i) {
		   let {a: [ §«888»,b,c], c:{q} } = i;
		 }`,
		`function a(i) {
		   let {a: [q, §«888+2»,b,c], c:{p} } = i;
		 }`,
		`function a(i) {
		   let { c:{«8»§}, e:{8: /*foo*/ «»§}, d:{8:§«function»} } = i;
		   // Invalid tokens are included into syntax problems.
		   let { e:{8: «0x» /*foo*/ §}, d:{8: /*foo*/ «0x /*foo*/ 0x» §} } = i;
		   let { e:{8: §«>> 0x» /*foo*/ }} = i;
		   let { e:{8: §«>> 0x /*foo*/ 0x» }} = i;
		 }`,

		// ObjectLiteral
		`function a(i) {
		   let b = {q: 1, «c:» §};
		 }`,
		"«a.§`` b;» foo()",
		"«a. §. `` b;» foo()",
		`a = ({§«{{a>>5}}»})`,
	}},

	{js.Typescript, js.SyntaxProblem, []string{
		// The name of an ambient interface or namespace follows the keyword on the same line.
		"«declare interface§»\n«I {}»",
		"«declare namespace§»\n«N {}»",
		"«declare namespace N { interface§»\n«I {}» «}»",
		"«declare module \"m\" { export interface§»\n«I {}» «}»",
		// So does the parameter of an asserts type predicate.
		"function f(x): asserts\n«x §{}»",
		// That parameter is not a reserved word.
		`«let a: (x: T) => asserts §new;»`,
		// The '?' of an optional tuple element follows its type on the same line.
		"«let a: [T§»\n«?];»",
		// The same goes for the '!' of a definite assignment.
		"class A { x\n«§!: T» }",
	}},

	{js.Javascript, js.InvalidToken, []string{
		`function a() { «0x» }`,
		`/*fails*/ function a() { «0x»§`,
		// Inside JSX children, "<!--" starts a tag rather than a comment.
		"/*asscript*/ x = <a>c <«!»«-»«-» d\n «-»«-»></a>;§",
		`function a() { «"abc»
		}`,
	}},
}

func TestParser(t *testing.T) {
	var s js.TokenStream
	var p js.Parser

	seen := map[js.NodeType]bool{}
	ctx := context.Background()
	for _, tc := range parseTests {
		seen[tc.nt] = true
		for _, input := range tc.inputs {
			test := parsertest.New(t, tc.nt.String(), input)
			errHandler := func(se js.SyntaxError) bool {
				test.ConsumeError(t, se.Offset, se.Endoffset)
				return true
			}
			listener := func(nt js.NodeType, offset, endoffset int) {
				if nt == tc.nt {
					test.Consume(t, offset, endoffset)
				}
				// No invalid tokens are expected, unless they are under test.
				if nt == js.InvalidToken && tc.nt != js.InvalidToken && !strings.Contains(input, "Invalid tokens are included") {
					t.Errorf("invalid token in %q: %q", test.Source(), test.Source()[offset:endoffset])
				}
			}
			s.Init(test.Source(), listener)
			s.SetDialect(tc.dialect)
			p.Init(errHandler, listener)
			var err error
			switch {
			case strings.Contains(input, "/*astype*/"):
				err = p.ParseTypeSnippet(ctx, &s)
			case strings.Contains(input, "/*asexpr*/"):
				err = p.ParseExpressionSnippet(ctx, &s)
			case strings.Contains(input, "/*asscript*/"):
				err = p.ParseScript(ctx, &s)
			default:
				err = p.ParseModule(ctx, &s)
			}
			if err == nil {
				listener(js.File, 0, len(test.Source()))
			}
			test.Done(t, err)
		}
	}
	for n := js.NodeType(1); n < js.NodeTypeMax; n++ {
		if !seen[n] {
			t.Errorf("%v is not tested", n)
		}
	}
}

func TestInExprLeftType(t *testing.T) {
	got := reflect.TypeOf(ast.InExpr.Left).Out(0)
	want := reflect.TypeOf((*ast.Expr)(nil)).Elem()
	if got != want {
		t.Errorf("ast.InExpr.Left() returns %v, want %v", got, want)
	}
}

func TestTokenStreamReuse(t *testing.T) {
	var s js.TokenStream
	var p js.Parser
	ctx := context.Background()

	longSrc := "const x = 1234567890;\nconst y = 1234567890;\n"
	s.Init(longSrc, noListener)
	p.Init(js.StopOnFirstError, noListener)
	if err := p.ParseModule(ctx, &s); err != nil {
		t.Fatalf("unexpected error on longSrc: %v", err)
	}

	shortSrc := "\n)"
	listener := func(nt js.NodeType, offset, endoffset int) {
		if offset < 0 || offset > endoffset || endoffset > len(shortSrc) {
			t.Errorf("node %v has out-of-bounds span [%d..%d] for input of len %d", nt, offset, endoffset, len(shortSrc))
		}
	}
	s.Init(shortSrc, listener)
	p.Init(js.StopOnFirstError, listener)
	_ = p.ParseExpressionSnippet(ctx, &s)
}

func BenchmarkParser(b *testing.B) {
	var s js.TokenStream
	var p js.Parser
	onError := func(se js.SyntaxError) bool {
		b.Errorf("unexpected: %v", se)
		return false
	}

	ctx := context.Background()
	p.Init(onError, noListener)
	for i := 0; i < b.N; i++ {
		s.Init(jsBenchmarkCode, noListener)
		p.ParseModule(ctx, &s)
	}
	b.SetBytes(int64(len(jsBenchmarkCode)))
}

func BenchmarkLookahead(b *testing.B) {
	var s js.TokenStream
	var p js.Parser
	onError := func(se js.SyntaxError) bool {
		b.Errorf("unexpected: %v", se)
		return false
	}

	expr := "()=>1"
	for i := 0; i < 10; i++ {
		expr = fmt.Sprintf("(a=(%v)())=>a+1", expr)
	}

	ctx := context.Background()
	p.Init(onError, noListener)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Init(expr, noListener)
		p.ParseModule(ctx, &s)
	}
	b.SetBytes(int64(len(expr)))
}

func noListener(t js.NodeType, offset, endoffset int) {}

// TestDamagedInput parses every prefix of a program, and the program without any one of its bytes.
// Some of these end or continue in the middle of a character. Whatever the errors, all reported
// ranges must be within the input.
func TestDamagedInput(t *testing.T) {
	const src = "#!/bin/\u2013\n<!-- a \u2028--> \u2013 b\n" +
		"x = /[/]\\/\u2029/g / `${a}\u2028${{b}}` / 0x1n; y-- \u2028--> \u2029\n" +
		"for (async\nof \u2029of [...c]) a ? (b): c<<T>(d: T) => e>(f) : <g.h i='\u2028' {...j}>\u2013</g.h>;\n" +
		"@d class C<T> extends D<E<T>>{ static async *[a]?(b?: 'c'): asserts b is C {} \\u{62}!: any }\n" +
		"await using a = async (b, {c}) => await b as const, \u2028 d = <T>{} satisfies T; a--"
	var inputs []string
	for i := range len(src) {
		inputs = append(inputs, src[:i], src[:i]+src[i+1:])
	}
	inputs = append(inputs, src)

	ctx := context.Background()
	for _, dialect := range []js.Dialect{js.Javascript, js.Typescript, js.TypescriptJsx} {
		for _, input := range inputs {
			listener := func(nt js.NodeType, offset, endoffset int) {
				if offset < 0 || offset > endoffset || endoffset > len(input) {
					t.Errorf("dialect %v, %q: %v at [%d..%d]", dialect, input, nt, offset, endoffset)
				}
			}
			var s js.TokenStream
			var p js.Parser
			for _, parse := range []func(context.Context, *js.TokenStream) error{p.ParseModule, p.ParseScript} {
				s.Init(input, listener)
				s.SetDialect(dialect)
				p.Init(func(js.SyntaxError) bool { return true }, listener)
				parse(ctx, &s)
			}
		}
	}
}

// TestDeeplyNestedLookaheads guards against exponential parse time when nested
// lookaheads overlap and must be memoized across depth.
func TestDeeplyNestedLookaheads(t *testing.T) {
	nest := func(depth int, before, expr, after string) string {
		return strings.Repeat(before, depth) + expr + strings.Repeat(after, depth)
	}
	tests := []struct {
		dialect js.Dialect
		input   string
	}{
		// x = (a = (a = 0) => 0) => 0;
		{js.Javascript, nest(400, "(a = ", "0", ") => 0")},
		// The token stream starts lookaheads as well: after "async" at the end of a line, and at "<<".
		{js.Javascript, nest(100, "async\n(a = ", "0", ")")},
		{js.Javascript, nest(100, "(a = async\n(b = ", "0", ")) => 0")},
		{js.Typescript, nest(100, "f<<T>() => { [", "0", "]: T }>(y)")},
		{js.Typescript, nest(50, "f<<T>() => { [(a = ", "0", ") => 0]: T }>(y)")},
		{js.Typescript, nest(50, "(a = async\n(b = f<<T>(x: { [", "0", "]: T }) => T>(y))) => 0")},
		{js.Typescript, nest(450, "(a = ", nest(450, "f<<T>() => { [", "0", "]: T }>(y)"), ") => 0")},
	}
	for _, tc := range tests {
		// The parser checks for cancellation periodically, so a regression fails
		// fast instead of timing out the whole test.
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		var s js.TokenStream
		var p js.Parser
		p.Init(func(se js.SyntaxError) bool {
			t.Errorf("%.40q...: unexpected syntax error: %v", tc.input, se)
			return false
		}, noListener)
		s.Init("x = "+tc.input+";", noListener)
		s.SetDialect(tc.dialect)
		if err := p.ParseModule(ctx, &s); err != nil {
			t.Errorf("%.40q...: ParseModule() failed: %v", tc.input, err)
		}
		cancel()
	}
}

// TestLongChains checks that long chains of conditional expressions, assignments, and arrow
// functions parse in linear time via incremental colon-depth tracking.
func TestLongChains(t *testing.T) {
	const n = 100000
	inputs := []string{
		"r = " + strings.Repeat("a ? 0 : ", n) + "0;",
		strings.Repeat("x = ", n) + "0;",
		"f = " + strings.Repeat("x => ", n) + "0;",
		"g = c ? " + strings.Repeat("x => ", n) + "0 : d;",
	}
	for _, input := range inputs {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		var s js.TokenStream
		var p js.Parser
		p.Init(func(se js.SyntaxError) bool {
			t.Errorf("unexpected syntax error: %v", se)
			return false
		}, noListener)
		s.Init(input, noListener)
		s.SetDialect(js.Typescript)
		if err := p.ParseModule(ctx, &s); err != nil {
			t.Errorf("ParseModule(%.20q...) failed: %v", input, err)
		}
		cancel()
	}
}

// TestDeepColons checks that the rule for arrow functions in expressions followed by a colon holds
// however deep they are nested in such an expression.
func TestDeepColons(t *testing.T) {
	const n = 1000
	inputs := []string{
		"a ? " + strings.Repeat("x = ", n) + "(b) : «c => d»;",
		"a ? " + strings.Repeat("b ? c : ", n) + "(d) : «e => f»;",
		"a ? " + strings.Repeat("b ? ", n) + "c = (d)" + strings.Repeat(" : e", n) + " : «f => g»;",
		// Here, no colon follows the expression.
		"a ? [" + strings.Repeat("x = ", n) + "«(b): c => d»] : e;",
	}
	// Neither does one here. The case before it does not matter, also when both expressions start
	// at the same size of the parser stack.
	for _, prefix := range []string{"", "0; "} {
		for i := range 10 {
			inputs = append(inputs, prefix+"switch (a) { case b: } "+strings.Repeat("(", i)+"x = «(c): d => e»"+strings.Repeat(")", i)+";")
		}
	}
	for _, dialect := range []js.Dialect{js.Javascript, js.Typescript} {
		for _, input := range inputs {
			pt := parsertest.New(t, js.ArrowFunc.String(), input)
			var s js.TokenStream
			var p js.Parser
			p.Init(js.StopOnFirstError, func(nt js.NodeType, offset, endoffset int) {
				if nt == js.ArrowFunc {
					pt.Consume(t, offset, endoffset)
				}
			})
			s.Init(pt.Source(), noListener)
			s.SetDialect(dialect)
			pt.Done(t, p.ParseModule(t.Context(), &s))
		}
	}
}

// TestCancelledLookaheadInStream checks that lookaheads started by the token stream (to decide on
// semicolon insertion after "async") honor the context of the parse, and that the parse reports
// the cancellation rather than syntax errors caused by lookaheads that gave up.
func TestCancelledLookaheadInStream(t *testing.T) {
	const depth = 8000
	tests := []struct {
		name    string
		dialect js.Dialect
		input   string
	}{
		// x = async\n(a = async\n(a = 0) => 0) => 0;
		{"nested", js.Javascript, "x = " + strings.Repeat("async\n(a = ", depth) + "0" + strings.Repeat(") => 0", depth) + ";"},
		// The lookahead gives up before reaching "=>", so "async\n(a:" is parsed as a call.
		{"long parameter type", js.Typescript, "x = async\n(a: " + strings.Repeat("T | ", 300) + "T) => 0;"},
	}
	for _, tc := range tests {
		for _, tryToRecover := range []bool{true, false} {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			var s js.TokenStream
			var p js.Parser
			p.Init(func(se js.SyntaxError) bool { return tryToRecover }, noListener)
			s.Init(tc.input, noListener) // semicolon insertion needs a listener
			s.SetDialect(tc.dialect)
			start := time.Now()
			if err := p.ParseModule(ctx, &s); err != context.Canceled {
				t.Errorf("%v (tryToRecover=%v): ParseModule() = %v, want %v", tc.name, tryToRecover, err, context.Canceled)
			}
			if d := time.Since(start); d > 3*time.Second {
				t.Errorf("%v (tryToRecover=%v): ParseModule() with a cancelled context took %v", tc.name, tryToRecover, d)
			}
		}
	}
}
