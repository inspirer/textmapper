# Rust parser specification

This document specifies the Rust parser in this directory: its tokens, its grammar and the
shape of the syntax tree it builds. It is about parsing only. Name resolution, types, macro
expansion and the many checks that the compiler performs after parsing are out of scope.

The parser has two goals that sometimes pull in different directions:

1. Accept exactly the programs that the Rust compiler's parser accepts, and reject the rest.
   The compiler (rustc) is the reference implementation of the language, so its behavior wins
   whenever the Rust Reference is silent, outdated or ambiguous.
2. Build trees that look like the trees of rust-analyzer, node by node, so that the two can be
   compared and tools written for one can be ported to the other. Token names are
   rust-analyzer's syntax kinds (`IDENT`, `L_CURLY`, `FN_KW`), node names are the names of its
   syntax tree nodes (`Fn`, `ParamList`, `BinExpr`), while nonterminals of the grammar follow the
   Rust Reference (`Function`, `FunctionParameters`, `ArithmeticOrLogicalExpression`).

The main part of this document is the specification of this parser, and it evolves with the
grammar. The appendices record what the existing implementations do, derived from their source
code: the grammar implemented by rustc, the grammar implemented by rust-analyzer, their lexers,
and a comparison of the Reference grammar with both. Each production there is followed by the
edge cases that a grammar writer could get wrong. The research is based on rustc `bdf712ee8`
(nightly 1.102.0, 2026-11-21), rust-analyzer `37721d14` (2026-11-22) and the Rust Reference
`c9cc3282` (2026-11-17).

## Contents

1. [Architecture](#1-architecture)
2. [Lexical structure](#2-lexical-structure)
3. [The syntax tree](#3-the-syntax-tree)
4. [Items](#4-items)
5. [Attributes](#5-attributes)
6. [Visibility](#6-visibility)
7. [Generics](#7-generics)
8. [Paths](#8-paths)
9. [Types](#9-types)
10. [Patterns](#10-patterns)
11. [Statements and blocks](#11-statements-and-blocks)
12. [Expressions](#12-expressions)
13. [Macros](#13-macros)
14. [Deviations](#14-deviations)

Appendices:

- [A. Grammar implemented by rustc: items, attributes, generics, types and paths](#appendix-a-grammar-implemented-by-rustc-items-attributes-generics-types-and-paths)
- [B. Grammar implemented by rustc: expressions, statements and patterns](#appendix-b-grammar-implemented-by-rustc-expressions-statements-and-patterns)
- [C. Grammar implemented by rust-analyzer](#appendix-c-grammar-implemented-by-rust-analyzer)
- [D. Lexical grammar as implemented by rustc and rust-analyzer](#appendix-d-lexical-grammar-as-implemented-by-rustc-and-rust-analyzer)
- [E. The Reference grammar versus the implementations](#appendix-e-the-reference-grammar-versus-the-implementations)

## Notation

Grammar rules are written in the notation of Textmapper, which is close to EBNF:

```
Name -> Node :                       a nonterminal and the node it produces
    A B                              sequence
  | C                                alternative
  ;
X?  X*  X+  (X Y)                    optional, repetition, grouping
'fn'  ';'  '::'                      tokens written as their text
IDENT  INT_NUMBER  LIFETIME_IDENT    tokens without fixed text
```

A nonterminal that is followed by `-> Node` reports a node of that type spanning everything it
matched. Nonterminals without a node are transparent: their content becomes part of the
enclosing node.

## 1. Architecture

Parsing happens in three stages.

**The lexer** turns the source text into tokens. It is a deterministic finite automaton with
a few hand-written routines for the parts of the language that are not regular: nested block
comments, raw strings with a matching number of `#` characters, the shebang line and the
frontmatter block at the start of a file. It reports whitespace as skipped space, and comments
and doc comments as tokens.

**The token stream** sits between the lexer and the parser. Outside token trees, it hides
regular comments from the parser, splits multi-character tokens that the parser cannot accept
in their glued form (and `&&`/`<<` where they start an operand or type-path generic arguments),
and separates stream-only token kinds (`TURBOFISH`, forced weak keywords, keyword lifetimes
and suffixed integers/strings). The lexer always forms the longest operator it can (`>>`, `&&`,
`||`, `..=`), but in `Vec<Vec<u8>>` the parser needs two `>` tokens. Instead of guessing, the
token stream asks the parser: when the current parser state rejects `>>`, the stream hands out
`>` and queues the rest. Section 2.8 lists the tokens that can be split this way. Inside token
trees, all tokens are passed through verbatim.

**The parser** is an LALR(1) parser generated from the grammar in `rust.tm`. It reports the
nodes of the syntax tree bottom-up through a listener, in the order in which they are
completed. After a syntax error, it reports the broken part of the input as a `SyntaxProblem`
node and continues (section 11).

This parser handles the differences between editions (2015, 2018, 2021, 2024) in the lexer
and the token stream: an edition decides which words are keywords, which prefixed literals are
reserved, and when 2015 `dyn` falls back to an identifier. The grammar itself is the same for
all editions, and the lexer takes the edition as a parameter (2024 by default); post-lexing
edition checks that rustc performs in its parser are listed in section 14.

## 2. Lexical structure

### 2.1 Input

The input is UTF-8 text. A byte order mark at the very beginning is skipped. Line breaks can
be LF or CR LF; a carriage return that does not start a CR LF pair is an error inside string
literals (except in the whitespace that a line continuation skips) and doc comments, and
whitespace elsewhere.

### 2.2 The shebang line and the frontmatter

A file may start with a shebang line (`#!/usr/bin/env cargo`). It is recognized only at the
very beginning of the file, and only if it does not look like an inner attribute: when the
first token after `#!` (ignoring whitespace and comments that are not doc comments) is `[`,
the text is the start of `#![...]`. The `SHEBANG` token includes the line break that ends it.

```rust
#!/usr/bin/env cargo        // SHEBANG
#![allow(unused)]           // POUND BANG L_BRACK ...
#! // comment
[allow(unused)]             // an inner attribute, not a shebang
```

After the shebang (or at the start of the file), single-file Cargo scripts can have a
*frontmatter* block: a line of three to 255 dashes, an optional info string, any content, and
a closing line with the same number of dashes. The info string is an identifier that can also
contain `-` and `.` (`Cargo.toml`), with optional spaces and tabs around it. The `FRONTMATTER`
token covers the blank lines in front of the block, the block itself and the line break after
the closing fence:

```rust
#!/usr/bin/env cargo
---cargo
[dependencies]
clap = "4"
---
fn main() {}
```

The block is not a frontmatter if anything about it is off: the opening fence does not start a
line, has too many dashes or is followed by something other than an info string, the content
has a carriage return that does not end a line, or the closing fence is missing, has more
dashes or is followed by anything but spaces and tabs. Then the text is tokenized as ordinary
Rust, which typically produces a syntax error at the dashes. Only the first block of a file can
be a frontmatter: dashes after it are minus signs.

### 2.3 Whitespace and comments

Whitespace is Unicode's `Pattern_White_Space`: tab, line feed, vertical tab, form feed,
carriage return, space, next line (U+0085), the left-to-right and right-to-left marks (U+200E,
U+200F), and the line and paragraph separators (U+2028, U+2029). Note that the no-break space
(U+00A0) is not whitespace and is rejected.

Line comments start with `//` and end before the line break. Block comments start with `/*`,
end with `*/` and nest: `/* /* */ */` is a single comment. An unterminated block comment is an
invalid token that extends to the end of the input.

Doc comments are comments with a special prefix. They are attributes in disguise
(`/// text` means `#[doc = " text"]`), so they are real tokens that the parser sees, and they
are only allowed where attributes are allowed:

| Token | Forms | Not a doc comment |
|---|---|---|
| `OUTER_DOC_COMMENT` | `/// ...`, `/** ... */` | `//// ...`, `/*** ... */`, `/**/` |
| `INNER_DOC_COMMENT` | `//! ...`, `/*! ... */` | |
| `COMMENT` | everything else | |

### 2.4 Identifiers and keywords

An identifier starts with a character from `XID_Start` or an underscore and continues with
characters from `XID_Continue`. The lexer uses the character classes of Unicode 18.0.0,
which, unlike earlier versions, include the zero-width joiner and non-joiner in
`XID_Continue`. A single underscore is not an identifier but the `UNDERSCORE` token.

Keywords are identifiers with a reserved meaning. There are four groups:

- **Strict keywords** are always keywords: `as`, `break`, `const`, `continue`, `crate`,
  `else`, `enum`, `extern`, `false`, `fn`, `for`, `if`, `impl`, `in`, `let`, `loop`, `match`,
  `mod`, `move`, `mut`, `pub`, `ref`, `return`, `self`, `Self`, `static`, `struct`, `super`,
  `trait`, `true`, `type`, `unsafe`, `use`, `where`, `while`, and the reserved `abstract`,
  `become`, `box`, `do`, `final`, `macro`, `override`, `priv`, `typeof`, `unsized`,
  `virtual`, `yield`.
- **Edition keywords** are keywords from a certain edition on and identifiers before:
  `async`, `await`, `dyn` and `try` since 2018, `gen` since 2024.
- **Weak keywords** have a special meaning in a few positions and are identifiers everywhere
  else: `auto` (auto traits), `default` (specialization), `macro_rules`, `pin` (pinned
  references), `raw` (raw borrows), `reuse` (delegation), `safe` (items in extern blocks),
  `union`, `yeet` (`do yeet`) and `bikeshed` (`try bikeshed Type {}`). The lexer reports them
  as keyword tokens and the grammar accepts their unforced forms wherever an identifier is
  expected. (In forced `k#` form, the token stream separates them so they are accepted only in
  their keyword positions, never as identifiers.)
- **Forced-only keywords** exist only in the forced form described below and introduce
  built-in syntax or reserved contextual forms without a surface keyword: `catch`,
  `contract_ensures`, `contract_requires`, `deref`, `field_of`, `offset_of`, `pattern_type`,
  `type_ascribe`, `unwrap_binder`, `view_type`, `wrap_binder`.

Each keyword has its own token, named after the word: `FN_KW`, `ASYNC_KW`, `UNION_KW`,
`OFFSET_OF_KW`, with `SELF_TYPE_KW` for `Self` and `SELF_KW` for `self`.

A *raw identifier* `r#name` is an identifier even if `name` is a keyword: `r#fn` is
`IDENT`. The names `_`, `crate`, `self`, `super` and `Self` cannot be raw.

A *forced keyword* `k#name` is the opposite: it forces `name` to its keyword token from the
2021 edition on (`k#offset_of` is `OFFSET_OF_KW`, `k#fn` is `FN_KW`, and in this lexer `k#gen`
is `GEN_KW` even in 2021). Forced keywords are reserved syntax since the 2021 edition; before,
`k#name` is the identifier `k` followed by `#` and `name`. Outside token trees, forced weak
keywords (`k#union`, `k#raw`, `k#default`, `k#safe`, `k#auto`, `k#bikeshed`, `k#macro_rules`,
`k#yeet`) are accepted only in keyword positions, never as identifiers (`k#pin` and `k#reuse`
have no supported keyword syntax and are rejected outside token trees). A forced keyword with
a name that is not a keyword is an invalid token. (For differences with rustc on `k#gen` in
2021 and unknown `k#` names, see section 14.)

### 2.5 Lifetimes and labels

A lifetime or label is a quote followed by an identifier: `'a`, `'static`, `'_`. Since the
2021 edition, `'r#name` is a raw lifetime (with the same restrictions as raw identifiers);
before, it is the lifetime `'r` followed by `#` and `name`. A raw lifetime immediately followed
by `'` (`'r#a'`) is rejected as a malformed character literal, and a quote followed by a digit
is an invalid lifetime (`'1a`). Outside token trees, `'static` and `'_` are accepted as
lifetimes but rejected as labels, and other non-raw reserved keywords (respecting the edition)
are rejected as both lifetimes and labels; weak keywords and raw lifetimes (`'r#static`,
`'r#fn`) are valid as both.

Lifetimes and character literals both start with a quote, and the lexer tells them apart by
what follows the identifier: `'a` is a lifetime, `'a'` a character literal, and `'ab'` a
malformed character literal. In general:

- A quote, one character other than `\` and another quote form a character literal (`'a'`,
  `'''`); `'\'` escapes the closing quote and is unterminated.
- A quote followed by an identifier is a lifetime, unless a quote immediately follows the
  identifier, which makes it a (possibly malformed) character literal without a suffix:
  `'ab'cd` is the literal `'ab'` followed by the identifier `cd`.
- Any other character literal (such as an escape `'\\'` or `'\n'`, or one starting with
  punctuation or whitespace) scans to the next unescaped quote, stopping early before an
  unescaped `/`, at a line break not immediately followed by `'`, or at the end of input; if
  no closing quote is reached, the literal is unterminated.

### 2.6 Literals

| Token | Literal | Prefix | Since |
|---|---|---|---|
| `CHAR` | `'a'`, `'\n'`, `'\u{1F980}'` | | |
| `BYTE` | `b'a'`, `b'\xff'` | `b` | |
| `STRING` | `"text"`, `r"raw"`, `r#"raw "quoted""#` | `r` for raw | |
| `BYTE_STRING` | `b"text"`, `br"raw"` | `b`, `br` | |
| `C_STRING` | `c"text"`, `cr"raw"` | `c`, `cr` | 2021 |
| `INT_NUMBER` | `0`, `1_000`, `0xff`, `0o777`, `0b1010`, `1u8` | | |
| `FLOAT_NUMBER` | `1.`, `1.5`, `1e10`, `2.5E-3f64` | | |

Before the 2021 edition, `c"text"` is the identifier `c` followed by a string literal, and
`cr` in front of `#` is an identifier too: `cr#"x"#` is `cr`, `#`, a string and `#`, and `cr#x`
is `cr`, `#` and `x`.

**Escapes.** Character, byte and string literals use the escapes `\n`, `\r`, `\t`, `\\`,
`\0`, `\'`, `\"`, `\x` with two hexadecimal digits, and `\u{...}` with one to six hexadecimal
digits (underscores allowed after the first digit) naming a Unicode scalar value. In strings,
a backslash at the end of a line skips the line break and the whitespace that follows,
including line breaks and lone carriage returns. The literal kinds differ in what they allow:

| | `\x` range | `\u{...}` | Non-ASCII text | NUL |
|---|---|---|---|---|
| `CHAR`, `STRING` | up to `\x7F` | yes | yes | yes |
| `BYTE`, `BYTE_STRING` | up to `\xFF` | no | no | yes |
| `C_STRING` | up to `\xFF` | yes | yes | no |

A character or byte literal contains exactly one character or escape; a line feed, carriage
return, tab or quote must be escaped. Raw strings have no escapes: `r#"..."#` ends at the first
quote followed by as many `#` characters as the opening delimiter has (at most 255). Raw byte
strings must still be ASCII and raw C strings cannot contain NUL. The lexer checks all of this
and reports literals that break these rules as invalid tokens.

**Numbers.** An integer is a decimal number or a number with a base prefix (`0b`, `0o`,
`0x`, all lowercase), with underscores allowed anywhere after the first digit or prefix. A
decimal number followed by a dot is a float, unless the dot is followed by another dot or by
an identifier: `1.` and `1.5` are floats, but `1..2` and `1.foo()` start with the integer `1`.
An exponent (`e` or `E`, an optional sign and digits) also makes a float. Numbers with a base
prefix cannot be floats, and binary and octal numbers cannot contain digits outside their base;
both are invalid tokens. A few consequences that are easy to get wrong:

```rust
1.e5        // INT_NUMBER DOT IDENT
0x1e5       // INT_NUMBER (e is a hexadecimal digit)
0xABC.Df    // INT_NUMBER DOT IDENT
1e          // invalid: an exponent without digits
2em         // invalid: a float with an empty exponent and the suffix "m"
0XFF        // INT_NUMBER: the integer 0 with the suffix "XFF" (the prefix must be lowercase)
x.0.1       // IDENT DOT FLOAT_NUMBER: the parser splits the float, see 2.8
```

**Suffixes.** Every literal can carry a suffix: an identifier that immediately follows it
(`1u8`, `1.0f32`, `"text"suffix`). The lexer accepts any suffix except a lone underscore. Which
suffixes are meaningful (integer types for integers, `f32`/`f64` for floats, none for strings)
is not a lexical question: the compiler checks it after parsing, and macros can receive
literals with arbitrary suffixes.

### 2.7 Punctuation

Punctuation tokens are formed greedily: the lexer picks the longest operator that matches.

| Tokens | Text |
|---|---|
| `SEMICOLON` `COMMA` `DOT` `COLON` `AT` `POUND` `DOLLAR` `QUESTION` `TILDE` | `;` `,` `.` `:` `@` `#` `$` `?` `~` |
| `L_PAREN` `R_PAREN` `L_CURLY` `R_CURLY` `L_BRACK` `R_BRACK` | `(` `)` `{` `}` `[` `]` |
| `L_ANGLE` `R_ANGLE` `LTEQ` `GTEQ` `EQ` `EQ2` `NEQ` `BANG` | `<` `>` `<=` `>=` `=` `==` `!=` `!` |
| `PLUS` `MINUS` `STAR` `SLASH` `PERCENT` `CARET` `AMP` `PIPE` `SHL` `SHR` | `+` `-` `*` `/` `%` `^` `&` `\|` `<<` `>>` |
| `PLUSEQ` `MINUSEQ` `STAREQ` `SLASHEQ` `PERCENTEQ` `CARETEQ` `AMPEQ` `PIPEEQ` `SHLEQ` `SHREQ` | `+=` `-=` `*=` `/=` `%=` `^=` `&=` `\|=` `<<=` `>>=` |
| `AMP2` `PIPE2` `DOT2` `DOT3` `DOT2EQ` `COLON2` `THIN_ARROW` `FAT_ARROW` | `&&` `\|\|` `..` `...` `..=` `::` `->` `=>` |

There is no token for `<-`: `a<-b` is `a < -b`.

### 2.8 Splitting tokens

Greedy operators are what the parser wants most of the time, but not always. The token
stream splits a token when the parser cannot accept it as a whole:

| Token | Split into | Example |
|---|---|---|
| `SHR` `>>` | `>` `>` | `Vec<Vec<u8>>` |
| `GTEQ` `>=` | `>` `=` | `let v: Vec<u8>= vec![];` |
| `SHREQ` `>>=` | `>` `>=` | `let v: Vec<Vec<u8>>= vec![];` |
| `SHL` `<<` | `<` `<` | `<<T as Trait>::Assoc as Trait2>::X` |
| `SHLEQ` `<<=` | `<` `<=` | |
| `AMP2` `&&` | `&` `&` | `&&x`, `&&T`, `&&pat` |
| `PIPE2` `\|\|` | `\|` `\|` | `\|a\|\|b\| a` (a closure that returns a closure) |
| `PLUSEQ` `+=` | `+` `=` | `struct S<T: Clone += ()>` (a trailing `+` and a default) |
| `FLOAT_NUMBER` | `INT_NUMBER` (`DOT` `INT_NUMBER`)? | `x.0.1`, `x.0e1`, `x.0.1e1` (tuple fields) |

The parser itself never contains `>>` where `>` would do. Whether a token is acceptable is
decided by the LALR state before the token is consumed, simulating all pending reductions. A
few more rules follow rustc, which splits a token only where it expects its first character:

- An operator right after an operand is never split, even if the parser cannot accept it: in
  `if let x = y || z {}`, the `||` is an error, not a bitwise or followed by a closure.
- `&&` that can start an operand is always split, even where it could also be an operator
  after an optional operand: `return &&x` returns a double borrow.
- `<<` is always split when it can start an operand (`return <<T as A>::B as C>::D`,
  `a..<<T as A>::B as C>::D`, while `return << 1` is an error and `continue << 1` stays a
  shift) or generic arguments of a type path in a cast (`x as Box<<T as Tr>::A>`, while
  `x as T << 1` is an error and `x as Box<u8> << 1` stays a shift).
- A float without a suffix or signed exponent splits (or converts) into tuple-field indices
  only where an integer index is expected and a struct field is not (`x.0.1`, `x.0e1`,
  `x.0.1e1`, `k#offset_of(S, 0e1)`), keeping `S { 0e1: 1 }` an error.
- None of these splits or stream rewrites happen inside token trees (the arguments of macro
  invocations), keeping all tokens verbatim (`m!(a >> b)`, `m!(&&x)`, `m!(a::<T>)`).

### 2.9 Reserved syntax

Some character sequences are reserved for future use and are invalid tokens:

- Since 2021, an identifier or keyword immediately followed by `#`, `"` or `'` is a reserved
  prefix (`foo"bar"`, `if"x"`, `b#x`), unless it is one of the literal prefixes listed in 2.6.
  The same goes for a lifetime immediately followed by `#` (`'a#`). Raw identifiers, raw
  lifetimes and forced keywords are exempt. Before 2021, these are simply two tokens.
- Since 2024, `#"` and `##` are reserved for guarded strings (`#"text"#`). Before 2024, they
  are `#` followed by whatever comes next.

### 2.10 Tokens

The lexer produces the following tokens, in addition to the keywords and punctuation above.

| Token | Description |
|---|---|
| `WHITESPACE` | skipped |
| `COMMENT` | regular comments, hidden from the parser by the token stream |
| `OUTER_DOC_COMMENT`, `INNER_DOC_COMMENT` | doc comments |
| `SHEBANG`, `FRONTMATTER` | the optional header of a file |
| `IDENT` | identifiers and raw identifiers |
| `LIFETIME_IDENT` | lifetimes and labels |
| `CHAR` ... `FLOAT_NUMBER` | literals (2.6) |
| `INVALID_TOKEN` | anything that is not a valid token |

Outside token trees, the token stream adds: `TURBOFISH` (replacing `::` when the next token is
`<`, `<<` or `(`), `FORCED_*_KW` (forced weak keywords `k#auto`, `k#bikeshed`, `k#default`,
`k#macro_rules`, `k#raw`, `k#safe`, `k#union`, `k#yeet`), `LIFETIME_KW` (`'static` and `'_`),
and `SUFFIXED_INT` / `SUFFIXED_STRING` (integer and string literals carrying a suffix).

## 3. The syntax tree

The parser reports a node for every nonterminal that names one. Node names are the names of
rust-analyzer's syntax tree nodes; the grammar's nonterminals follow the Rust Reference. The
two naming schemes meet in the arrow: `Function -> Fn` is the Reference's `Function`,
reported as rust-analyzer's `Fn` node.

**Interfaces.** Nodes that can stand in the same position share an interface, named after
rust-analyzer's enums: `Expr`, `Stmt`, `Item`, `AssocItem`, `ExternItem`, `Type`, `Pat`,
`GenericParam`, `GenericArg`, `UseBoundGenericArg`, `FieldList`, `AnyAttr` (an attribute or a
doc comment) and `Meta`. A nonterminal whose alternatives produce different nodes is declared
with an interface (`Expression -> Expr`), which reports no node of its own; the generator
checks that every alternative produces exactly one node.

**Fields.** Every node has typed fields, derived from the grammar and listed next to the node
types in `listener.go`. A field holds a node or an interface; a field that can repeat is a
list. Fields whose type does not tell them apart carry names, which follow rust-analyzer's
labels: `BinExpr` has `lhs` and `rhs`, `IfExpr` has `condition`, `thenBranch` and
`elseBranch`. The elements of a bracketed list form one field together with the problems that
replace broken elements (section 11), so that their order survives: `ArgList` has
`args=(Expr | SyntaxProblem)*`. Where the parts of a node are optional and of the same type,
they form one list instead: the operands of a `RangeExpr` or a `RangePat`, the two types of an
`Impl`, the parameters and the body of a `MacroDef`.

**Order and the typed tree.** Nodes are reported in post-order: children before their parent,
siblings from left to right, so the end offsets of reported nodes never decrease. The package
`ast` builds a tree from them, with a Go type for every node and an accessor for every field
(`StmtList.TailExpr()`, `BinExpr.Lhs()`); `ast.ParseEdition` parses content of a given
edition.

A few conventions run through the whole tree:

- **Names and references.** A `Name` node wraps an identifier that introduces something (an
  item, a binding, a field); a `NameRef` wraps an identifier that refers to something (a path
  segment, a field access, a field in a struct expression). `Lifetime` wraps a
  `LIFETIME_IDENT`.
- **Paths nest to the left.** `a::b::c` is `Path(Path(Path(a) :: b) :: c)`, where each `Path`
  ends with a `PathSegment`. This makes the qualifier of a path a path itself.
- **Attributes belong to what they annotate.** Outer attributes (and doc comments) are
  children of the item, field, parameter, statement or expression they precede; inner
  attributes are children of the enclosing file, module, block, `match`, `impl`, trait or
  extern block. In front of an expression, attributes belong to the outermost unary, postfix
  or primary expression that starts there (not to an enclosing binary, cast, range or
  assignment expression): `#[a] x.f()?` is a `TryExpr` holding the attribute and `x.f()`,
  while `#[a] x + y` and `#[a] x as u8` attach `#[a]` to `x`. The attributes of an expression
  statement are inside its expression, not in the `ExprStmt`.
- **Wrappers mark positions.** Many nodes exist only to give a position a name: `RetType`
  (`-> T`), `Rename` (`as x`), `ArgList`, `ParamList`, `StmtList`, `MatchArmList`,
  `RecordFieldList`, `TupleFieldList`, `VariantList`, `ItemList`, `AssocItemList`,
  `ExternItemList`, `GenericParamList`, `GenericArgList`, `TypeBoundList`. Their delimiters are
  part of the wrapper.
- **No empty nodes.** Every node covers at least one token; only the `SourceFile` of an empty
  file is empty. Where a list can be missing, its node is missing too: in `T:`, there is no
  `TypeBoundList`. A test checks the grammar for this: no rule except the file can match an
  empty sequence of tokens.
- **One node per kind of literal.** `Literal` wraps any literal token and `true`/`false`; the
  token says which kind of literal it is.
- **Statements.** A block's last expression is not wrapped in a statement: `{ a; b }` is a
  `StmtList` with an `ExprStmt` for `a;` and a bare expression for `b` (its `tailExpr`).

A tree never contains comments or whitespace. Regular comments are skipped by the token stream,
doc comments become `DocComment` nodes in attribute positions.

## 4. Items

A source file is a sequence of items, preceded by the optional shebang line and frontmatter
block and by the inner attributes of the crate:

```
SourceFile -> SourceFile :
    SHEBANG? FRONTMATTER? InnerAttribute* Item* ;

Item :
    StatementItem | MacroInvocationSemi ;
StatementItem :
    ConstantItem | Enumeration | ExternBlock | ExternCrate | Function | Implementation
  | MacroRulesDefinition | MacroDefinition | Module | StaticItem | Struct | Trait | TraitAlias
  | TypeAlias | Union | UseDeclaration ;
```

Every item starts with outer attributes and an optional visibility, which are children of
the item's node. Items are recognized by their keywords; weak keywords (`union`, `auto`,
`default`, `macro_rules`, `safe`) introduce an item only when the following token confirms it:
`union U {}` is an item and `union::f()` an expression statement.

**Modules, crates and use declarations.**

```
Module -> Module :
    OuterAttribute* Visibility? 'unsafe'? 'mod' Name (';' | '{' InnerAttribute* Item* '}' -> ItemList) ;

ExternCrate -> ExternCrate :
    OuterAttribute* Visibility? 'extern' 'crate' (NameRef | 'self' -> NameRef) AsClause? ';' ;
AsClause -> Rename :  'as' (Name | '_') ;

UseDeclaration -> Use :
    OuterAttribute* Visibility? 'use' UseTree ';' ;
UseTree -> UseTree :
    (SimplePath? '::')? '*'
  | (SimplePath? '::')? '{' (UseTree (',' UseTree)* ','?)? '}' -> UseTreeList
  | SimplePath AsClause? ;
```

`unsafe mod m {}` is accepted by rustc's parser and rejected later. A use tree can start with
`::` (`use ::std;`, `use ::{a, b};`), can rename to `_`, and can contain `self` anywhere a
path segment can (`use a::{self, b};`). Use trees reuse rust-analyzer's shape: the path, the
star or the list, and the rename are children of one `UseTree` node.

**Functions.** Function qualifiers come in a fixed order: `const`, `async`, `gen`, `unsafe`
or `safe`, `extern` with an optional unsuffixed ABI string. `default` (specialization) or
`final` precedes them all. `const` cannot immediately precede `safe` unless `async` or `gen`
intervenes (`const safe fn` is an error, `const async safe fn` is accepted). The `Abi` node
includes the `extern` keyword.

```
Function -> Fn :
    OuterAttribute* Visibility? FunctionHead Name GenericParams?
    FunctionParameters FunctionReturnType? WhereClause? (Block | ';') ;
FunctionHead :
    ('default' | 'final')? 'const'? ('async' 'gen'? | 'gen') ('safe' | 'unsafe')? Abi? 'fn'
  | ('default' | 'final')? 'const' 'unsafe'? Abi? 'fn'
  | ('default' | 'final')? ('safe' | 'unsafe')? Abi? 'fn' ;
Abi -> Abi :  'extern' STRING? ;
FunctionReturnType -> RetType :  '->' Type ;

FunctionParameters -> ParamList :
    '(' (SelfParam ','?)? ')'
  | '(' (SelfParam ',')? FunctionParam (',' FunctionParam)* ','? ')' ;
SelfParam -> SelfParam :
    OuterAttribute* ('&' Lifetime? 'mut'? | 'mut'?) ('self' -> Name)
  | OuterAttribute* 'mut'? ('self' -> Name) ':' Type ;
FunctionParam -> Param :
    OuterAttribute* (PatternNoTopAlt ':' (Type | '...') | '...') ;
```

The parameter list differs by context. Functions require `pattern: Type`; trait methods of the
2015 edition also allow anonymous parameters (just a type), which rustc's parser accepts only
in 2015 and rejects from 2018 on. This parser does not support them yet. Function pointer types
take optional names (`fn(x: u8)`, `fn(u8)`, `fn(_: u8)`), as well as legacy pattern forms
(`fn(mut x: u8)`, `fn(&x: &u8)`, `fn(&&x: &&u8)`, `fn(&_: u8)`, `fn(&&_: u8)`) and leading
`self` forms (`fn(mut self)`, `fn(self: u8)`, `fn(mut self: u8)`). Closures make the type
optional (`|x, y: u8|`). At the parser level, the C variadic `...` is accepted in any parameter
position of any function and of function pointers, possibly with a pattern (`args: ...`), and
restricted to the last parameter of extern functions and function pointers after parsing.
`self` can be written as `self`, `mut self`, `&self`, `&'a mut self` or `self: Type`. The
unstable pinned forms `&pin mut self` and `&pin const self` are not supported yet.

**Type aliases, constants and statics.**

```
TypeAlias -> TypeAlias :
    OuterAttribute* Visibility? ('default' | 'final')? 'type' Name GenericParams?
    (':' TypeParamBounds?)? WhereClause? ('=' Type WhereClause?)? ';' ;

ConstantItem -> Const :
    OuterAttribute* Visibility? ('default' | 'final')? 'const' (Name | '_') GenericParams?
    ':' Type ('=' Expression)? WhereClause? ';' ;

StaticItem -> Static :
    OuterAttribute* Visibility? ('safe' | 'unsafe')? 'static' 'mut'? Name ':' Type ('=' Expression)? ';' ;
```

A type alias may carry a where clause before and after the `=`; the second form is the
preferred one. Generic constants (`const C<T>: u8 = 1;`) are unstable but parsed. A constant
or static without a value is only valid inside traits and extern blocks, which is checked
after parsing.

**Structs, enums and unions.**

```
Struct -> Struct :
    OuterAttribute* Visibility? 'struct' Name GenericParams?
    ( WhereClause? (StructFields | ';')
    | TupleFields WhereClause? ';' ) ;
StructFields -> RecordFieldList :  '{' (StructField (',' StructField)* ','?)? '}' ;
StructField -> RecordField :
    OuterAttribute* Visibility? MutRestriction? 'unsafe'? Name ':' Type ('=' Expression -> ConstArg)? ;
TupleFields -> TupleFieldList :  '(' (TupleField (',' TupleField)* ','?)? ')' ;
TupleField -> TupleField :  OuterAttribute* Visibility? MutRestriction? Type ;

Enumeration -> Enum :
    OuterAttribute* Visibility? 'enum' Name GenericParams? WhereClause?
    '{' (EnumVariant (',' EnumVariant)* ','?)? '}' -> VariantList ;
EnumVariant -> Variant :
    OuterAttribute* Visibility? (Name | '_') (StructFields | TupleFields)? ('=' Expression -> ConstArg)? ;

Union -> Union :
    OuterAttribute* Visibility? 'union' Name GenericParams? WhereClause? StructFields ;
```

Field defaults (`a: u8 = 1`) and unnamed enum variants (`_ = 1`) are unstable. Defaults and
discriminants are reported as `ConstArg` nodes. In a tuple struct the where clause comes after
the fields: `struct S<T>(T) where T: Copy;`. Written before them,
`struct S<T> where T: Copy (T);` is a unit struct whose bound is the parenthesized trait sugar
`Copy(T)`. Visibility on enum variants is rejected after parsing.

**Traits and implementations.**

```
Trait -> Trait :
    OuterAttribute* Visibility? ImplRestriction? 'const'? 'unsafe'? 'auto'? 'trait' Name
    GenericParams? (':' TypeParamBounds?)? WhereClause? AssociatedItems ;
TraitAlias -> Trait :
    OuterAttribute* Visibility? 'const'? 'trait' Name GenericParams? '=' TypeParamBounds?
    WhereClause? ';' ;

Implementation -> Impl :
    OuterAttribute* Visibility? 'final'? 'const'? 'impl' GenericParams? Type WhereClause? AssociatedItems
  | OuterAttribute* Visibility? ('default' | 'final')? 'const'? 'unsafe'? 'impl' GenericParams? '!'?
    (TypePath -> PathType) 'for' Type WhereClause? AssociatedItems ;

AssociatedItems -> AssocItemList :  '{' InnerAttribute* AssociatedItem* '}' ;
AssociatedItem :
    MacroInvocationSemi | TypeAlias | ConstantItem | Function ;
```

Only trait implementations can be `unsafe`, `default` or negative (`impl !Send for T {}`);
`final` is accepted on both inherent and trait implementations.
The trait is a path: `impl &T for S {}`, `impl dyn Tr for S {}` and `impl <T as A>::B for S {}`
are errors.
`impl<T>` starts generic parameters unless the angle bracket starts a qualified path:
`impl <T as Trait>::Assoc {}` implements a qualified type. The decision is made with a
syntactic lookahead at what follows `<`: `>`, `#`, `const`, or a lifetime or a path identifier
segment (`Identifier`, `self`, `Self`, `super`, `crate`) followed by `>`, `,`, `:` or `=` mean
generic parameters. So `impl <T> ::a::B {}` has generic parameters, while `impl <T>::B {}` and
`impl <Self>::B {}` choose generic parameters rather than a qualified path.
Const trait implementations are now written `const impl Trait for T {}`; in rustc the older
`impl const Trait for T {}` parses as a trait `impl` whose trait position holds the bare
trait-object type `const Trait` and is rejected ("expected a trait, found type"), whereas
`impl const T {}` parses as an inherent `impl` of `const T`. This parser rejects both because
it does not support bare `const` trait objects (section 14).

**Extern blocks.**

```
ExternBlock -> ExternBlock :
    OuterAttribute* Visibility? 'unsafe'? Abi '{' InnerAttribute* ExternalItem* '}' -> ExternItemList ;
ExternalItem :
    MacroInvocationSemi | StaticItem | Function | TypeAlias ;
```

Items in an extern block can be marked `safe` or `unsafe`; since the 2024 edition the block
itself must be `unsafe extern`, which is checked after parsing. Like other items, an extern
block can have a visibility (`pub extern "C" {}`), which is rejected after parsing.

## 5. Attributes

```
InnerAttribute :  '#' '!' '[' Attr ']' -> Attr  |  INNER_DOC_COMMENT -> DocComment ;
OuterAttribute :  '#' '[' Attr ']' -> Attr      |  OUTER_DOC_COMMENT -> DocComment ;

Attr :
    Meta
  | 'unsafe' '(' Meta ')' -> UnsafeMeta ;
Meta :
    SimplePath -> PathMeta
  | SimplePath DelimTokenTree -> TokenTreeMeta
  | SimplePath '=' Expression -> KeyValueMeta ;
```

The content of an attribute is a path (`#[test]`), a path followed by a token tree
(`#[derive(Debug)]`) or a path followed by `= expression` (`#[doc = "text"]`). Unsafe attributes
wrap the content in `unsafe(...)`, which does not nest. The token tree is not parsed further:
`cfg`, `cfg_attr` and all other attributes keep their arguments as raw token trees, as rustc's
parser does.

Inner attributes are allowed at the start of a file, a module, a block, a `match` body, an
`impl`, a trait and an extern block, before any item, arm or statement, but not in the blocks
of `if`, `else` and let-else (the flag `NoInnerAttributes`). Outer attributes may precede
items, statements, expressions, fields, enum variants, match arms, parameters, generic
parameters, `where`-clause predicates, struct expression fields and pattern fields. An outer
attribute (or doc comment) that does not precede anything, like one at the end of a block, is
an error.

## 6. Visibility

```
Visibility -> Visibility :           'pub' RestrictionPath? ;
ImplRestriction -> ImplRestriction : 'impl' RestrictionPath ;
MutRestriction -> MutRestriction :   'mut' RestrictionPath ;
RestrictionPath -> VisibilityInner : '(' ('crate' | 'self' | 'super' | 'in' SimplePath) ')' ;
```

`pub(crate)`, `pub(self)` and `pub(super)` name their path directly; any other path needs
`in`: `pub(in crate::a)`. In a tuple field, `pub (crate::X)` is the visibility `pub` followed
by the parenthesized type `(crate::X)`: the parenthesized form is a visibility only if the
token after `crate`, `self` or `super` is `)`. The unstable impl and mut restrictions use the
same paths: `pub impl(crate) trait T {}` can only be implemented in the current crate, and the
field `mut(crate) x: u8` can only be mutated there.

## 7. Generics

```
GenericParams -> GenericParamList :
    '<' (GenericParam (',' GenericParam)* ','?)? '>' ;
GenericParam :
    LifetimeParam | TypeParam | ConstParam ;
LifetimeParam -> LifetimeParam :  OuterAttribute* Lifetime (':' LifetimeBounds?)? ;
TypeParam -> TypeParam :          OuterAttribute* Name (':' TypeParamBounds?)? ('=' Type)? ;
ConstParam -> ConstParam :
    OuterAttribute* 'const' Name ':' Type ('=' (GenericArgsConst | PathIdentSegment -> PathExpr) -> ConstArg)? ;

WhereClause -> WhereClause :
    'where' (WhereClauseItem (',' WhereClauseItem)* ','?)? ;
WhereClauseItem -> WherePred :
    OuterAttribute* Lifetime ':' LifetimeBounds?
  | OuterAttribute* ForLifetimes? Type ':' TypeParamBounds? ;

LifetimeBounds -> TypeBoundList :   (Lifetime -> TypeBound) ('+' (Lifetime -> TypeBound))* '+'? ;
TypeParamBounds -> TypeBoundList :  TypeParamBound ('+' TypeParamBound)* '+'? ;
TypeParamBound -> TypeBound :
    Lifetime
  | TraitBound
  | '(' TraitBound ')'
  | 'use' '<' (UseBoundGenericArg (',' UseBoundGenericArg)* ','?)? '>' -> UseBoundGenericArgs ;
TraitBound :
    ForLifetimes? BoundConstness? 'async'? TypePath
  | ('?' | '!') TypePath ;
BoundConstness :  'const' | '~' 'const' | '[' 'const' ']' ;
ForLifetimes -> ForBinder :  'for' GenericParams ;
```

Attributes on generic parameters are allowed. The bounds after `:` can be missing, and a
bound list may end with `+`. `?Sized` is the only `?` bound that is checked after parsing; at
the parser level, any trait bound can take `?`. The modifiers of a trait bound come in a fixed
order, and a negative bound (`?` or `!`) takes no other modifier: `T: for<'a> const async Tr`
is valid syntax, while `T: async const Tr`, `T: const ?Tr` and `T: for<'a> ?Sized` are errors.
The `~const` and `[const]` modifiers (conditionally const), `async` bounds and `!` bounds are
unstable. A where clause
predicate can bound a lifetime (`'a: 'b`) or a type, possibly behind a `for<'a>` binder. The
binder belongs to the predicate, and the type after it can have a binder of its own:
`where for<'a> for<'b> fn(&'a T, &'b T): Copy`. A lifetime followed by `+` starts a type, so
`where 'a + Tr: Copy` bounds a trait object.

## 8. Paths

Paths come in three flavors that differ in how generic arguments are written:

```
SimplePath -> Path :          '::'? SimplePathSegment ('::' SimplePathSegment)* ;
PathInExpression -> Path :    '::'? PathExprSegment ('::' PathExprSegment)* ;
TypePath -> Path :            '::'? TypePathSegment ('::' TypePathSegment)* ;

PathExprSegment -> PathSegment :  PathIdentSegment PathExprArgs? ;
PathExprArgs :
    GenericArgsTurbofish
  | TURBOFISH '(' (Type (',' Type)* ','?)? ')' -> ParenthesizedArgList FunctionReturnTypeNoBounds?
  | TURBOFISH '(' '..' ')' -> ReturnTypeSyntax ;
TypePathSegment -> PathSegment :  PathIdentSegment TypePathArgs? ;
TypePathArgs :
    GenericArgs
  | GenericArgsTurbofish
  | TURBOFISH? '(' (Type (',' Type)* ','?)? ')' -> ParenthesizedArgList FunctionReturnTypeNoBounds?
  | ReturnTypeSyntax ;
ReturnTypeSyntax -> ReturnTypeSyntax :  TURBOFISH? '(' '..' ')' ;
PathIdentSegment -> NameRef :     Identifier | 'super' | 'self' | 'Self' | 'crate' ;

QualifiedPathInExpression -> Path :  QualifiedPathType ('::' PathExprSegment)+ ;
QualifiedPathInType -> Path :        QualifiedPathType ('::' TypePathSegment)+ ;
QualifiedPathType -> TypeAnchor :    '<' Type ('as' TypePath)? '>' ;
```

In expressions and patterns, generic arguments need the turbofish (`Vec::<u8>::new()`), since
`a < b` must remain a comparison. In types, `::` before the arguments is optional (`Vec::<u8>`
and `Vec<u8>` are the same type, and so are `Fn::(u8)` and `Fn(u8)`). The parenthesized form
`Fn(u8) -> u8` is sugar for the `Fn` traits' arguments. Return type notation (unstable) names
the return type of a method: `T::method(..)`, or `method(..): Send` in generic arguments.

An LALR(1) parser cannot see the turbofish coming. After `a` with `::` as the lookahead, it
must decide whether `a` is a complete segment, but only the token after `::` tells. The token
stream answers in advance: it replaces `::` with `TURBOFISH` when the next token is `<`, `<<`
or `(`, so generic arguments in expressions start with a token of their own.

```
GenericArgs -> GenericArgList :           '<' (GenericArg (',' GenericArg)* ','?)? '>' ;
GenericArgsTurbofish -> GenericArgList :  TURBOFISH '<' (GenericArg (',' GenericArg)* ','?)? '>' ;
GenericArg :
    Lifetime -> LifetimeArg
  | Type -> TypeArg
  | GenericArgsConst -> ConstArg
  | PathIdentSegment TypePathArgs? '=' (Type | GenericArgsConst -> ConstArg) -> AssocTypeArg
  | PathIdentSegment TypePathArgs? ':' TypeParamBounds? -> AssocTypeArg ;
GenericArgsConst :  Block | 'const' Block | Literal | '-' Literal -> PrefixExpr ;
```

The name in an associated item constraint takes the same arguments as a segment of a type
path: `Item<'a> = T`, `X::<T>: Copy`, `method(..): Send`, `method(u8): Send`. A generic
argument that is a single identifier is a type; whether it names a constant is decided after
parsing. Other expressions must be braced: `N` and `{ N + 1 }` are valid, `N + 1`
is not. The first token of a generic argument list may need splitting: `Vec<<T as
Trait>::X>` starts with `<<`.

A qualified path starts with `<`, which inside expressions makes `<` at the start of an
operand a path, never a comparison: `<T>::f()`, `<Vec<u8> as Default>::default()`. A
qualified path in an expression may also start with `<<`, which is split.

## 9. Types

```
Type :
    TypeNoBounds
  | ImplTraitType
  | TraitObjectType ;

TypeNoBounds :
    ParenthesizedType | ImplTraitTypeOneBound | TraitObjectTypeOneBound | TypePath -> PathType
  | QualifiedPathInType -> PathType | TupleType | NeverType | RawPointerType | ReferenceType
  | ArrayType | SliceType | InferredType | BareFunctionType | ForType | MacroInvocation -> MacroType ;

ParenthesizedType -> ParenType :   '(' Type ')' ;
TupleType -> TupleType :           '(' ')' | '(' (Type ',')+ Type? ')' ;
NeverType -> NeverType :           '!' ;
RawPointerType -> PtrType :        '*' ('mut' | 'const') TypeNoBounds ;
ReferenceType -> RefType :         '&' Lifetime? 'mut'? TypeNoBounds ;
ArrayType -> ArrayType :           '[' Type ';' Expression -> ConstArg ']' ;
SliceType -> SliceType :           '[' Type ']' ;
InferredType -> InferType :        '_' ;
ForType -> ForType :               ForLifetimes (BareFunctionType | TypePath -> PathType) ;

ImplTraitType -> ImplTraitType :            'impl' TypeParamBounds? ;
ImplTraitTypeOneBound -> ImplTraitType :    'impl' TypeParamBound? ;
TraitObjectType -> DynTraitType :           'dyn' TypeParamBounds? | BareTraitBounds ;
TraitObjectTypeOneBound -> DynTraitType :   'dyn' TypeParamBound? ;

BareFunctionType -> FnPtrType :
    ('safe' | 'unsafe')? Abi? 'fn' '(' FunctionParametersMaybeNamedVariadic? ')' -> ParamList
    BareFunctionReturnType? ;
BareFunctionReturnType -> RetType :  '->' TypeNoBounds ;
```

`+` separates bounds, which creates the classic ambiguity of trait objects. A type that can
contain bounds (`impl A + B`, `dyn A + B`, or a bare path or lifetime followed by `+`) is a
`Type`, while positions that would make `+` ambiguous accept only `TypeNoBounds`: the pointee
of `&` and `*const`, the target of `as`, the return type of a function pointer. So `&dyn A + B`
is an error and `&(dyn A + B)` is fine. A path type (possibly behind a `for<...>` binder) or a
lifetime followed by `+` is a trait object without `dyn` (`Box<Trait + Send>`,
`Box<'a + Trait>`); that form is an error since the 2021 edition, but the error is reported
after parsing.

`impl` and `dyn` without bounds (`fn f() -> impl {}`) and `safe fn()` are rejected after
parsing. `(T)` is a parenthesized type, `(T,)` a one-element tuple and `()` the unit type. In
the 2015 edition `dyn` is a weak keyword: it starts a trait object only in a type and only when
a bound can follow (an identifier, a lifetime, `?`, `for` or `(`). So `dyn::Path` and `dyn<T>`
are paths, while `dyn Trait` and `dyn (Trait)` are trait objects. The lexer decides by the next
token, and the token stream turns `dyn` back into an identifier where the parser cannot accept a
trait object (`fn dyn() {}`, `dyn(x)`).

Unstable type syntax that rustc's parser accepts but this parser does not support yet: pinned
references (`&pin mut T`, `&pin const T`), unsafe binders (`unsafe<'a> T`), pattern types
(`k#pattern_type(u32 is 1..)`), `k#field_of` and `k#view_type`. (`typeof(expr)` is a reserved
keyword that rustc parses only for error recovery and unconditionally rejects with E0516.)

## 10. Patterns

```
Pattern :                  PatternNoTopAlt | OrPattern ;
OrPattern -> OrPat :       '|'? PatternNoTopAlt ('|' PatternNoTopAlt)+ | '|' PatternNoTopAlt ;

PatternNoTopAlt :
    PatternWithoutRange | RangePattern ;
PatternWithoutRange :
    LiteralPattern | IdentifierPattern | WildcardPattern | RestPattern | ReferencePattern
  | StructPattern | TupleStructPattern | TuplePattern | GroupedPattern | SlicePattern
  | PathPattern | MacroInvocation -> MacroPat ;

LiteralPattern -> LiteralPat :      '-'? Literal ;
IdentifierPattern -> IdentPat :     'ref'? 'mut'? Name ('@' PatternNoTopAlt)? ;
WildcardPattern -> WildcardPat :    '_' ;
RestPattern -> RestPat :            '..' ;
ReferencePattern -> RefPat :        '&' 'mut'? PatternWithoutRange ;
GroupedPattern -> ParenPat :        '(' Pattern<+NoRest> ')' ;
TuplePattern -> TuplePat :          '(' ')' | '(' RestPattern ')' | '(' (Pattern ',')+ Pattern? ')' ;
SlicePattern -> SlicePat :          '[' (Pattern (',' Pattern)* ','?)? ']' ;
PathPattern -> PathPat :            PathInExpression | QualifiedPathInExpression ;
TupleStructPattern -> TupleStructPat :
    (PathInExpression | QualifiedPathInExpression) '(' (Pattern (',' Pattern)* ','?)? ')' ;
StructPattern -> RecordPat :
    (PathInExpression | QualifiedPathInExpression) '{' StructPatternElements? '}' -> RecordPatFieldList ;
StructPatternElements :
    StructPatternField (',' StructPatternField)* (',' RestPattern | ','?)
  | RestPattern ;
StructPatternField -> RecordPatField :
    OuterAttribute* ((NameRef | INT_NUMBER -> NameRef) ':' Pattern | 'ref'? 'mut'? Name -> IdentPat) ;
```

**A single identifier is an identifier pattern**, even where it names a constant or a unit
struct (`None` in `let None = x`): only name resolution can tell. A path pattern needs more than
one identifier: several segments, generic arguments, a leading `::`, or a keyword. In `&mut x`,
`mut` belongs to the reference pattern; `&(mut x)` binds `x` by value and mutably. `&&p` is two
reference patterns (the token is split). `(..)` is a tuple pattern with a rest element, while
any other single pattern in parentheses is a `ParenPat`, which the flag `NoRest` decides.
`Self`, `self`, `super` and `crate` alone are path patterns (`let self = x;` is rejected after
parsing), except that `self` in function parameters is the self parameter (the flag `NoSelf`).

**Or-patterns** are allowed at the top level of match arms, `if let` and `while let`
conditions, and `for` loops; a leading `|` is allowed there too. Function and closure
parameters and `let` statements require parentheses around an or-pattern
(`let (A | B) = x;`): rustc parses the unparenthesized form only to reject it. Inside other
patterns, or-patterns nest freely: `Some(A | B)`.

**Range patterns** have bounds that are literals (possibly negated) or paths:

```
RangePattern -> RangePat :
    RangePatternBound '..=' RangePatternBound
  | RangePatternBound '..' RangePatternBound
  | RangePatternBound '..'
  | '..=' RangePatternBound
  | '..' RangePatternBound
  | RangePatternBound '...' RangePatternBound ;
RangePatternBound :
    LiteralPattern | Name -> IdentPat | PathPattern ;
```

As everywhere, a single identifier is an identifier pattern: in `A..=B`, both bounds are
`IdentPat` nodes.

Inside a slice pattern, the half-open form `a..` is unstable unless it is parenthesized
(`[(a..), b]`), which rustc checks after parsing. The obsolete `a...b` is still parsed and
reported as an error after parsing. A reference pattern cannot directly contain a range:
`&0..5` is an error and must be written `&(0..5)`. The obsolete `&0...5` is the exception: it
is a reference to a range.

`box p` patterns and constant block patterns (`const { 1 }`) were removed from rustc's parser
and are not supported; the same goes for the unstable deref patterns (`k#deref(p)`),
never patterns (`!`) and guard patterns (`(p if c)`) for now.

## 11. Statements and blocks

```
Block -> BlockExpr :  StmtList ;
StmtList -> StmtList :
    '{' InnerAttribute* (';' | Statement)* tailExpr=(Expression<+StmtStart> | ExpressionWithBlock)? '}' ;

Statement :
    StatementItem | LetStatement | ExpressionStatement | SyntaxError ;

LetStatement -> LetStmt :
    OuterAttribute* 'super'? 'let' PatternNoTopAlt (':' Type)?
    ('=' Expression ('else' Block<+NoInnerAttributes> -> LetElse)?)? ';' ;

ExpressionStatement -> ExprStmt :
    Expression<+StmtStart> ';'
  | ExpressionWithBlock ';'? ;
```

The last expression of a block is the block's value (`tailExpr`) and not a statement, even if
it is block-like: in `{ a; if b {} }`, the `if` is a bare expression, while in `{ if b {} a }`
it is an `ExprStmt`. A semicolon right after a block-like expression belongs to its statement.
The parser decides this when it sees the token after the expression: a block-like expression
statement without a semicolon yields to `}` and `;` (it has the lowest precedence).

Statements are where Rust's grammar is least obvious. A block-like expression at the start of
a statement ends the statement without a semicolon, and the parser must not continue it with
an operator, a call or an index:

```rust
fn f() {
    if a {} - 1;        // two statements: `if a {}` and `-1;`
    match x {} (1, 2);  // two statements: a match and a tuple
    {} *x;              // a block and a dereference
    {} || 1;            // a block and a closure
    match x {}.f() + 1; // one statement: `.` and `?` continue a block-like expression
    let y = if a {1} else {2} - 1;  // inside a let, it is a subtraction
}
```

The block-like expressions are block expressions (plain, `unsafe`, `const`, `try`, labeled),
`if`, `match`, `loop`, `while` and `for`, and, at the start of a statement, macro invocations
with braces. Async and gen blocks are not block-like: `async {} - 1;` is a subtraction. After a
block-like expression is continued with `.` or `?`, the expression is no longer block-like and
the usual operators apply.

The grammar models this with a lookahead flag, `StmtStart`, that is passed down only through
the leftmost symbol of each rule. With the flag set, a block-like expression can only be an
operand when a `.` or `?` follows it. Prefix operators and ranges that start a statement pass
the flag on to their operand and end, which can be a block-like expression only as a whole:
`&{} - 1;` subtracts from a borrow of a block, while `&{}(1);` and `x..{} - 1;` are errors.

The same rule applies to match arm bodies: `x => {} - 1` ends the arm after `{}`, and the
following `- 1 => ...` starts the next arm with a negative literal pattern. Macro invocations
with braces are the exception: in an arm body they are ordinary operands, so `x => m! {} | y`
is a bitwise or, and the arm needs a comma. The lookahead flag `InArm` marks arm bodies.

**Let statements** require a semicolon, even at the end of a block. The `else` block of a
let-else statement follows the initializer, but an `else` after an `if` belongs to the `if`:
`let x = if a {} else { return };` has no else block. The pattern cannot be an
unparenthesized or-pattern. `super let` is unstable.

**Items in blocks** are recognized like items in files, except that unforced `default` and
`safe` do not start an item at statement start without a leading visibility (the flag
`InStmt`): `fn f() { default fn g() {} }`, `fn f() { safe fn g() {} }` and
`fn f() { safe static X: u8 = 1; }` are errors, while `pub default fn`, `pub safe static`,
`k#default fn`, `k#safe fn`, `final fn`, `auto trait`, `union` and `macro_rules!` all start
items. A macro invocation at the start of a statement is never an item: it is an expression
statement (with braces, a block-like one).

**Syntax errors.** Error recovery assumes that parentheses, brackets and braces are balanced,
as they are in most code that is being edited. An error is recovered from inside the innermost
bracketed list that can hold a broken element: a block, the items of a file, module, `impl`,
trait or extern block, the fields of a struct, the variants of an enum, match arms,
parameters, arguments, the elements of an array, a tuple or a slice pattern, an index, a
parenthesized expression, pattern or type, a use tree list, the inside of an attribute. The
parser drops back to the start of the broken element, skips tokens until one that can follow
it, always skipping bracketed groups as a whole, and reports what it dropped and skipped as a
`SyntaxProblem` in place of the element:

```rust
foo(a, b c);       // an argument list with `a` and a problem for `b c`
S { a: 1, b: };    // a field `a` and a problem for `b:`
fn f(a: u8, b) {}  // a parameter and a problem for `b`
foo(a,, b);        // a problem for `, b`: it covers at least one token
```

Only if the input ends inside the list, so the brackets were not balanced after all, does the
recovery continue in the enclosing lists. Angle brackets are not structural: an error in
generic parameters or arguments is recovered from in the enclosing statement or item.

## 12. Expressions

### 12.1 Precedence

Operators from the strongest to the weakest binding:

| Operators | Associativity | Node |
|---|---|---|
| paths, literals, parenthesized and block-like expressions | | |
| method calls, field access, `.await`, calls, indexing, `?` | left to right | `MethodCallExpr`, `FieldExpr`, `AwaitExpr`, `CallExpr`, `IndexExpr`, `TryExpr` |
| unary `-` `*` `!` `&` `&mut` `&raw const` `&raw mut` | prefix | `PrefixExpr`, `RefExpr` |
| `as` | left | `CastExpr` |
| `*` `/` `%` | left | `BinExpr` |
| `+` `-` | left | `BinExpr` |
| `<<` `>>` | left | `BinExpr` |
| `&` | left | `BinExpr` |
| `^` | left | `BinExpr` |
| `\|` | left | `BinExpr` |
| `==` `!=` `<` `>` `<=` `>=` | none: `a < b < c` is an error | `BinExpr` |
| `&&` | left | `BinExpr` |
| `\|\|` | left | `BinExpr` |
| `..` `..=` | none: `a..b..c` is an error | `RangeExpr` |
| `=` `+=` `-=` `*=` `/=` `%=` `&=` `\|=` `^=` `<<=` `>>=` | right | `BinExpr` |
| `return` `break` `yield` `become` `do yeet`, closures | prefix, absorbs a full expression | |

Some consequences:

- `-x.f()` is `-(x.f())` and `-x as u8` is `(-x) as u8`.
- `a + b as u8` is `a + (b as u8)`: `as` takes a `TypeNoBounds` and binds tighter than all
  binary operators.
- The operands of ranges are optional, and a range binds weaker than everything but
  assignment: `a || b..c` is `(a || b)..c`, `..a + b` is `..(a + b)`. Neither side of a range
  can be another unparenthesized range, except that the end can start with `..`: `a.. ..b`.
- Ranges and assignments are never the left operand of an operator: `a.. + b`, `.. as u8` and
  `a..b = c` are errors. So after an open range, `&&` and `||` start its end: `1.. && x` is
  `1..(&&x)` and `1.. || x` ends with a closure. Inside an operand, a range that starts with
  `..` is an ordinary operand: `a == ..b` compares with a range.
- A prefix operator applies to a range that starts with `..`, and the range takes the
  operators to its right: `-..5 + 1` is `-(..(5 + 1))`, `&..x` is `&(..x)`.
- A jump expression with an operand absorbs everything to its right: `a + return 1 + 2` is
  `a + (return (1 + 2))`. Without an operand, it is an atom: `return + 1` is
  `(return) + 1`, because `+` cannot start an expression.
- A closure without a return type absorbs a full expression (`|x| x + 1`); a closure with a
  return type must have a block body and is an atom (`|| -> u8 { 1 }()` calls the closure).
- `x as usize < y` is an error: after `as`, `<` starts generic arguments of the type.

### 12.2 Restrictions

Flags parameterize the expression grammar. Regular flags propagate to every nonterminal that
declares them; lookahead flags propagate only through the leftmost symbol of each rule.

**`NoStruct`** forbids struct expressions. It is set for the condition of `if` and `while`,
the scrutinee of `match` and the iterable of `for`, where `x {` must start the body. It
propagates into operands of all operators and into closure bodies, and is cleared inside
parentheses, brackets, braces and argument lists. It also stops a range before `{` and keeps
`break` from taking a `{...}` operand: `for i in 0.. {}` and `while x { break {} }` mean what
they look like. For that, the end of a range and the operand of `break` get the lookahead flag
`NoBrace`, which forbids a block as the leftmost operand. Once the operand of `break` has
started, it is an ordinary expression: `if break S {} {}` breaks with the struct literal
`S {}`.

```rust
if x == S { a: 1 } {}      // error: the struct literal ends the condition early
if x == (S { a: 1 }) {}    // fine
match S { a: 1 } { _ => {} }  // error
```

**Let chains.** `let` expressions are only valid in the condition of `if` and `while` and in
match guards, as the whole condition or as operands of `&&` at its top (`Condition` and
`LetChain`). They cannot be operands of any other operator, of parentheses or of calls, and no
other operator can apply to them: `if a || let x = y {}`, `if (let x = y) {}` and
`if let x = 1..2 {}` are errors. A `let` expression's scrutinee binds tighter than `&&` and
`||`, which cannot appear at its top (the lookahead flag `NoLazyBoolean`), and so do the other
operands of a let chain: `if let Some(x) = a && b {}` is `(let Some(x) = a) && b`, and
`if let x = y || z {}` and `if let x = y && a || b {}` are errors. In `if` and
`while` conditions, let chains are only valid since the 2024 edition, which rustc checks after
parsing; match guards accept them in every edition.

**`NoRange`** is the lookahead flag that keeps a range that starts with `..` from being the
left operand of an operator. Infix ranges and assignments are kept from it by the structure of
the grammar: they are full `Expression`s, while operators take `OperatorExpression`s.

**`StmtStart`** is the lookahead flag of section 11 that keeps block-like expressions from
being continued at the start of a statement or a match arm body.

**`NoAttr`** places outer attributes on the outermost postfix expression, see 12.3.
**`StmtBlock`** keeps block-like statements separate from block-like expressions so their
lookahead sets do not merge.

### 12.3 Primary expressions

```
LiteralExpression -> Literal :
    CHAR | STRING | SUFFIXED_STRING | BYTE | BYTE_STRING | C_STRING | INT_NUMBER | SUFFIXED_INT
  | FLOAT_NUMBER | 'true' | 'false' ;
PathExpression -> PathExpr :
    PathInExpression | QualifiedPathInExpression ;
GroupedExpression -> ParenExpr :   '(' Expression ')' ;
TupleExpression -> TupleExpr :     '(' (Expression ',')+ Expression? ')' | '(' ')' ;
ArrayExpression -> ArrayExpr :
    '[' ((Expression (',' Expression)* ','?)? | Expression ';' Expression) ']' ;
UnderscoreExpression -> UnderscoreExpr :  '_' ;
StructExpression -> RecordExpr :
    (PathInExpression | QualifiedPathInExpression) '{' StructExprFields? '}' -> RecordExprFieldList ;
StructExprField -> RecordExprField :
    OuterAttribute* ((NameRef | INT_NUMBER -> NameRef) ':' Expression | NameRef -> PathExpr) ;
StructBase :  '..' Expression? ;
OffsetOfExpression -> OffsetOfExpr :
    OFFSET_OF_KW '(' Type ',' OffsetOfField ('.' OffsetOfField)* ','? ')' ;
OffsetOfField -> NameRef :  PathIdentSegment | INT_NUMBER ;
```

`_` is an expression only on the left side of an assignment (destructuring assignment), which
is checked after parsing. A struct expression can end with `..base` or a bare `..` (the
latter for destructuring assignment and default field values). Tuple struct fields can be
named by unsuffixed integer tokens: `S { 0: x }`. `k#offset_of(Type, a.b.0)` is the offset of
a nested field (accepting path keywords such as `self`, unsuffixed integers, and unsigned
exponent floats); it is the only built-in syntax behind a forced keyword that this parser
supports.

**Attributes.** Outer attributes can precede any expression and belong to the outermost unary,
postfix or primary expression that starts there (section 3), including on block-like receivers
(`#[a] match x {}.f()` attaches `#[a]` to the `MethodCallExpr`, `let _ = #[a] if x {}()` to
the `CallExpr`). Primary and block-like expressions take attributes unless they are the
receiver of a postfix operator (`NoAttr`), and each postfix rule has a variant that starts
with attributes and takes a receiver without them.

### 12.4 Operators

```
MethodCallExpression -> MethodCallExpr :
    Expression '.' PathIdentSegment
    (GenericArgsTurbofish | ParenthesizedArgsTurbofish | ReturnTypeSyntaxTurbofish)?
    '(' CallParams? ')' -> ArgList ;
FieldExpression -> FieldExpr :           Expression '.' (PathIdentSegment | INT_NUMBER -> NameRef) ;
AwaitExpression -> AwaitExpr :           Expression '.' 'await' ;
CallExpression -> CallExpr :             Expression '(' CallParams? ')' -> ArgList ;
IndexExpression -> IndexExpr :           Expression '[' Expression ']' ;
TryPropagationExpression -> TryExpr :    Expression '?' ;

BorrowExpression -> RefExpr :            '&' ('mut' | 'raw' 'const' | 'raw' 'mut')? Expression ;
DereferenceExpression -> PrefixExpr :    '*' Expression ;
NegationExpression -> PrefixExpr :       ('-' | '!') Expression ;

ArithmeticOrLogicalExpression -> BinExpr :  Expression ('+' | '-' | '*' | ...) Expression ;
ComparisonExpression -> BinExpr :           Expression ('==' | '!=' | ...) Expression ;
LazyBooleanExpression -> BinExpr :          Expression ('&&' | '||') Expression ;
TypeCastExpression -> CastExpr :            Expression 'as' TypeNoBounds ;
AssignmentExpression -> BinExpr :           Expression '=' Expression ;
CompoundAssignmentExpression -> BinExpr :   Expression ('+=' | ...) Expression ;
RangeExpression -> RangeExpr :              Expression? ('..' | '..=') Expression? ;
```

`&&x` is two nested borrows (the token is split). `&raw` is a borrow of the variable `raw`
unless `const` or `mut` follows. `x.f()` is always a method call: a field holding a closure is
called as `(x.f)()`. A tuple field can be called directly: `x.0()`. Tuple indices are
unsuffixed integer tokens (`x.0`, `x.0x1`) or split from floats without a suffix or signed
exponent (`x.0.1`, `x.0e1`, `x.0.1e1`). `x.await` requires the 2018 edition; in 2015 it is a
field.

### 12.5 Expressions with blocks

```
IfExpression -> IfExpr :
    'if' Condition<+NoStruct> Block<+NoInnerAttributes>
    ('else' (Block<+NoInnerAttributes> | IfExpression))? ;
Condition :  Expression | LetChain ;
LetChain :   LetExpression | (OperatorExpression | LetChain) '&&' LetExpression
           | LetChain '&&' OperatorExpression<+NoLazyBoolean> ;
LetExpression -> LetExpr :
    'let' Pattern '=' OperatorExpression<+NoLazyBoolean> ;

MatchExpression -> MatchExpr :
    'match' Expression<+NoStruct> '{' InnerAttribute* MatchArm* '}' -> MatchArmList ;
MatchArm -> MatchArm :
    OuterAttribute* Pattern MatchArmGuard? '=>' (ExpressionWithBlock ','? | Expression<+StmtStart> ',') ;
MatchArmGuard -> MatchGuard :  'if' Condition ;

LoopExpression -> LoopExpr :     LoopLabel? 'loop' Block ;
WhileExpression -> WhileExpr :   LoopLabel? 'while' Condition<+NoStruct> Block ;
ForExpression -> ForExpr :       LoopLabel? 'for' Pattern 'in' Expression<+NoStruct> Block ;
LabeledBlock -> BlockExpr :      LoopLabel StmtList ;
LoopLabel -> Label :             LIFETIME_IDENT ':' ;

UnsafeBlockExpression -> BlockExpr :  'unsafe' StmtList ;
ConstBlockExpression -> BlockExpr :   'const' StmtList ;
AsyncBlockExpression -> BlockExpr :   'async' 'move'? StmtList ;
GenBlockExpression -> BlockExpr :     'async'? 'gen' 'move'? StmtList ;
TryBlockExpression -> BlockExpr :     TryBlockModifier StmtList ;
TryBlockModifier -> TryBlockModifier :  'try' ('bikeshed' Type)? ;
```

The last arm of a match does not need a comma. A label is a non-keyword lifetime followed by a
colon and can precede `loop`, `while`, `for` and plain blocks (`'a: {}`, `'r#static: {}`);
reserved keyword lifetimes (including `'static` and `'_`) are rejected as labels. After `for`,
`<` starts either the generic parameters of a closure binder or a qualified path in the pattern
of a loop; the same lookahead as after `impl` (section 4) decides. So
`for <T as Tr>::C in x {}` is a loop, while in `for <T>::C in x {}` and
`for <Self>::C in x {}` the `<...>` is a binder and the `::` (or `Self`) is an error. Gen
blocks and try blocks are unstable; `gen` is a keyword only since 2024 and `try` since 2018.

### 12.6 Closures and jumps

```
ClosureExpression -> ClosureExpr :
    ClosureHead ('||' | '|' ClosureParameters? '|') -> ParamList
    (Expression | FunctionReturnType Block) ;
ClosureHead :
    ForLifetimes ('const' ('static' ClosureCoroutine?)? | 'static' ClosureCoroutine? | ClosureCoroutine)? 'move'?
  | 'const' ('static' ClosureCoroutine?)? 'move'?
  | 'static' ClosureCoroutine? 'move'?
  | 'async' 'gen'? 'move'?
  | 'move'? ;
ClosureCoroutine :  'async' 'gen'? | 'gen' ;
ClosureParam -> Param :  OuterAttribute* PatternNoTopAlt (':' Type)? ;

ReturnExpression -> ReturnExpr :      'return' Expression? ;
BreakExpression -> BreakExpr :        'break' LabelLifetime? Expression? ;
ContinueExpression -> ContinueExpr :  'continue' LabelLifetime? ;
YieldExpression -> YieldExpr :        'yield' Expression? ;
BecomeExpression -> BecomeExpr :      'become' Expression ;
YeetExpression -> YeetExpr :          'do' 'yeet' Expression? ;
```

A closure's parameters are patterns without top-level alternatives, so `|a| b|` is never an
or-pattern. `||` (or `| |`) is an empty parameter list. `static` closures are coroutines;
`const` closures and `async gen` / `gen` closures are unstable. A closure cannot start with a
bare `gen` (`for<'a> gen ||` and `static gen ||` are allowed), and `const` requires `static`
before a coroutine qualifier (`const static async ||` and `const static gen ||` are allowed;
`const async ||` is rejected). The operand of `break` cannot start with `{` in a `NoStruct`
context. `return`, `break`, `yield` and `do yeet` take an operand only if the next token can
start an expression (`become` and `k#offset_of` do not start an optional operand or range end,
unless preceded by an outer attribute). A jump with an operand can follow a prefix operator:
`!return x` is `!(return x)`.

## 13. Macros

Macros are invoked with a path, `!` and a delimited token tree. The token tree is not parsed:
it is a flat sequence of tokens and nested groups.

```
MacroInvocation -> MacroCall :  (PathInExpression | TypePath) '!' DelimTokenTree ;
DelimTokenTree -> TokenTree :
    '(' TokenTree* ')' | '[' TokenTree* ']' | '{' TokenTree* '}' ;
TokenTree :
    DelimTokenTree | <any token except delimiters> ;

MacroInvocationSemi -> MacroCall :
    OuterAttribute* SimplePath '!' ('(' TokenTree* ')' ';' | '[' TokenTree* ']' ';' | '{' TokenTree* '}') ;

MacroRulesDefinition -> MacroRules :
    OuterAttribute* 'macro_rules' '!' Name ('(' TokenTree* ')' ';' | '[' TokenTree* ']' ';' | '{' TokenTree* '}') ;
MacroDefinition -> MacroDef :
    OuterAttribute* Visibility? 'macro' Name ('(' TokenTree* ')' -> TokenTree)? '{' TokenTree* '}' -> TokenTree ;
```

Where a macro invocation appears decides its node and its path flavor: an item (`MacroCall`,
using `SimplePath`), an expression (`MacroExpr` wrapping `MacroCall`, using `PathInExpression`),
a statement (an `ExprStmt` with a `MacroExpr`, or a tail expression), a type (`MacroType`,
using `TypePath`) or a pattern (`MacroPat`, using `PathInExpression`). As an item or statement,
an invocation with parentheses or brackets needs a semicolon, one with braces does not.
`macro_rules! name {...}` is a macro definition only if a name follows the `!`; otherwise, as in
`macro_rules! {}`, it invokes a macro called `macro_rules`. A syntactic lookahead at the token
after `!` decides. `macro_rules!` takes no visibility. A `macro` definition either has
parenthesized arguments and a braced body (`macro m($x:expr) { $x }`) or only a braced list
of rules (`macro m { ($x:expr) => { $x } }`).

Token trees keep all tokens verbatim as the lexer produced them — glued operators included,
with doc comments as ordinary tokens and without token-stream rewrites or splits. The contents
of `macro_rules` definitions (matchers, transcribers, metavariables) are not parsed.

## 14. Deviations

### Intentional deviations

This parser deviates from rustc and rust-analyzer in a few places, on purpose:

- **Doc comments with stray carriage returns, invalid escapes and malformed numbers.** The
  lexer rejects what rustc's lexer rejects (`0b2`, `0x1.0`, `"\q"`, `b"é"`, `"a"_`, a bare
  CR in a doc comment), even inside macro invocations. rust-analyzer accepts some of these
  and reports others as errors on the token.
- **Emoji in identifiers** are invalid tokens. rustc and rust-analyzer lex an identifier that
  contains emoji as one invalid identifier; this lexer splits it at the first emoji.
  rust-analyzer and this parser reject the token at lex time; rustc's parser accepts it as a
  normal identifier and defers the error to a post-parse pass (`bad_unicode_identifiers`).
- **`a<-b`** is `a < -b`. rustc has a `<-` token and rejects this expression; rust-analyzer
  accepts it like this parser.
- **Splitting never re-glues.** After `>=` is split into `>` and `=`, the `=` is not merged
  with a following `=`, so `Vec::<u8>==x` is an error, as in rustc (rust-analyzer accepts it).
- **The shebang line** follows rustc: comments between `#!` and `[` still make it an inner
  attribute. rust-analyzer only skips whitespace there.
- **Forced keywords with unknown names** (`k#anything`) are invalid tokens. rustc's lexer
  accepts any name and rejects it only where no keyword fits, so `m!(k#anything)` is valid
  there; rust-analyzer reports an error token, like this lexer.
- **Post-lexing edition checks** that rustc performs in its parser (let chains in `if`/`while`
  before 2024, `k#gen` before 2024, and 2015 anonymous trait parameters) are not performed by
  the parser. (Lexical edition rules, keyword lifetime edition rules, and 2015 `dyn`
  contextual fallback *are* implemented.)
- **Assignments after a range.** rustc's parser stops an operand at a range, but not the
  operator that the operand belongs to, so it reads `a = b..c = d` as `(a = b..c) = d` and
  rejects it only later. Here, an assignment is never the left operand of another assignment,
  and this is a syntax error. Likewise, rustc applies an operator after a range that starts
  with `..` to the whole expression on its left (`a == .. + b` is `(a == ..) + b`); this
  parser applies it to the range, as rust-analyzer does.
- **`cfg` and `cfg_attr`** are token trees like all other attributes. rust-analyzer parses
  their predicates.
- **Trivia.** rust-analyzer starts the node of an item at the regular comments that precede
  it. Here, comments and whitespace are never part of a node unless tokens of the node
  surround them.
- **Empty nodes.** rust-analyzer reports an empty `TypeBoundList` after a colon without
  bounds (`T:`), and stretches the parent over the whitespace in front of it. This parser
  reports no list.
- **Parenthesized patterns starting with `..`.** Only `(..)` is a tuple pattern; `(.. | a)` and
  `(..5)` are parenthesized, as in rustc. rust-analyzer reports every parenthesized pattern
  that starts with `..` as a tuple.
- **Attributes on ranges that start with `..`**, as in `#[a] ..x`, are accepted like attributes
  on any other expression. rustc rejects them.
- **Let-else initializers.** rustc rejects an initializer that ends with `}`, as in
  `let x = {} else { return };`, and one that is a lazy boolean expression, as in
  `let x = a && b else { return };`. This parser accepts both (rust-analyzer rejects the
  trailing-brace form and accepts the lazy-boolean form).
- **`impl Trait for .. {}`**, the obsolete syntax of auto trait implementations, is a syntax
  error. rustc's parser still accepts it and rejects it later.
- **A labeled loop as the value of `break`.** In `break 'a: loop {}`, the value of an unlabeled
  `break` is a labeled loop. rustc's parser reads it the same way but requires parentheses
  around the loop; rust-analyzer rejects it. Rejecting it here would take a lookahead flag
  through every expression that can start with a label.
- **Bare trait objects** starting with `(`, `?`, `const`, `~const`, `async` or `use<...>`
  (such as `Box<(Tr) + Send>`, `Box<?Sized + Tr>`, `let x: (Tr) += 1;`, `type T = const Tr;`,
  `impl const T {}`) are syntax errors, as in rust-analyzer. rustc's parser accepts them, but
  bare trait objects are an error since the 2021 edition.
- **Closures that end with an open range.** rustc reads `|| 1.. .f()` as a method call on the
  closure, because the range ends before `.`. Here, a closure with an expression body is never a
  receiver, so this is a syntax error.
- **Macro-call `NO_STRUCT_LITERAL` leak.** rustc fails to reset `NO_STRUCT_LITERAL` when
  continuing a macro call at statement start inside a block, so it rejects
  `if { m!() + S { a: 1 }.b } {}`. This parser and rust-analyzer accept it.
- **Statement-start `static async || 1;`** is accepted as a closure expression statement, like
  `static || 1;` and `static move || 1;`. rustc's `parse_stmt_without_recovery` checks only
  for `static |`/`||`/`move` and therefore commits `static async || 1;` to a `static` item and
  rejects it.
- **Invalid numeric suffixes at the start of a positive literal pattern.** rustc's parser has
  an error-recovery heuristic (`is_lit_bad_ident`, active only when recovery is enabled) that
  rejects `let 1xyz = x;` and `match x { 1.0u8 => {} }` as malformed identifiers while still
  accepting `let -1xyz = x;` and `0..=1xyz`. This parser accepts all numeric literals in
  patterns and leaves suffix validation to later passes, as rust-analyzer does.
- **`& &` in the parameter names of function pointers.** `fn(& &x: u8)` is accepted like
  `fn(&&x: u8)`, because the token stream splits `&&`. rustc's parser decides by looking at the
  tokens and accepts only the glued `&&`.
- **Parenthesized arguments of a method take no return type.** rustc's parser accepts one, as
  in `x.f::(u8) -> [u8]()`; parenthesized arguments are valid only on the `Fn` traits anyway.

### Unsupported syntax

Some syntax that rustc's parser accepts is not supported yet:

- **2015 anonymous trait method parameters** (`trait T { fn f(u8); }`), which would need a
  lookahead over a whole pattern at every parameter of a trait method, because a parameter that
  starts like a type can still be a pattern followed by `:`.
- **Unstable syntax:** delegation (`reuse`), module-level const block items (`const { ... }`),
  const generic function parameters (`fn f(const N: usize)`), function contracts
  (`contract_requires` / `contract_ensures`), tuple-field defaults (`struct S(u8 = 1);`),
  named/attributed/variadic `Fn(...)` parameters (`dyn Fn(x: u8)`, `dyn Fn(#[a] u8)`,
  `dyn Fn(u8, ...)`), pinned references and bindings (`&pin mut T`, `&pin const T`,
  `&pin mut self`, `&pin const self`, `&pin mut x`, `&pin const x`, `&pin mut p`,
  `&pin const p`, `ref pin mut x`, `ref pin const x`), `mut ref` bindings (`mut ref x`),
  unsafe binders (`unsafe<'a> T`, `k#wrap_binder`, `k#unwrap_binder`), deref, never (including
  armless match arms) and guard patterns, `use` capture clauses and postfix `.use` (`use || x`,
  `async use {}`, `x.use`), postfix `.yield` (`x.yield`), postfix `match` (`x.match {}`),
  `move(expr)`, `for await`, and other forced-keyword built-ins (`k#type_ascribe`,
  `k#pattern_type`, `k#field_of`, `k#view_type`).

---

# Appendices

The appendices describe the existing implementations as of the commits listed at the top of
this document. They follow the notation of the main part, with the token names of
rust-analyzer, and name each production after the function that implements it. Every edge
case that is marked as verified was checked against the actual parsers: rustc's parser
through a small driver around `rustc_parse` (`rustc-dump`), and rust-analyzer's through its
`parser` and `syntax` crates (`ra-dump`). Source paths are relative to the respective
repository.

## Appendix A. Grammar implemented by rustc: items, attributes, generics, types and paths

Derived from `compiler/rustc_parse/src/parser/{mod,item,function,attr,generics,ty,path,asm,cfg_select,nonterminal}.rs`
at commit `bdf712ee8` (rustc 1.102.0-nightly 2026-11-21). Expressions, statements, patterns and operator
precedence are in Appendix B and are referenced as `<rustc: parse_expr…>`, `<rustc: parse_pat…>`, `<rustc: parse_stmt…>`.

Legend. **RECOVERY**: parsed only to emit a better error (not part of the language; the parse result is an
error). **EDITION**: behaviour depends on the edition of the token's span. **UNSTABLE(f)**: accepted by the
parser, rejected later unless `#![feature(f)]` (rustc-dump does not check gates, so such input reports
`ok`). **DIFF**: rust-analyzer behaves differently. Evidence: `rc` = verified with `rustc-dump check/ast`,
`ra` = verified with `ra-dump`, `nightly` = verified with `rustc +nightly -Zunpretty=expanded` (needed for
syntax that is parsed during macro expansion: `asm!`, `cfg_select!`). Unless stated, examples use edition 2024.
Note: `ra-dump check` also reports rust-analyzer *validation* errors (e.g. "Unnecessary visibility qualifier",
"At least one trait is required for an object type"); such cases are marked "RA validation", not DIFF.

### Contents

1. Token-level machinery (mod.rs)
2. Modules and item dispatch
3. Item kinds
4. Functions (function.rs)
5. Attributes (attr.rs)
6. Generics and where clauses (generics.rs)
7. Types (ty.rs)
8. Bounds (ty.rs)
9. Paths and generic arguments (path.rs)
10. Macro-adjacent grammars: nonterminals, `cfg_select!`, `asm!`
11. Summary of rustc ↔ rust-analyzer differences

---

### 1. Token-level machinery (mod.rs)

rustc parses a `TokenStream` of *glued* tokens (`>>`, `::`, `&&`, `..=`, `<-` are single tokens; delimiters are
already matched into token trees by the lexer's token-tree builder). The parser splits glued tokens on demand
(§1.3). Comments are gone; doc comments are `DocComment` tokens.

#### 1.1 Keywords and contextual keywords

```
check_keyword(kw)        // token.is_keyword(kw): non-raw ident (Normal or k#forced) whose symbol == kw
eat_keyword(kw)          // check + bump
check_keyword_case / eat_keyword_case(kw, Case::Insensitive)   // RECOVERY: ASCII case-insensitive match + error
is_kw_followed_by_ident(kw) = kw IDENT_non_reserved            // raw identifiers count as non-reserved
eat_forced_keyword_noexpect(kw) = 'k#kw'                       // only the forced spelling matches
```

Keyword classes (rustc_span `symbol.rs`): strict (`as break const … while`), reserved-unused
(`abstract become box do final macro override priv typeof unsized virtual yield`), edition-reserved
(`async await dyn try` from 2018, `gen` from 2024), special (`_`, `$crate`, `{{root}}`), and *weak*
keywords that are ordinary identifiers except where a production checks them:
`auto catch contract_ensures contract_requires default deref field_of macro_rules offset_of pattern_type pin
raw reuse safe type_ascribe union unwrap_binder view_type wrap_binder yeet`.

**Edge cases**
- `is_keyword` ignores the edition: `async`, `dyn`, `gen`, `try` *match* in every edition; productions that care
  test `token_uninterpolated_span().at_least_rust_20xx()` or `Ident::is_reserved()` themselves (e.g. 2015
  `const async: u8 = 1;` is a const named `async`, 2018 it is a broken fn header). EDITION; rc.
- Raw identifiers never match keywords: `r#macro_rules! m {}` is a call of macro `r#macro_rules` (error at `m`);
  `fn f() { r#auto trait T {} }` is an expression statement (error). rc.
- Forced keywords `k#kw` (lexer, EDITION ≥ 2021, UNSTABLE(forced_keywords); before 2021 `k#…` lexes as `k` `#` …)
  satisfy every `check_keyword(kw)` and are always *reserved*, so `k#foo` can never be an identifier.
  `k#field_of`, `k#pattern_type`, `k#view_type` (types, §7) and `k#offset_of` etc. (Appendix B) are recognised only
  in forced form; `type T = pattern_type;` is an ordinary path. rc+ra.
- Case-insensitive retry: `parse_item_kind` re-runs all its keyword tests with `Case::Insensitive` when nothing
  matched and the token is an identifier not followed by `!`/`::`: `Fn f() {}`, `STRUCT S;`, `Use a;` parse with
  error "keyword … written in the wrong case". RECOVERY; rc. Visibility is not covered: `Pub fn f() {}` is a plain
  error. rc. (rust-analyzer has no such recovery; both report errors.) ra.

#### 1.2 Identifiers

```
parse_ident               = IDENT                      // incl. r#raw; reserved -> error (recovered, except k#…)
parse_path_segment_ident  = 'self' | 'super' | 'crate' | 'Self' | '$crate' | '{{root}}' | parse_ident
parse_ident_or_underscore = '_' | parse_ident          // `use … as _`, `extern crate … as _`, `const _`
parse_field_name          = INT_NUMBER | parse_ident   // suffix on the integer -> error (InvalidLiteralSuffixOnTupleIndex)
```

**Edge cases**
- `r#self`, `r#super`, `r#crate`, `r#Self`, `r#_` are rejected by the lexer ("cannot be a raw identifier"): `use r#self;`
  errors in rustc. DIFF: rust-analyzer accepts `use r#self;`. rc+ra.
- `$crate` is produced only by macro expansion; in source `$crate::m!()` / `type T = $crate::a;` are errors (`$` token). rc+ra.
- `_` is a reserved identifier, so `fn _() {}`, `union _ {…}`, `struct S { _: u8 }` are errors (unnamed struct
  fields no longer exist); only `const _`, renames and enum variants (`parse_field_ident`, §3.11) accept `_`. rc+ra.

#### 1.3 Token splitting (`break_and_eat` and friends)

`break_and_eat(tok)`: if the current token is `tok`, bump; else if `token.kind.break_two_token_op(1)` yields
`(tok, rest)`, consume the first character and leave `rest` as the current token. Wrappers:

| helper | expects | splits |
|---|---|---|
| `eat_lt` / `expect_lt` | `<` | `<<`→`<` `<`, `<=`→`<` `=`, `<<=`→`<` `<=`, `<-`→`<` `-` (increments `unmatched_angle_bracket_count`) |
| `expect_gt` | `>` | `>>`→`>` `>`, `>=`→`>` `=`, `>>=`→`>` `>=` |
| `eat_plus` | `+` | `+=`→`+` `=` |
| `expect_and` | `&` | `&&`→`&` `&`, `&=`→`&` `=` |
| `expect_or` | `\|` | `\|\|`→`\|` `\|`, `\|=`→`\|` `=` (closures, Appendix B) |

**Edge cases**
- Generic closing: `let x: A<B<C<u8>>>= y;` splits `>>>=` three times. rc+ra.
- `parse_qpath` closes with plain `expect(Gt)` (no splitting); this is safe because the qpath `>` is always
  followed by `::`. `type T = <<X as Tr>::Y as Tr2>::Z;` uses `eat_lt` on `<<`. rc+ra.
- Type-style generic args start on `<`, `<<` **and `<-`**: `type T = A<-1>;` and `x::<-1>()` are valid. They do
  **not** start on `<=`: `type T = A<=B>;` is an error. rc+ra.
- `&&T` in types and `&&pat` are split with `expect_and`; `type T = &&mut u8;` = `&(&mut u8)`. rc+ra.
- `+=` after a bound list is split: in `let x: dyn A+= 1;` `eat_plus` turns `+=` into `+` `=`, the bound list
  ends with a trailing `+`, and `=` starts the initializer (same for `impl A+=`). rc+ra (both accept).
  With a parenthesized bound, `let x: (Tr)+= 1;` is also accepted by rustc (`is_like_plus` covers `+=`). rc.
  DIFF: rust-analyzer rejects the parenthesized form. ra.

#### 1.4 Delimited sequences

```
parse_seq_to_before_tokens(closes, sep, f) = ( f ( sep f )* sep? )?   // stops at any close delimiter or EOF
parse_delim_comma_seq(open, close, f)      = open ( f ( ',' f )* ','? )? close
parse_paren_comma_seq(f)                   = parse_delim_comma_seq('(', ')', f)
```

**Edge cases**
- Every comma list built on these accepts an empty list and a trailing comma (`use a::{};`, `struct S();`,
  `fn f(self,)`, `Fn(u8,)`, `use<'a,>`). rc+ra.
- Missing-separator recovery: if `f` parses after a missing `,` the error "missing `,`" is emitted and parsing
  continues (RECOVERY); a lone `,` (`A<,>`) is an error. rc.

#### 1.5 Token trees and delimited arguments

```
parse_token_tree  = '(' TT* ')' | '[' TT* ']' | '{' TT* '}' | <any non-delimiter token>   -> TokenTree
parse_tokens      = parse_token_tree*        // until a close delimiter or EOF
parse_delim_args  = '(' TT* ')' | '[' TT* ']' | '{' TT* '}'                          -> DelimArgs { delim, tokens }
parse_attr_args   = parse_delim_args                                                   -> AttrArgs::Delimited
                  | '=' <rustc: parse_expr_force_collect>                              -> AttrArgs::Eq
                  | /* empty */                                                        -> AttrArgs::Empty
```

**Edge cases**
- `DelimArgs::need_semicolon()` is "delimiter is not `{}`"; item/statement macro calls with `()`/`[]` need `;` (§3.12).
- Delimiter matching is the lexer's job; inside `TT*` anything goes (`m!(fn fn fn);`). rc.
- `parse_attr_args` accepts an arbitrary expression after `=`: `#[a = 1 + 2]`, `#[a = b]`, `#[a = 1u8]`,
  `#[doc = include_str!("x")]` all parse; validity is checked later by attribute parsing. rc+ra.

#### 1.6 Small qualifier parsers

```
parse_safety           = 'unsafe' | 'safe' | ε                            -> Safety::{Unsafe,Safe,Default}
parse_constness        = 'const' ε                                        -> Const::{Yes,No}
                         // not taken when followed by '{' (const block) or when check_const_closure:
                         // 'const' followed by 'move' | 'use' | 'static' | '||' | '|'
parse_coroutine_marker = 'async' ('gen')? | 'gen'                         -> CoroutineKind::{Async,AsyncGen,Gen}
                         // 'gen' only if the token's edition >= 2024
parse_extern           = 'extern' parse_abi?                              -> Extern::{None,Implicit,Explicit}
parse_abi              = STRING | RAW_STRING                              // other literal -> error, ABI dropped
parse_mutability       = 'mut'?
parse_mut_or_const     = 'mut' | 'const'
parse_pin_and_mut      = 'pin' ('mut' | 'const') | 'mut'?                 -> (Pinnedness, Mutability)
                         // 'pin' only when the next token is 'mut'/'const'; UNSTABLE(pin_ergonomics)
```

**Edge cases**
- `parse_abi` accepts any literal token and then complains: `extern 1 fn f() {}`, `extern b"C" fn …`,
  `extern c"C" fn …` → "non-string ABI literal"; `extern "C"x fn f(){}` → "suffixes on string literals are invalid".
  `extern r#"C"# fn f() {}` is fine. rc. DIFF: rust-analyzer accepts the suffixed ABI. ra.
- `gen` in edition ≤ 2021 is not a coroutine marker even though `check_fn_front_matter` matches it, so
  `gen fn f() {}` (2021) fails at `gen`. EDITION; rc+ra.
- `const` followed by a const-closure lookahead token is not constness: `const static X: u8 = 1;` and `const || 1;`
  are not items (error "expected item, found keyword `const`"). rc. DIFF: rust-analyzer accepts
  `const static X: u8 = 1;`. ra.

#### 1.7 Visibility and restrictions

```
parse_visibility(fbt) =
    $vis                                                                  // metavar (may be empty)
  | 'pub' '(' 'in' parse_path(Mod) ')'                                    -> VisibilityKind::Restricted{shorthand:false}
  | 'pub' '(' ('crate' | 'self' | 'super') ')'                            -> Restricted{shorthand:true}
  | 'pub'                                                                 -> Public
  | ε                                                                     -> Inherited
  // if fbt == FollowedByType::No and 'pub' '(' does not match the two forms above:
  //   RECOVERY 'pub' '(' parse_path(Mod) ')' with error "incorrect visibility restriction"
parse_impl_restriction = 'impl' parse_restriction | ε                     -> ImplRestriction   UNSTABLE(impl_restriction)
parse_mut_restriction  = 'mut'  parse_restriction | ε                     -> MutRestriction    UNSTABLE(mut_restriction)
parse_restriction      = '(' 'in' parse_path(Mod) ')'
                       | '(' ('crate' | 'self' | 'super') ')'
                       | '(' parse_path(Mod) ')'                          // RECOVERY: "incorrect `impl`/`mut` restriction"
```

**Edge cases**
- The `(` after `pub` is consumed only if followed by `in`, or by `crate`/`self`/`super` and then `)`. With
  `FollowedByType::Yes` (tuple-struct fields, `$vis`) other `(`s are left for the type:
  `struct S(pub (u8, u8));` and `struct S(pub (crate::A));` are a `pub` field of a tuple/paren type, while
  `struct S(pub (crate) u8);` / `struct S(pub (in a) u8);` are restricted. `struct S(pub (crate), u8);` errors
  (no type after `pub(crate)`). rc+ra.
- With `FollowedByType::No` (items, named fields, variants) `pub(a) fn f(){}` and `pub(crate::a) fn f(){}` are
  recovered with an error. RECOVERY; rc+ra(err).
- `pub(in a<T>)` / `pub(in a::<T>)`: the path is Mod-style, generic args are an error. rc+ra.
- `crate fn f(){}` (old `crate` visibility) is gone: `crate` is a path start, so it becomes a macro-call attempt
  and fails at `fn`. `priv fn f(){}` is an error (`priv` is reserved). `pub pub fn` is an error. rc+ra.
- Visibility is parsed on *every* item, assoc item, foreign item, field and enum variant; misplacement is
  diagnosed later: `impl Tr for X { pub fn f(){} }`, `enum E { pub A }`, `pub impl X {}` parse. rc.
  DIFF: rust-analyzer rejects visibility on enum variants (`enum E { pub A }` → error) and flags
  `impl Tr for X { pub fn f(){} }` in validation. ra.
- `mut` restriction is parsed on named and tuple fields right after the visibility: `struct S { pub mut(crate) x: u8 }`,
  `struct S(pub mut(self) u8);`. A bare `mut` must be followed by `(`: `struct S(mut u8);` → "expected `(`". rc.
  `mut(x)` → RECOVERY error; DIFF: rust-analyzer accepts `mut(x)`. rc+ra.

---

### 2. Modules and item dispatch (item.rs)

#### `parse_crate_mod` / `parse_mod` → `ast::Crate`, `ModKind::Loaded`

```
parse_crate_mod = parse_mod(EOF)
parse_mod(term) = parse_inner_attributes ( ';'* parse_item(AllowConstBlockItems::Yes) )* ';'* term
```

**Edge cases**
- Stray `;` between items is consumed with an error "expected item, found `;`" (`maybe_consume_incorrect_semicolon`):
  `struct S {};`, `fn f() {};`, `struct S;;`, `m! {};`. RECOVERY; rc+ra.
- `let x = 1;` / `let mut x = 1;` at item level: dedicated error ("`let` cannot be used for global variables"). rc+ra.
- Inner attributes are accepted only before the first item (`#![a] fn f(){}`); `fn f(){} #![a]` errors. rc+ra.

#### `parse_item` / `parse_item_` → `Option<Item>`

```
parse_item  = parse_item_(FnParseMode{req_name: always, context: Free, req_body: true, allow_const_params: true})
parse_item_ = parse_outer_attributes parse_item_common(attrs, mac_allowed: true, attrs_allowed: false)
```

**Edge cases**
- `recover_vcs_conflict_marker` before/after attributes: `<<<<<<<`/`=======`/`>>>>>>>` lines produce a dedicated
  error. RECOVERY.
- `$i:item` metavariables are spliced as a whole item (`eat_metavar_seq(MetaVarKind::Item)`); outer attributes
  written before `$i` are prepended to it.

#### `parse_item_common` → `ast::Item { attrs, vis, kind, … }`

```
parse_item_common = parse_visibility(FollowedByType::No) parse_defaultness parse_item_kind
```

**Edge cases**
- If `parse_item_kind` returns nothing: a visibility → "visibility `pub` is not followed by an item" (`pub`, `pub;`,
  `pub fun f(){}` with a "did you mean `fn`" hint); `default`/`final` → "`default` is not followed by an item";
  dangling outer attributes at module level → "expected item after attributes/doc comment". RECOVERY; rc+ra.
- `default`/`final` consumed but not used by the item kind → error "a static item cannot be `default`"
  (`default static X: u8 = 1;`, `default struct S;`, `default m!();`). Items that take defaultness: fn, impl, const,
  type alias, delegation. RECOVERY; rc. tests/ui/parser/default-on-wrong-item-kind.rs.
- Statements call this with `mac_allowed = false, attrs_allowed = true, AllowConstBlockItems::No` (see
  `is_path_start_item` below and <rustc: parse_stmt_without_recovery>).

#### `parse_defaultness` → `Defaultness::{Default, Final, Implicit}`

```
parse_defaultness = 'default' &(IDENT_non_raw ∖ 'as')     // UNSTABLE(specialization; min_specialization for fns)
                  | 'final'                               // UNSTABLE(final_associated_functions)
                  | ε
```

**Edge cases**
- `default` is a weak keyword; it is a qualifier only when the next token is a non-raw identifier other than `as`
  (keywords count as identifiers): `default fn`, `default unsafe impl`, `default type T = u8;`. `default!();`,
  `default::m!();`, `default r#fn();` keep `default` as a path. rc+ra.
- `final` is a reserved keyword and is always taken: `final fn f(){}`, `final impl X for Y {}` parse. rc+ra.
- Order is fixed: visibility, then `default`/`final`, then the rest. `pub default fn` ok; `default pub fn` →
  error (and `check_fn_front_matter` is told not to treat `pub` as a misplaced qualifier). rc+ra.
- `unsafe default impl Tr for X {}` is an error (`default` must come first). rc. DIFF: rust-analyzer accepts. ra.

#### `parse_item_kind` → `ItemKind`

Ordered decision list (first match wins; `case` is `Sensitive` on the first pass):

| # | lookahead | production | result |
|---|---|---|---|
| 1 | `use`, unless `is_use_closure` (`use` (`move`\|`async`)? (`\|`\|`\|\|`)) | `parse_use_item` | `ItemKind::Use` |
| 2 | `check_fn_front_matter` (§4) | `parse_fn` | `ItemKind::Fn` |
| 3 | `extern` `crate` | `parse_item_extern_crate` | `ItemKind::ExternCrate` |
| 3' | `extern` (other) | `parse_item_foreign_mod(Safety::Default)` | `ItemKind::ForeignMod` |
| 4 | `is_unsafe_foreign_mod`: `unsafe` `extern` STRING? `{` | `parse_item_foreign_mod` | `ItemKind::ForeignMod` |
| 5 | `parse_global_static_front_matter` | `parse_static_item` | `ItemKind::Static` |
| 6 | `trait` or `check_trait_front_matter` | `parse_item_trait` | `ItemKind::Trait` / `TraitAlias` |
| 7 | `check_impl_frontmatter(0)` | `parse_item_impl` | `ItemKind::Impl` |
| 8 | `const` `{` (only if const block items allowed) | `parse_const_block_item` | `ItemKind::ConstBlock` |
| 9 | `parse_constness` = `const` | `parse_const_item` | `ItemKind::Const` |
| 10 | `is_reuse_item` | `parse_item_delegation` | `ItemKind::Delegation` / `DelegationMac` |
| 11 | `mod`, or `unsafe` `mod` | `parse_item_mod` | `ItemKind::Mod` |
| 12 | `type` | `parse_type_alias` | `ItemKind::TyAlias` |
| 13 | `enum` | `parse_item_enum` | `ItemKind::Enum` |
| 14 | `struct` | `parse_item_struct` | `ItemKind::Struct` |
| 15 | `union` IDENT_non_reserved | `parse_item_union` | `ItemKind::Union` |
| 16 | `macro` | `parse_item_decl_macro` | `ItemKind::MacroDef{macro_rules:false}` |
| 17 | `is_macro_rules_item` | `parse_item_macro_rules` | `ItemKind::MacroDef{macro_rules:true}` |
| 18 | ident ∈ {`import`,`using`,`include`,`require`} not followed by `!`/`::` | RECOVERY: parse as `use` + error | — |
| 19 | `pub` seen and ident not followed by `!`/`::` | RECOVERY `recover_missing_kw_before_item` | — |
| 20 | ident not followed by `!`/`::`, first pass | retry 1–17 with `Case::Insensitive` | RECOVERY |
| 21 | macros allowed and `check_path` | `parse_item_macro` | `ItemKind::MacCall` |
| 22 | otherwise | none | — |

`ItemKind::GlobalAsm` and `ItemKind::TestBinderConstraints` are never produced by this dispatch (built-in macro
expansion only).

**Edge cases**
- Order matters for overlapping prefixes: `unsafe extern "C" fn` is caught by row 2, `unsafe extern "C" {}` by row 4,
  `unsafe static` by row 5, `unsafe trait`/`unsafe auto trait` by row 6, `unsafe impl` by row 7, `unsafe mod` by row 11;
  `const fn` by 2, `const trait` by 6, `const impl` by 7, `const {` by 8, `const X` by 9. rc.
- `unsafe {}` / `const gen {}` are not items. rc+ra.
- Row 18: `import a::b;` parses as a `use` with error "expected item, found `import`". `include!("x");` is a macro
  (followed by `!`). RECOVERY; rc.
- Row 19: `pub S { x: u8 }` → "missing `struct` for struct definition"; `pub f() {}` → "missing `fn`". RECOVERY; rc.
- Row 21 `isnt_macro_invocation` = "identifier (keywords included) not followed by `!` or `::`". In a trait body
  `x: u8` / `self: Type` give "fields are not allowed in trait definitions". RECOVERY; rc.
- `ItemKind::Mod(Safety, …)`: `unsafe mod m {}` / `unsafe mod m;` parse (`safe mod` does not). rc.
  DIFF: rust-analyzer rejects `unsafe mod`. ra.

#### `isnt_macro_invocation`, `is_path_start_item` (statement context)

```
isnt_macro_invocation = IDENT &(!'!' ∧ !'::')
is_path_start_item    = 'union' IDENT_non_reserved | is_reuse_item | check_trait_front_matter
                      | 'async' 'fn' | is_macro_rules_item            // only the `Yes` case
```

In a block, a statement that starts with a path-start token (`check_path`, not `<`) is parsed as an
expression/macro statement **unless** `is_path_start_item` holds (<rustc: parse_stmt_without_recovery>). Hence
weak keywords that introduce items only work at statement level if listed here.

**Edge cases**
- `fn f() { default fn g() {} }` and `fn f() { safe fn g() {} }` / `safe static X: u8 = 1;` are **errors** in
  statement position (`default`/`safe` are parsed as path expressions). rc. DIFF: rust-analyzer accepts
  `default fn g(){}` inside a block. ra.
- Accepted in blocks: `auto trait X {}`, `union U { x: u8 }`, `macro_rules! m {}`, `reuse a::b;`,
  `unsafe static X: u8 = 1;`, `impl(crate) trait T {}`, `const trait T {}`, `final fn g(){}`, 2024 `gen fn g(){}`. rc.
- 2015: `async` is an identifier, so `fn f() { async fn g() {} }` relies on the `async fn` test; it then gets the
  "`async fn` is not permitted in Rust 2015" error. EDITION; rc.
- `is_reuse_item` treats `reuse` followed by `<`/`<<` as a qualified-path delegation, so
  `fn f() { reuse < 5; }` and `reuse << 1;` are parse **errors** even if `reuse` is a local variable;
  `reuse + 1;` is fine. rc. DIFF: rust-analyzer (no delegation support) accepts. ra.

#### `parse_item_list(attrs, parse_item)` → `ThinVec<T>` (bodies of impl, trait, extern block)

```
parse_item_list = '{' parse_inner_attributes item* '}'
```

**Edge cases**
- `;` instead of the braced body (`impl X;`, also for trait and extern bodies) → error "expected `{}`, found `;`",
  then an empty list. RECOVERY; rc+ra(err).
- A non-item (including a stray `;` after `fn f();`) → "non-item in item list"; the rest of the list is skipped.
  `let` gets a "use `const`" hint. RECOVERY; rc+ra.
- A doc comment directly before `}` → error E0584 and skipped. RECOVERY; rc.
- Inner attributes are allowed after `{` in impl, trait and extern blocks (`impl X { #![a] }`). rc+ra.

#### `parse_impl_item`, `parse_trait_item`, `parse_assoc_item` → `AssocItem`

```
parse_impl_item  = parse_assoc_item(FnParseMode{req_name: always, context: Impl,  req_body: true,  allow_const_params: true})
parse_trait_item = parse_assoc_item(FnParseMode{req_name: edition >= 2018, context: Trait, req_body: false, allow_const_params: true})
parse_assoc_item = parse_item_(…, AllowConstBlockItems::DoesNotMatter) then AssocItemKind::try_from(ItemKind)
```

Accepted kinds: `AssocItemKind::{Const, Fn, Type, MacCall, Delegation, DelegationMac}`.

**Edge cases**
- `static` in a trait/impl is converted to an assoc `const` with error "associated `static` items are not allowed". RECOVERY; rc.
- Any other kind (`struct`, `use`, `const {}` block, …) → "struct is not supported in `trait`s or `impl`s" and the
  item is dropped (parse continues). rc. DIFF: rust-analyzer accepts `trait T { struct S; }` / `static` silently
  (left to semantic checks). ra.
- `impl X { fn f(); }`, `impl X { const C: u8; }`, `impl X { type T; }` parse (bodies/values checked later). rc+ra.

#### `parse_foreign_item` → `ForeignItem`

```
parse_foreign_item = parse_item_(FnParseMode{req_name: |_, dots| dots == No, context: Free, req_body: false,
                                             allow_const_params: false}) then ForeignItemKind::try_from
```

Accepted: `ForeignItemKind::{Static, Fn, TyAlias, MacCall}`.

**Edge cases**
- Parameter names are required except for `...`: `extern { fn f(u8, i32); }` is an **error**;
  `extern { fn f(x: u8, ...); }` and `extern { fn f(x: u8, args: ...); }` are fine. rc+ra.
- `const X: u8;` in an extern block → converted to `static` with error "extern items cannot be `const`". RECOVERY; rc.
  DIFF: rust-analyzer accepts it. ra.
- Other kinds (`struct S;`, `const {}`) → error "… is not supported in `extern` blocks", dropped. rc.
  DIFF: rust-analyzer accepts `extern { struct S; }`. ra.
- Bodies, `async`, `safe`/`unsafe` qualifiers parse: `extern { fn f() {} async fn g(); safe fn h(); safe static mut X: u8; }`. rc+ra.
- `extern { fn f(const N: usize); }` → error (const params disabled here). rc.

---
### 3. Item kinds (item.rs)

#### 3.1 `parse_use_item` → `ItemKind::Use(UseTree)`

```
parse_use_item = 'use' parse_use_tree ';'
parse_use_tree = '::'? ( '*' | parse_use_tree_list )      // taken when token is '{' | '*' | '::' followed by '{' | '*'
                                                          //   (a leading '::' becomes a `{{root}}` prefix segment)
               | parse_path(Mod) ( '::' parse_use_tree_glob_or_nested | parse_rename )
parse_use_tree_glob_or_nested = '*'                       -> UseTreeKind::Glob
                              | parse_use_tree_list       -> UseTreeKind::Nested
parse_use_tree_list = '{' ( parse_outer_attributes parse_use_tree ),* '}'     // empty and trailing ',' allowed
parse_rename        = ( 'as' parse_ident_or_underscore )?  -> UseTreeKind::Simple(Option<Ident>)
```

**Edge cases**
- `use *;`, `use ::*;`, `use {};`, `use ::{a, b::{self, c as _}, *};`, `use a::{*, self};` all parse. rc+ra.
- The prefix is a Mod-style path: leading `::`, and `self`/`super`/`crate` in any position, are accepted
  syntactically; generic args are errors (`use a::<T>::b;`, `use a<T>::b;`); `use <T>::a;` is an error. rc+ra.
- Glob and nested lists must end the tree: `use a::*::b;`, `use a::{b}::c;` → "expected `;`" (with a note). rc+ra.
- `use self;`, `use self as x;`, `use crate as x;` parse (validity later); `use a::b as self;` → error (rename is
  IDENT or `_`). rc+ra.
- Nested elements are full trees, so `use a::{::b};` parses (rejected later). rc+ra.
- Attributes in a nested list are parsed and rejected: `use a::{#[cfg(x)] b};` → "attributes are not allowed inside
  imports" (with a split-the-import suggestion). RECOVERY; rc. DIFF: rust-analyzer cannot parse it at all. ra.
- `use a:b;` → RECOVERY "expected `::`, found `:`", rest appended to the path. rc.
- `use || x;` / `use move || x` are `use` closures (`is_use_closure`), not items → item-level error. rc.

#### 3.2 `parse_item_extern_crate` → `ItemKind::ExternCrate(Option<Symbol>, Ident)`

```
parse_item_extern_crate     = 'extern' 'crate' parse_crate_name_with_dashes parse_rename ';'
parse_crate_name_with_dashes = ( 'self' | IDENT ) ( '-' IDENT )*        // dashes: RECOVERY, name joined with '_'
```

**Edge cases**
- `extern crate self as x;` and `extern crate self;` parse (the latter is rejected later). rc+ra.
- `extern crate foo as _;` ok; `extern crate foo-bar;` → error with fix `foo_bar` (RECOVERY). rc.
- `extern crate a::b;`, `extern crate super;` → errors. rc+ra.

#### 3.3 `parse_item_foreign_mod` → `ItemKind::ForeignMod(ForeignMod { extern_span, safety, abi, items })`

```
is_unsafe_foreign_mod  = 'unsafe' 'extern' STRING_LIKE? &'{'        // tree_look_ahead: the ABI may be a metavar
parse_item_foreign_mod = parse_abi? parse_item_list(parse_foreign_item)
                       // RECOVERY: 'extern' ABI? 'unsafe' '{' → error, treated as `unsafe extern`
```

**Edge cases**
- `extern {}`, `extern "C" {}`, `unsafe extern {}`, `unsafe extern "C" { pub safe fn f(); }`. rc+ra.
  tests/ui/rust-2024/unsafe-extern-blocks/extern-items.rs.
- `safe extern {}` is not a foreign module (it is tried as a fn header and fails). `extern "C" unsafe {}` →
  "expected `{`, found keyword `unsafe`" then recovered. RECOVERY; rc.
- `extern "C" fn f() {}` is a function: row 2 of `parse_item_kind` checks `extern` STRING `fn` first.

#### 3.4 `parse_global_static_front_matter`, `parse_static_item` → `ItemKind::Static(StaticItem)`

```
parse_global_static_front_matter = 'static' &( !'move' ∧ !'use' ∧ !'|' ∧ !'||' )
                                 | ( 'unsafe' | 'safe' ) &'static'
parse_static_item = parse_safety 'static' parse_mutability IDENT ( parse_generics /*RECOVERY*/ )?
                    ':' parse_ty ( '=' <rustc: parse_expr> )? ';'
```

**Edge cases**
- `static || 1;`, `static move || 1;` are static closures (Appendix B), not items. rc+ra.
- `unsafe static X: u8 = 1;` and `safe static X: u8 = 1;` parse anywhere; the qualifiers only mean something in
  extern blocks (checked later). rc+ra.
- `static X = 1;` → "missing type for `static` item", type recovered as `_` (RECOVERY); generics → "static items
  may not have generic parameters" (RECOVERY); no where clause (`static X: u8 = 1 where T: Copy;` error). rc+ra.
- `static X: u8;` (no initializer) parses everywhere. rc+ra.

#### 3.5 `parse_const_item`, `parse_const_block_item` → `ItemKind::Const(ConstItem)`, `ItemKind::ConstBlock`

```
parse_const_item = 'const' recover_const_mut? parse_ident_or_underscore parse_generics ':' parse_ty
                   parse_where_clause /*parsed only to diagnose it before '='*/
                   ( '=' <rustc: parse_expr> )? parse_where_clause ';'
recover_const_mut = 'mut' | 'let'                                      // RECOVERY
parse_const_block_item = 'const' <rustc: parse_block>                  // UNSTABLE(const_block_items)
```

**Edge cases**
- `const _: () = ();` ok. `const X: u8;` (no value) parses everywhere. rc+ra.
- Generic const items UNSTABLE(generic_const_items): any `<…>` (even `<>`) or where clause is gated;
  `const X<T: Copy>: u8 = 1 where T: Copy;` parses. rc+ra.
- A where clause *before* `=` → "where clauses are not allowed before const item bodies" (RECOVERY); without a body the
  first where clause is the where clause: `trait T { const X: u8 where Self: Sized; }` ok. rc+ra.
- The type is mandatory: `const X = 1;` → error, recovered as `_`; `const mut X…` / `const let X…` → errors. RECOVERY; rc+ra.
- `const { … }` is an item only where `AllowConstBlockItems::Yes` (module level, `$i:item`). `const {…};` adds a
  stray-`;` error; in statements `const {}` is an inline-const expression; in impl/trait/extern bodies it is parsed and
  rejected ("const block is not supported in `trait`s or `impl`s"). rc. tests/ui/parser/const-block-items/inner-attr.rs.
  DIFF: rust-analyzer has no const block items (`const { assert!(true) }` at module level is an error). ra.
- `try_recover_const_missing_semi` (inside fn bodies only): `const X: T = a` NEWLINE `*b` parsed as a binop with a
  missing `;` is diagnosed. RECOVERY.

#### 3.6 `parse_item_mod` → `ItemKind::Mod(Safety, Ident, ModKind)`

```
parse_item_mod = parse_safety 'mod' IDENT ( ';'                    -> ModKind::Unloaded
                                          | '{' parse_mod('}') )   -> ModKind::Loaded(items, Inline::Yes, spans)
```

**Edge cases**
- Entered only on `mod` or `unsafe mod`: `unsafe mod m {}` and `unsafe mod m;` parse (rejected later);
  `safe mod m {}` → error. rc. DIFF: rust-analyzer rejects `unsafe mod`. ra.
- Inner attributes of the body are appended to the item's attributes (`mod m { #![allow(x)] }`). rc+ra.

#### 3.7 `parse_type_alias` → `ItemKind::TyAlias(TyAlias)`

```
parse_type_alias = 'type' IDENT parse_generics ( ':' parse_generic_bounds )? parse_where_clause
                   ( '=' parse_ty )? parse_where_clause ';'       // second clause -> TyAlias::after_where_clause
```

**Edge cases**
- Both where positions parse: `type T<U>: Bound where U: Copy = u8 where U: Clone;`, `type T where U: Copy = u8;`. rc+ra.
- Bounds only before `=`: `type T = u8: Bound;` → error. rc+ra.
- `type T: Bound;` / `type T;` parse at every level (missing type checked later); `default type T = u8;` in impls. rc+ra.

#### 3.8 `check_trait_front_matter`, `parse_item_trait` → `ItemKind::Trait(Trait)` / `ItemKind::TraitAlias(TraitAlias)`

```
check_trait_front_matter = 'impl' '(' 'in'
                         | 'impl' '(' ( 'crate' | 'self' | 'super' ) ')' SUFFIX
                         | 'impl' '(' … ')' SUFFIX              // looks past the paren token tree; RECOVERY path
                         | SUFFIX
SUFFIX = 'const'? 'unsafe'? 'auto'? 'trait'
parse_item_trait = parse_impl_restriction parse_constness parse_safety 'auto'? 'trait' IDENT parse_generics
                   ( ':' parse_generic_bounds )?
                   ( '=' parse_generic_bounds parse_where_clause ';'                 -> ItemKind::TraitAlias
                   | parse_where_clause parse_item_list(parse_trait_item) )          -> ItemKind::Trait
```

**Edge cases**
- Qualifier order is fixed: restriction, `const`, `unsafe`, `auto`. `auto unsafe trait T {}` → error. rc+ra.
  UNSTABLE: `auto` (auto_traits), `const trait` (const_trait_impl), `impl(…)` (impl_restriction).
- `auto` is weak: `fn auto() {}`, `auto!();`, `auto::x()` stay paths. rc+ra.
- `impl(crate) trait T {}`, `impl(in a::b) unsafe trait T {}`, `pub impl(self) const trait T {}`,
  `impl(super) const unsafe auto trait T {}` parse. `impl(a) trait T {}` and `impl (A) trait T {}` → "incorrect
  `impl` restriction" (RECOVERY). `impl (u8) {}` and `impl (crate::X) {}` remain inherent impls. rc+ra.
  tests/ui/impl-restriction/feature-gate-impl-restriction.rs.
- Trait alias (UNSTABLE(trait_alias)): `trait T = A + B where Self: C;`, `trait T<U> = A<U>;`; the bound list may be
  empty (`trait T = ;`). Bounds before `=` → "bounds are not allowed on trait aliases"; `auto`/`unsafe`/impl-restricted
  aliases → errors (RECOVERY); `const trait T = …;` is allowed. rc. DIFF: rust-analyzer accepts `unsafe trait T = A;`
  and `auto trait T = A;`. ra.
- Supertraits may be empty (`trait T: {}`); trait items use 2015 anonymous parameters (§4, FnParseMode). rc.

#### 3.9 `check_impl_frontmatter`, `parse_item_impl`, `parse_polarity`, `choose_generics_over_qpath` → `ItemKind::Impl(Impl)`

```
check_impl_frontmatter(n) = ( 'const' | 'unsafe' ){0,2} 'impl'     // detection accepts both orders
parse_item_impl = parse_constness parse_safety 'impl'
                  ( parse_generics )?                     // only if choose_generics_over_qpath(0)
                  ( 'async' )?                            // RECOVERY: "`async` trait implementations are unsupported"
                  parse_polarity
                  ty1:parse_ty_with_generics_recovery     // AllowPlus::Yes
                  ( 'for' ( '..' -> TyKind::Dummy | ty2:parse_ty )
                  | ty2:parse_ty /* RECOVERY: missing `for`, only if the token can begin a type */ )?
                  parse_where_clause
                  parse_item_list(parse_impl_item)        // skipped for `reuse impl`
   // ty2 present: of_trait = TraitImplHeader { defaultness, safety, polarity, trait_ref = ty1 as TyKind::Path(None, _) }
   // ty2 absent : inherent impl, self_ty = ty1; Impl { generics, constness, of_trait, self_ty, items }
parse_polarity = '!' &can_begin_type      -> ImplPolarity::Negative     // UNSTABLE(negative_impls)
               | ε                        -> Positive
choose_generics_over_qpath(i) = '<' ( '>' | '#' | 'const'
                                    | ( LIFETIME | IDENT ) ( '>' | ',' | ':' | '=' | '?' /*RECOVERY*/ ) )
```

**Edge cases**
- Const impls are `const impl Tr for X {}` and inherent `const impl X {}` (UNSTABLE(const_trait_impl)).
  **`impl const Tr for X {}` is an error** "expected a trait, found type": `const Tr` is parsed as a bare trait-object
  type with a `const` modifier (§7, §8). Consequently `impl const T {}` parses as an *inherent* impl of the type
  `const T`. rc. tests/ui/traits/const-traits/syntax.rs, const-impl-recovery.rs. DIFF: rust-analyzer parses
  `impl const Tr for X` as a const trait impl. ra.
- Fixed order `default? const? unsafe? impl`; `unsafe const impl` → "expected `impl`, found keyword `const`";
  `unsafe default impl` → error. rc.
- `impl ! {}` is an inherent impl of the never type (the `!` is not followed by a type start); `impl !! {}` is a
  negative inherent impl → error; `impl const !Tr for X` → error (const + negative). rc. DIFF: rust-analyzer accepts
  `impl !! {}` and `impl const !Tr for X`. ra.
- The trait must be a plain unqualified path type: `impl (Tr) for X`, `impl <X as Tr>::Y for Z`,
  `impl for<'a> Tr<'a> for X`, `impl Tr + Send for X` → "expected a trait, found type"; `impl impl Tr for X` → RECOVERY
  "unexpected `impl` keyword". rc. DIFF: rust-analyzer accepts all four. ra.
- `impl for X {}` → "missing trait in a trait impl"; `impl Tr X {}` → "missing `for` in a trait impl" (RECOVERY). rc.
- `impl Tr for .. {}` (pre-1.0 auto impl) parses into `TyKind::Dummy` and is rejected after cfg expansion. rc `ok`.
  DIFF: rust-analyzer rejects it. ra.
- Inherent impls with `unsafe`, `!` or `default` → errors after parsing ("inherent impls cannot be …"). RECOVERY; rc.
- Any type is a valid inherent self type (`impl dyn Tr {}`, `impl &X {}`, `impl fn() {}`); the self type of a trait
  impl allows `+` (`impl Tr for X + Send {}`). rc+ra.
- Generics vs qualified self type: `impl <T>::X {}` is `impl<T> ::X {}` (the ambiguous `<` IDENT `>` `::` case
  resolves to generics); `impl <T as Tr>::X {}`, `impl <Vec<T>>::X {}`, `impl <[T]>::X {}`, `impl<T> ::a::B<T> {}`
  behave as expected. rc+ra.
- `parse_ty_with_generics_recovery` passes the impl generics down so `impl Foo<const N: usize>` gets a "move this to
  the impl generics" suggestion (RECOVERY).

#### 3.10 Delegation: `is_reuse_item`, `parse_item_delegation`, … → `ItemKind::Delegation` / `ItemKind::DelegationMac`

```
is_reuse_item = 'reuse' &( path_start ∖ '::' )         -> ReuseKind::Path   // path_start includes '<', '<<'
              | 'reuse' &check_impl_frontmatter(1)     -> ReuseKind::Impl
parse_item_delegation      = 'reuse' ( parse_path_like_delegation | parse_impl_delegation )   // UNSTABLE(fn_delegation)
parse_path_like_delegation = ( '<' parse_qpath(Expr) | parse_path(Expr) )
                             ( '::' ( '*'                                                        -> Glob
                                    | '{' ( parse_path_segment_ident ( 'as' IDENT )? ),* '}' )   -> List
                                    parse_delegation_body                        -> ItemKind::DelegationMac
                             | ( 'as' IDENT )? parse_delegation_body )           -> ItemKind::Delegation
parse_impl_delegation = parse_item_impl(is_reuse) parse_delegation_body
                      // -> ItemKind::Impl containing one AssocItemKind::DelegationMac { prefix: trait path, Glob }
parse_delegation_body = <rustc: parse_block> | ';'
```

**Edge cases**
- All forms: `reuse a::b;`, `reuse a::b as c;`, `reuse a::b { self.0 }`, `reuse Trait::*;`,
  `reuse Trait::{a, b as c,};`, `reuse Trait::{self};`, `reuse <S as Trait>::f;`, `reuse <S as Trait>::*;`,
  `reuse <S as Trait>::{a, b} { self.0 }`, `reuse impl Trait for S { self.0 }`, `reuse unsafe impl Trait for S;`,
  `reuse const impl Trait for S;`. Paths are Expr style (`reuse Tr::f::<T>;`, `reuse a::<T>::b;`). rc.
- The `<…>::{…}`/`<…>::*` forms are why `parse_qpath` skips segment parsing when `::{`/`::*` follows.
- List suffixes are single segments: `reuse Tr::{a::b};` error; `reuse Tr::{a as self};` error. rc.
- `reuse ::a::b;` is deliberately not delegation (macro-call compatibility) → error; `reuse impl S {…}` → "only trait
  impls can be reused". rc.
- Valid in modules, impls/traits (`impl X { reuse Tr::f; }`) and blocks. See `is_path_start_item` for the
  `reuse < 5` statement pitfall. rc.
- DIFF: rust-analyzer has no delegation (every form errors). ra.

#### 3.11 Structs, unions, enums and fields

##### `parse_item_struct` → `ItemKind::Struct(Ident, Generics, VariantData)`

```
parse_item_struct = 'struct' IDENT parse_generics
  ( parse_struct_where_clause ( /*RECOVERY tuple body*/ ';'          -> VariantData::Tuple
                              | ';'                                  -> VariantData::Unit
                              | parse_record_struct_body )           -> VariantData::Struct
  | ';'                                                              -> VariantData::Unit
  | parse_record_struct_body                                         -> VariantData::Struct
  | parse_tuple_struct_body parse_where_clause ';' )                 -> VariantData::Tuple
```

**Edge cases**
- Where-clause position depends on the shape: `struct S<T> where T: Copy { x: T }`, `struct S<T> where T: Copy;`,
  but `struct S<T>(T) where T: Copy;`. `struct S<T> { x: T } where T: Copy;` and `struct S<T>(T) where T: Copy {}` →
  errors. rc+ra.
- `struct S<T> where T: Copy, (T);` → RECOVERY "where clauses are not allowed before tuple struct bodies" (tried only
  when a predicate fails to parse; `where T: Copy, (T): Copy;` is an ordinary predicate). Pitfall:
  `struct S<T> where T: Copy (T);` (no comma) is a **valid unit struct** with bound `Copy(T)` (parenthesized
  generic args). rc+ra.
- `struct S {};` → stray-`;` error; `struct S` EOF → "expected `where`, `{`, `(`, or `;` after struct name". rc+ra.

##### `parse_item_union` → `ItemKind::Union(Ident, Generics, VariantData)`

```
parse_item_union = 'union' IDENT parse_generics parse_where_clause? parse_record_struct_body
```

**Edge cases**
- Record bodies only: `union U(u8);`, `union U;` → errors. rc+ra.
- Entered only on `union` + non-reserved identifier (`parse_item_kind` row 15): `union!();`, `union::m!();`,
  `let union = 1; union::x();` are paths; `union r#fn { x: u8 }` is a union; `union fn {}`, `union _ {}` → errors. rc+ra.

##### `parse_item_enum`, `parse_enum_variant` → `ItemKind::Enum(Ident, Generics, EnumDef)`, `ast::Variant`

```
parse_item_enum    = 'enum' IDENT parse_generics parse_where_clause
                     '{' ( recover_inner_attributes? parse_enum_variant ),* '}'
parse_enum_variant = parse_outer_attributes parse_visibility(No) recover_nested_adt_item
                     parse_field_ident("enum")                       // IDENT or '_'
                     ( parse_record_struct_body                      -> VariantData::Struct
                     | parse_tuple_struct_body                       -> VariantData::Tuple
                     | ε )                                           -> VariantData::Unit
                     ( '=' <rustc: parse_expr_anon_const> )?         // disr_expr
```

**Edge cases**
- `enum E { _ }`, `enum E { _(u8) }`: unnamed variants, UNSTABLE(unnamed_enum_variants). rc+ra.
- A discriminant may follow any variant shape (`B(u8) = 2`, `C { x: u8 } = 3`); it is a full expression. rc+ra.
- Variant visibility parses (rejected later). DIFF: rust-analyzer rejects `enum E { pub A }`. ra.
- RECOVERY: `enum E;` ("expected `{}`"), `enum struct E {…}`, `enum E { m!() }` ("macros cannot expand to enum
  variants", consumed), `enum E { #![a] A }`, nested `enum E { struct S {} }`. `enum E { A<T> }` and
  `enum E { x: u8 }` are errors (the latter may get a "use `struct`" hint). rc.

##### Fields: `parse_record_struct_body`, `parse_field_def`, `parse_single_struct_field`, `parse_name_and_ty`, `parse_field_ident`, `parse_unsafe_field`, `parse_tuple_struct_body` → `FieldDef`

```
parse_record_struct_body  = '{' ( recover_inner_attributes? parse_field_def )* '}'
parse_field_def           = parse_outer_attributes parse_visibility(No) parse_mut_restriction parse_unsafe_field
                            parse_single_struct_field
parse_unsafe_field        = 'unsafe'?                     // UNSTABLE(unsafe_fields); `safe` is not accepted
parse_single_struct_field = parse_name_and_ty ( ',' | &'}' | ';' /*RECOVERY*/ | DOC_COMMENT /*RECOVERY*/ )
parse_name_and_ty         = parse_field_ident ':' parse_ty ( '=' <rustc: parse_expr_anon_const> )?
parse_field_ident(adt)    = IDENT                         // reserved -> error, except '_' when adt == "enum"
parse_tuple_struct_body   = '(' ( parse_outer_attributes parse_visibility(Yes) parse_mut_restriction
                                  parse_ty ( '=' <rustc: parse_expr_anon_const> )? ),* ')'
// FieldDef.extras = FieldDefExtras { safety, mut_restriction, default } when any is non-default
```

**Edge cases**
- Modifier order: visibility, `mut(…)`, `unsafe`: `pub mut(crate) unsafe x: u8` ok; `pub unsafe mut(crate) x` and
  `unsafe pub x` → errors. rc. DIFF: rust-analyzer accepts `pub unsafe mut(crate) x`. ra.
- Default field values, UNSTABLE(default_field_values): `struct S { x: u8 = 1, y: Vec<u8> = Vec::new() }`, also
  in unions and record variants. Tuple fields accept them too (parsed speculatively after `=` with a snapshot):
  `struct S(u8 = 1 + 2, (u8));`, `struct S(fn() = || {});`, `enum E { A(u8 = 1) }`. rc. DIFF: rust-analyzer rejects
  tuple-field defaults. ra.
- `unsafe` fields only in record bodies: `struct S(unsafe u8);` → error (it would be ambiguous with
  `struct S(unsafe fn());`, which is a fn-pointer field). `enum E { A { unsafe x: u8 } }` ok. rc+ra.
- Separators: trailing `,` ok; `;` → "struct fields are separated by `,`" (RECOVERY); a missing `,` before an IDENT
  or `#[` → "try adding a comma" (RECOVERY); `Vec<u8>>,` trailing-angle recovery. rc.
- `struct S { #[a] x: u8, #[b] }` → error; `struct S { 0: u8 }` → error; `struct S { r#type: u8 }` ok. rc+ra.
- `parse_field_ident` recovery: `fn f() {}` → "functions are not allowed in struct definitions"; `struct T {}` →
  nested-struct error; `let x: u8` → "remove the `let` keyword". RECOVERY; rc.

#### 3.12 Macros

##### `parse_item_macro`, `eat_semi_for_macro_if_needed` → `ItemKind::MacCall(MacCall { path, args })`

```
parse_item_macro             = parse_path(Mod) '!' parse_delim_args eat_semi_for_macro_if_needed
eat_semi_for_macro_if_needed = ';'      // required iff args.delim != '{}'; missing -> error, item kept
```

**Edge cases**
- `m!();`, `m![];`, `m!{}`, `::m!();`, `a::b::m! {}`; `m!()` without `;` → "macros that expand to items must be
  delimited with braces or followed by a semicolon"; `m! {};` → stray-`;` error. rc+ra.
- Mod-style path: `m::<T>!();` → error; `self::m!()`, `super::m!()`, `crate::m!()` and `Self::m!();` parse. rc.
  DIFF: rust-analyzer rejects `Self::m!();` at item level. ra.
- No token between `!` and the delimiter (`m! x ();` → error); only `macro_rules!` takes a name. rc+ra.
- `pub m!();` → "can't qualify macro invocation with `pub`"; `default m!();` → error. RECOVERY; rc.

##### `is_macro_rules_item`, `parse_item_macro_rules` → `ItemKind::MacroDef(Ident, MacroDef { body, macro_rules: true })`

```
is_macro_rules_item    = 'macro_rules' '!' IDENT          -> Yes { has_bang: true }    // IDENT includes keywords/raw
                       | 'macro_rules' IDENT              -> Yes { has_bang: false }   // RECOVERY: "expected `!`"
parse_item_macro_rules = 'macro_rules' '!' parse_ident ( '!' /*RECOVERY*/ )? parse_delim_args eat_semi_for_macro_if_needed
```

**Edge cases**
- `macro_rules! m { () => {} }`, `macro_rules! m ( () => {} );`, `macro_rules! m [ () => {} ];`. Paren form without
  `;` → error; brace form with `;` → stray-`;` error. rc+ra.
- Definition only when an identifier follows the `!`: `macro_rules!(m);`, `macro_rules! { }`, `macro_rules::m!();` are
  ordinary macro calls (the first gets a "remove the parentheses" hint only if it lacks `;`). `macro_rules! fn {}` is a
  definition that fails "expected identifier, found keyword `fn`"; `macro_rules! r#m {}` ok. rc+ra.
  tests/ui/parser/macro-rules-paren-name-issue-150899.rs.
- RECOVERY: `macro_rules m {…}`, `macro_rules! m! {…}`, `pub macro_rules! m {…}` ("can't qualify macro_rules
  invocation with `pub`"); `macro_rules! m;` → error. rc+ra.

##### `parse_item_decl_macro` → `ItemKind::MacroDef(Ident, MacroDef { body, macro_rules: false })`

```
parse_item_decl_macro = 'macro' IDENT ( '{' TT* '}'                     // body only
                                      | '(' TT* ')' '{' TT* '}' )       // rewritten to `{ (TT*) => {TT*} }`
                      // UNSTABLE(decl_macro)
```

**Edge cases**
- `macro m($x:expr) { $x }`, `macro m { ($x:expr) => { $x } }`, `pub(crate) macro m() {}`; no trailing `;`. rc+ra.
- `macro m [ ];` and `macro m() ();` → errors. `macro` is reserved in every edition (`macro m() {}` works in 2015). rc+ra.

---
### 4. Functions (function.rs)

`FnParseMode` selects per-context behaviour (`req_name(edition, is_dot_dot_dot)` decides whether a parameter must
be `pat: Ty`; `req_body = true` only removes `;` from the *expected* set — `;` is still accepted):

| context (`FnContext`) | req_name | req_body | allow_const_params |
|---|---|---|---|
| free items, statements (`Free`) | always | true | true |
| impl items (`Impl`) | always | true | true |
| trait items (`Trait`) | edition ≥ 2018 | false | true |
| extern-block items (`Free`) | unless the param is `...` | false | false |
| fn-pointer types (`FunctionPtrType`) | never | false | false |
| `Fn(…)` sugar (`ParenthesizedArgumentList`) | never | false | false |

#### `check_fn_front_matter(check_pub, case)` (lookahead only)

```
check_fn_front_matter = 'fn'
                      | QUAL &( 'fn' | QUAL2 )                      // QUAL2: a QUAL that is a *reserved* identifier,
                                                                    // and not followed by 'auto' | 'trait' | 'impl'
                      | 'extern' STRING_LIKE &'fn'                  // tree lookahead (ABI may be a metavar)
                      | 'extern' STRING_LIKE QUAL &('fn' | QUAL)    // only for diagnostics (may_recover)
QUAL = 'pub' /*only if check_pub*/ | 'gen' | 'const' | 'async' | 'unsafe' | 'safe' | 'extern'
// excluded pairs: `unsafe extern … {` (is_unsafe_foreign_mod), `async gen {` / `async gen move {` (blocks)
// with Case::Insensitive the "reserved" restriction on QUAL2 is dropped
```

**Edge cases**
- The second qualifier must be *reserved*: 2015 `const async: u8 = 1;` is a const item named `async`. EDITION; rc+ra.
- `safe` is a weak keyword, hence never a valid *second* qualifier on the first pass: `const safe fn f() {}` is a
  **parse error** (row 9 makes it a const item named `safe`), while `async safe fn f() {}` and 2024
  `gen safe fn f() {}` are **accepted** via the case-insensitive retry of `parse_item_kind` (the keywords are
  correctly cased, so no error is emitted). `const async safe fn f() {}` is accepted directly (`const async` is a
  valid pair, and `parse_fn_front_matter` then takes `safe`). `unsafe safe fn` fails in `parse_fn_front_matter`. rc.
  DIFF: rust-analyzer accepts `unsafe safe fn`, rejects `gen safe fn`. ra.
- `gen` is matched in every edition (`is_keyword` ignores editions) but only consumed in 2024, so 2021
  `gen fn f() {}` errors at `gen`. EDITION; rc+ra.
- `const unsafe trait`, `const unsafe impl`, `const unsafe auto trait` are excluded explicitly; `unsafe auto trait`
  never matches because `auto` is no qualifier. rc+ra.
- With `check_pub` (no `default` seen), `async pub fn` is routed here only to get "visibility `pub` must come
  before `async`" (RECOVERY). `extern "C" unsafe fn` / `extern "C" pub fn` are routed here to get ordering errors. rc+ra.

#### `parse_fn` → `ItemKind::Fn(Fn)` / `AssocItemKind::Fn` / `ForeignItemKind::Fn`

```
parse_fn = parse_fn_front_matter parse_ident parse_generics parse_fn_decl(AllowPlus::Yes, RecoverReturnSign::Yes)
           parse_contract parse_where_clause parse_fn_body
         // Fn { defaultness, ident, generics, sig: FnSig { header: FnHeader, decl: FnDecl }, contract, body: Option<Block> }
```

**Edge cases**
- `fn f::<T>() {}` → "invalid path separator in function definition" (the `::` is skipped by `parse_generics`). RECOVERY; rc.
- `fn f for X {}` → "you might have meant to write `impl` instead of `fn`". RECOVERY; rc.
- `fn fn() {}` / `fn _() {}` → errors; `fn r#fn() {}` ok; 2024 `fn gen() {}` → error (`gen` reserved), 2021 ok. EDITION; rc+ra.
- `fn f();` parses at module level and in impls (body requirement is checked later). rc+ra.
- The where clause comes after the return type and after the (internal) contract clauses. `fn f<T>() where T: Copy -> u8 {}`
  → "return type should be specified after the function parameters" (RECOVERY). rc.

#### `parse_fn_front_matter` → `FnHeader { constness, coroutine_marker, safety, ext }`

```
parse_fn_front_matter = parse_constness parse_coroutine_marker parse_safety parse_extern 'fn'
```

**Edge cases**
- Canonical order `const`, `async`/`gen`/`async gen`, `unsafe`/`safe`, `extern "ABI"`: `pub const async unsafe extern "C" fn`,
  `const async gen unsafe extern "C" fn` parse. rc. DIFF: rust-analyzer rejects the second (`async gen` after `const`). ra.
- Misplaced or duplicated qualifiers directly before `fn` are recovered with a "`const` must come before `async`" /
  "already used" error (`pub async const fn f(){}`). RECOVERY; rc+ra(err).
- `async fn` in 2015 → "`async fn` is not permitted in Rust 2015" (parse continues). EDITION, RECOVERY; rc.
- `gen`/`async gen` UNSTABLE(gen_blocks), edition 2024 only.
- In `FrontMatterParsingMode::FunctionPtrType`, `const` and `async` are parsed and rejected ("an `fn` pointer type
  cannot be `const`/`async`"). RECOVERY; rc.

#### `parse_fn_decl`, `parse_fn_params` → `FnDecl { inputs: ThinVec<Param>, output: FnRetTy }`

```
parse_fn_decl   = parse_fn_params parse_ret_ty
parse_fn_params = '(' ( parse_param_general ),* ')'     // first element may be a self parameter
                // RECOVERY: no '(' (and not 'for') -> "missing parameters for function definition", empty list
```

**Edge cases**
- `fn f -> u8 {}` → RECOVERY error. A failed parameter is replaced by a dummy and parsing skips to `,`/`)`. rc.

#### `parse_param_general(mode, first_param)` → `Param { attrs, pat, ty, has_const_keyword }`

```
parse_param_general = parse_outer_attributes
    ( parse_self_param                                   // error unless first_param (RECOVERY)
    | ( 'const' &IDENT_non_reserved &':' )?              // only if allow_const_params; UNSTABLE(function_arg_const_generics)
      ( <rustc: parse_fn_param_pat_colon> parse_ty_for_param   // if req_name(edition, is '...') or is_named_param
      | parse_ty_for_param                               // pat = PatKind::Missing; must be followed by ',' or ')'
      ) )
```

**Edge cases**
- 2015 trait methods accept bare types: `trait T { fn f(u8, &str); fn h(a::B); fn i(&'a T); fn k(x); }` (each is a
  *type*), and also `fn f(&x: u8)`, `fn g(mut x: u8)`, `fn j(_: u8)` (named via `is_named_param`); `fn f(u8) {}` with a
  body too. 2018+: `trait T { fn f(u8); }` → error. EDITION; rc. tests/ui/anon-params/anon-params-deprecated.rs.
  DIFF: rust-analyzer never supports anonymous parameters ("missing type for function parameter"). ra.
- Non-identifier patterns where names are optional fall into the "type, then not followed by `,`/`)`" path and are
  RECOVERY errors: 2015 `trait T { fn f((a, b): (u8, u8)); }`, `type T = fn((a, b): (u8, u8));` → "patterns aren't
  allowed in methods without bodies / function pointer types". rc.
- `...`: a C-variadic parameter (`TyKind::CVarArgs`) is accepted syntactically in any position and any function kind:
  `fn f(...) {}`, `fn f(x: u8, ..., y: u8) {}`, `fn f(_: ...) {}`, `fn f(x: u8, args: ...)`, `trait T { fn f(...); }`.
  Unnamed `...` in a name-required context only triggers the VARARGS_WITHOUT_PATTERN *lint*. rc+ra.
- `fn f(const N: usize) {}` parses (UNSTABLE(function_arg_const_generics)); `fn f(const _: usize)` → error (needs a
  non-reserved IDENT); disabled in extern blocks and fn pointers. rc. DIFF: rust-analyzer rejects `const N: usize`
  parameters. ra. tests/ui/const-generics/function_arg_const_generics/basic_test.rs.
- Top-level or-patterns need parentheses: `fn f(A | B: u8)` and `fn f(| A: u8)` → "function parameters require
  top-level or-patterns in parentheses"; `fn f((A | B): u8)` ok. rc. DIFF: rust-analyzer accepts `A | B: u8`. ra.
- `fn f(x)` / `fn f(u8)` (2018+) → "expected one of `:`, `@`, or `|`" with suggestions (`parameter_without_type`). RECOVERY; rc+ra.
- `fn f(x: u8 = 1)` → "parameter defaults are not supported" (`parse_ty_for_param` speculatively parses `= expr`). RECOVERY; rc.
- `fn f(#[a] self)` ok; `fn f(x: u8, self)` → "unexpected `self` parameter in function". rc+ra.

#### `parse_self_param` → `Param::from_self` with `SelfKind`

```
parse_self_param = '&' LIFETIME? 'self'                         -> SelfKind::Region(lt, Not)
                 | '&' LIFETIME? 'mut' 'self'                   -> SelfKind::Region(lt, Mut)
                 | '&' LIFETIME? 'pin' 'const' 'self'           -> SelfKind::Pinned(lt, Not)   // UNSTABLE(pin_ergonomics)
                 | '&' LIFETIME? 'pin' 'mut' 'self'             -> SelfKind::Pinned(lt, Mut)
                 | '*' ( 'mut' | 'const' )? 'self'              // RECOVERY "cannot pass `self` by raw pointer"
                 | 'self' ( ':' parse_ty )?                     -> SelfKind::Value(Not) | Explicit(ty, Not)
                 | 'mut' 'self' ( ':' parse_ty )?               -> SelfKind::Value(Mut) | Explicit(ty, Mut)
                 // 'self' here = `self` not followed by '::' (is_isolated_self)
                 // after a `&…self` form, ': Type' is RECOVERY "type not allowed for shorthand `self` parameter"
```
In the AST the parameter is `pat = Pat::Ident(self)` and `ty = ImplicitSelf`, `Ref(lt, ImplicitSelf)`,
`PinnedRef(lt, ImplicitSelf)` or the explicit type.

**Edge cases**
- `self`, `mut self`, `&self`, `&mut self`, `&'a self`, `&'a mut self`, `self: Box<Self>`, `mut self: Box<Self>`. rc+ra.
- `&pin mut self`, `&'a pin const self` parse. rc. DIFF: rust-analyzer rejects both. ra.
- `&&self` is not a self parameter (`&&` is one token here) → parsed as a pattern and fails at `)`. `&self::A`
  (followed by `::`) is a normal parameter; `self::A: u8` is a pattern path. `&mut mut self` → error. `r#self` → lexer
  error. rc+ra.
- `self` is accepted as the first parameter of *any* function syntactically, including free functions (`fn f(self) {}`),
  fn pointers (`fn(&self)`) and `Fn(self)` sugar; it is rejected later. rc+ra.

#### `is_named_param` (lookahead)

```
is_named_param = ( '&' | '&&' | 'mut' )? IDENT ':'        // IDENT = any identifier token: keywords, `_`, raw
               | $pat-metavar followed by ':'
```

**Edge cases**
- Only these shapes count as names when names are optional, so `type T = fn(mut x: u8);`, `fn(&x: &u8)`,
  `fn(_: u8)`, `fn(r#type: u8)` and `dyn Fn(mut x: u8)` parse (patterns rejected later), while `fn(&mut x: &mut u8)`
  (two prefix tokens) goes through the type path and gets the RECOVERY error "patterns aren't allowed in function
  pointer types"; `fn(type: u8)` is routed to pattern parsing and fails on the keyword. rc.
  DIFF: rust-analyzer rejects `fn(mut x: u8)`, `fn(&x: &u8)` and named `Fn(…)` parameters at parse time. ra.

#### `parse_ret_ty(allow_plus, recover_qpath, recover_return_sign)` → `FnRetTy::{Ty, Default}`

```
parse_ret_ty = '->' parse_ty_common(allow_plus, …)
             | ( '=>' | ':' /*only with RecoverReturnSign::Yes*/ ) parse_ty_common(…)    // RECOVERY
             | ε
```

**Edge cases**
- `fn f() => u8 {}` and `fn f(): u8 {}` → "return types are denoted using `->`". RECOVERY; rc. Where clauses use
  `OnlyFatArrow` so `where fn(): Tr` keeps its colon. rc+ra.
- Function items use `AllowPlus::Yes`: `fn f() -> impl A + B {}` and even `fn f() -> Box<dyn A> + Send {}` (a bare
  trait object `Box<dyn A> + Send`) parse. rc. DIFF: rust-analyzer rejects the latter. ra.
- On a type error after `->`, tokens are skipped to `{`/`}`/`;` and `TyKind::Err` is used. RECOVERY.

#### `parse_contract` → `Option<FnContract>`

```
parse_contract = ( 'contract_requires' <rustc: parse_block> )? ( 'contract_ensures' <rustc: parse_expr> )?
               // weak keywords, matched with eat_keyword_noexpect; UNSTABLE(contracts_internals)
```

**Edge cases**
- Internal syntax produced by the contract attribute macros, but accepted in source by the parser:
  `fn f() contract_requires { true } contract_ensures |x| true {}`. rc. DIFF: rust-analyzer rejects. ra.

#### `parse_fn_body` → `Option<Block>`

```
parse_fn_body = ';' | <rustc: parse_block_common> | '=' <rustc: parse_expr> ';' /*RECOVERY*/
```

**Edge cases**
- Inner attributes of the body move to the function item. `fn f() = 1;` → "function body cannot be `= expression;`". rc.

---
### 5. Attributes (attr.rs)

#### `parse_outer_attributes` → `AttrWrapper` (outer `Attribute`s)

```
parse_outer_attributes = ( '#' parse_attribute(InnerAttrPolicy::Forbidden) | DOC_COMMENT )*
```

**Edge cases**
- `#!…` in outer position is parsed by `parse_attribute`, reported ("an inner attribute is not permitted following an
  outer attribute / outer doc comment / in this context"), and dropped: `#[a] #![b] fn f() {}`. RECOVERY; rc.
  rust-analyzer fails at `!` (no recovery). ra.
- An inner doc comment (`//!`, `/*!`) in outer position → "expected outer doc comment" (E0753) and it is turned into
  an outer doc attribute: `fn f() {} //! doc`. RECOVERY; rc+ra(err).
- Doc comments and `#[…]` interleave freely; doc comments become `AttrKind::DocComment(CommentKind, Symbol)`. rc+ra.

#### `parse_inner_attributes` → `AttrVec`

```
parse_inner_attributes = ( '#' &'!' parse_attribute(InnerAttrPolicy::Permitted) | INNER_DOC_COMMENT )*
```

Called at: the start of a crate/`mod` body (`parse_mod`), the start of impl/trait/extern-block bodies
(`parse_item_list`), the start of blocks and fn bodies and of `match` bodies (Appendix B). `recover_inner_attributes`
(enum and struct bodies) parses them and reports "an inner attribute is not permitted in this context" (RECOVERY).

**Edge cases**
- Inner attributes must precede everything else in their body: `#![a] #![b] fn f() {}` ok, `fn f() {} #![a]` error;
  `fn f() { #![a] let x = 1; }`, `impl X { #![a] }`, `extern { #![a] fn f(); }` ok; `struct S { #![a] x: u8 }`,
  `enum E { #![a] A }` errors. rc+ra.

#### `parse_attribute(policy)` → `Attribute { kind: AttrKind::Normal(NormalAttr { item }), style, span }`

```
parse_attribute = '#' '!'? '[' parse_attr_item ']'        // '!' -> AttrStyle::Inner, else Outer
```

**Edge cases**
- Tokens, not characters: `# ! [a] fn f() {}` is an inner attribute, `# [a]` an outer one. rc+ra.
- `#!` not followed by `[` → error with a "looks like a shebang" note when `#!` are adjacent (a real shebang on line 1
  is removed by the lexer). rc.
- `is_valid_for_outer_style` (`cfg`, `cfg_attr`, lint attributes) only affects which suggestion is offered.

#### `parse_attr_item` → `AttrItem { unsafety, path, args }`

```
parse_attr_item = $meta
                | 'unsafe' '(' parse_path(Mod) parse_attr_args ')'      -> unsafety = Safety::Unsafe
                | parse_path(Mod) parse_attr_args                       -> unsafety = Safety::Default
```

**Edge cases**
- `#[unsafe(no_mangle)]`, `#[unsafe(export_name = "x")]` ok; only one `unsafe(...)` layer: `#[unsafe(unsafe(x))]` →
  error. rc. DIFF: rust-analyzer accepts the nested form. ra. tests/ui/attributes/unsafe/double-unsafe-attributes.rs.
- Path is Mod style: `#[::a]`, `#[self::a]`, `#[r#fn]` ok; `#[]`, `#[fn]`, `#[a::<T>]` errors. rc+ra.
- Exactly one argument group: `#[a(b) (c)]` → "expected `]`"; `#[a =]` → "expected expression". `#[a = 1u8]` parses
  (suffix checked later); `#[a(b)]`, `#[a[b]]`, `#[a{b}]` all accepted as `AttrArgs::Delimited`. rc+ra.

#### `parse_meta_item`, `parse_meta_item_kind`, `parse_meta_item_inner`, `parse_meta_seq_top`, `parse_unsuffixed_meta_item_lit` → `MetaItem`, `MetaItemKind`, `MetaItemInner`

These parse the *contents* of built-in attributes (`cfg`, `cfg_attr`, `derive`, …) later, in `rustc_attr_parsing`,
from the `AttrArgs` token stream; the item parser itself never calls them.

```
parse_meta_item       = $meta(has_meta_form) | parse_path(Mod) parse_meta_item_kind
parse_meta_item_kind  = '=' parse_unsuffixed_meta_item_lit             -> MetaItemKind::NameValue
                      | '(' ( parse_meta_item_inner ),* ')'            -> MetaItemKind::List
                      | ε                                              -> MetaItemKind::Word
parse_meta_item_inner = parse_unsuffixed_meta_item_lit                 -> MetaItemInner::Lit
                      | parse_meta_item                                -> MetaItemInner::MetaItem
parse_meta_seq_top    = ( parse_meta_item_inner ( ',' parse_meta_item_inner )* ','? )?   // up to EOF
parse_unsuffixed_meta_item_lit = LITERAL | 'true' | 'false'            // a suffix -> SuffixedLiteralInAttribute error
```

**Edge cases**
- `#[cfg(key = value)]` → "expected unsuffixed literal, found `value`" with a "surround with quotes" suggestion
  (from code; checked at expansion, not by the item parser).

#### `recover_from_outer_attributes`, `recover_inner_attributes`

Where the grammar has no attributes, `recover_from_outer_attributes(target)` parses and reports them: types
(`type T = #[a] u8;`), generic arguments (`X<#[a] u8>`), `cfg_select!` branches. RECOVERY; rc. Summary of where
outer attributes are *accepted* by the parser: items, assoc and foreign items, enum variants, named and tuple fields,
generic parameters (`fn f<#[a] 'a, #[b] T, #[c] const N: usize>()`), where predicates (`where #[cfg(a)] T: Copy`,
UNSTABLE(where_clause_attrs)), fn parameters including `self` (`fn f(#[a] self)`), `Fn(…)` sugar parameters
(UNSTABLE(named_fn_trait_parameters)), `asm!` operands, and in Appendix B statements, expressions, match arms and
struct-literal/pattern fields. Use-tree elements are parsed then rejected (§3.1).

**Edge cases**
- Trailing attributes without a following parameter: `fn f<T, #[a]>()` → "trailing attribute after generic parameter";
  `where #[a] {` → "attribute without where predicates" (tests/ui/parser/where-clause-attrs-without-predicate.rs). rc.
- DIFF: rust-analyzer does not parse attributes on where predicates (`fn f() where #[cfg(a)] T: Copy {}` → error). ra.

---

### 6. Generics and where clauses (generics.rs)

#### `parse_generics` → `Generics { params, where_clause: empty, span }`

```
parse_generics = ( '::' /*RECOVERY*/ )? ( '<' parse_generic_params '>' )?     // `<` via eat_lt, `>` via expect_gt
```

**Edge cases**
- `fn f<>() {}` ok (empty list; `generics.span` non-empty, which is what gates `const X<>: u8`). rc+ra.
- `>` may be split from `>>`/`>=`: `fn f<T: Tr<u8>>() {}`. rc+ra.
- The where clause is parsed separately by each item kind and stored into `generics.where_clause`.

#### `parse_generic_params` → `ThinVec<GenericParam>`

```
parse_generic_params = ( parse_outer_attributes ( 'Self' ','? )? /*RECOVERY*/ GENERIC_PARAM ( ',' … )* ','? )?
GENERIC_PARAM = LIFETIME ( ':' parse_lt_param_bounds )? ( '=' LIFETIME /*RECOVERY*/ )?   -> GenericParamKind::Lifetime
              | parse_const_param                                                        -> GenericParamKind::Const
              | parse_ty_param                                                           -> GenericParamKind::Type
              // a type-start token that is not an IDENT -> RECOVERY "associated type bounds" check, stop
              // anything else (incl. attributes followed by '>') -> stop
```

**Edge cases**
- Kinds may be mixed in any order syntactically: `fn f<T, 'a>()`, `fn f<const N: usize, T>()` parse. rc+ra.
- Trailing comma ok (`fn f<T,>()`); a lone attribute at the end → "trailing attribute after generic parameter". rc+ra.
- `fn f<'a = 'static>()` → "unexpected default lifetime parameter" (RECOVERY); `fn f<Self>()` → error (RECOVERY,
  `Self` skipped); `fn f<for<'a> T>()` → error. rc+ra.
- Also used inside `for<…>` binders, `unsafe<…>` binder types and `where<…>`.

#### `parse_lt_param_bounds` → `GenericBounds` (only `GenericBound::Outlives`)

```
parse_lt_param_bounds = ( LIFETIME ( '+' LIFETIME )* '+'? )?        // `+` via eat_plus
```

**Edge cases**
- Empty and trailing `+` accepted: `fn f<'a:>()`, `fn f<'a: 'b +>()`, `where 'a: {}`. A non-lifetime bound
  (`'a: Copy`) ends the list and the following `,`/`>` check fails. rc+ra.

#### `parse_ty_param` → `GenericParam { kind: Type { default }, bounds, colon_span }`

```
parse_ty_param = IDENT ( ':' parse_generic_bounds )? ( '=' parse_ty )?
               // RECOVERY: `Const N: T` (mistyped const), `T: impl Bound` ("expected trait bound, found `impl Trait` type")
```

**Edge cases**
- `fn f<T:>()` (empty bounds) ok; `fn f<T = u8: Copy>()` (bounds after default) → error; `fn f<T: impl Copy>()` and
  `fn f<Const N: usize>()` → RECOVERY errors. rc+ra.

#### `parse_const_param` → `GenericParam { kind: Const { ty, default: Option<AnonConst> } }`

```
parse_const_param = 'const' IDENT ':' parse_ty ( '=' parse_const_arg )?
                  // RECOVERY: missing ': Ty' when followed by ',' or '>'
```

**Edge cases**
- The default is a const argument (§9): `= 3`, `= -1`, `= M`, `= { 1 + 2 }` ok; `= 1 + 2` and `= a::M` → "expressions
  must be enclosed in braces". rc. DIFF: rust-analyzer accepts `= a::M`. ra.
- `fn f<const N>()` → "expected `:`" (RECOVERY); `fn f<const N: usize: Copy>()` → error (no bounds on const params). rc+ra.

#### `parse_where_clause`, `parse_where_clause_common`, `parse_struct_where_clause` → `WhereClause { has_where_token, predicates }`

```
parse_where_clause = ( 'where' ( ':' )? /*RECOVERY*/ ( parse_generics /*RECOVERY: where<…>*/ )?
                       parse_where_clause_predicates )?
parse_struct_where_clause = parse_where_clause with tuple-struct-body recovery (§3.11)
```

**Edge cases**
- `fn f() where {}` ok (empty clause); `where: T: Copy` → "unexpected colon after `where`"; `where<T> T: Copy` →
  "generic parameters on `where` clauses are reserved for future use" (decided by `choose_generics_over_qpath`). RECOVERY; rc.
- A second `where` (`where T: Copy where U: Copy`, `where T: Copy, where U: Copy`, or `T: Copy + where`) → "cannot
  define duplicate `where` clauses on an item" and parsing continues. RECOVERY; rc.
  tests/ui/parser/duplicate-where-clauses.rs.

#### `parse_where_clause_predicates` → `ThinVec<WherePredicate>`

```
parse_where_clause_predicates = ( PREDICATE ( ',' PREDICATE? )* )?
PREDICATE = parse_outer_attributes                                   // UNSTABLE(where_clause_attrs)
            ( LIFETIME &!('+' | '+=') ':' parse_lt_param_bounds      -> WherePredicateKind::RegionPredicate
            | &check_type parse_ty_where_predicate_kind )            -> WherePredicateKind::BoundPredicate
```

**Edge cases**
- The colon after a region predicate is mandatory: `where 'a {}` → error; `where 'a: {}` ok. rc+ra.
- A lifetime followed by `+` starts a *type* (bare trait object): `fn f() where 'a + Tr: Copy {}` parses as a bound
  predicate on the type `'a + Tr`. rc. DIFF: rust-analyzer requires `:` after the lifetime and errors. ra.
- Trailing comma ok; predicates may start with any type-start token (`(T): Copy`, `<T as Tr>::A: Copy`,
  `fn(): for<'a> Tr`, `&'x T: Tr`). rc+ra.

#### `parse_ty_where_predicate_kind` → `WhereBoundPredicate { bound_generic_params, bounded_ty, bounds }`

```
parse_ty_where_predicate_kind = parse_higher_ranked_binder parse_ty_for_where_clause
                                ( ':' parse_generic_bounds                     // bounds may be empty
                                | ( '=' | '==' ) parse_ty /*RECOVERY: "general type equality constraints are not supported"*/
                                | /*RECOVERY `T:: Bound`*/ )
```

**Edge cases**
- `parse_ty_for_where_clause` = `parse_ty` with `RecoverReturnSign::OnlyFatArrow` so `where fn(): Tr` is not read as
  `fn() -> Tr`. rc+ra.
- The leading `for<…>` belongs to the predicate; a second binder starts the type: `where for<'a> for<'b> &'a &'b T: Tr`
  → error (the type after the second `for<'b>` must be a fn pointer or trait path). rc+ra.
- Equality predicates `where T = u8` / `where T == u8` are parsed only to suggest an associated-item constraint; they
  are errors. RECOVERY; rc.
- `T: 'a + Copy` mixes outlives and trait bounds; `T:` (empty) is accepted. rc+ra.

---
### 7. Types (ty.rs)

#### Entry points (all call `parse_ty_common`)

| function | `+` | top-level `...` | `->` recovery | `T?` recovery | used for |
|---|---|---|---|---|---|
| `parse_ty` | Yes | error ("unexpected `...`", special-cased before dispatch) | `=>`, `:` | yes | default |
| `parse_ty_for_param` | Yes | `TyKind::CVarArgs` | `=>`, `:` | yes | fn parameters (+ RECOVERY `= expr`) |
| `parse_ty_no_plus` | No | error | `=>`, `:` | yes | `&T`, `*T`, fn-pointer/`Fn()` returns |
| `parse_as_cast_ty` | No | error | `=>`, `:` | no | `expr as T` (Appendix B) |
| `parse_ty_no_question_mark_recover` | Yes | error | `=>`, `:` | no | `$t:ty`, metavar reparse |
| `parse_ty_for_where_clause` | Yes | error | `=>` only | yes | where-predicate bounded types |
| `parse_ty_with_generics_recovery` | Yes | error | `=>`, `:` | yes | impl headers |

#### `parse_ty_common(allow_plus, allow_c_variadic, …)` → `Ty { kind: TyKind }`

Ordered dispatch (first match wins):

```
parse_ty_common =
    $ty                                                   // metavar, spliced
  | /*RECOVERY*/ parse_outer_attributes then continue     // "attributes cannot be applied to types"
  | parse_paren_start_ty                                  // '('
  | '!'                                                   -> TyKind::Never
  | parse_ty_ptr                                          // '*'
  | parse_array_or_slice_ty                               // '['
  | ('&' | '&&') parse_borrowed_pointee                   // '&&' split by expect_and
  | parse_typeof_ty                                       // 'typeof' (RECOVERY)
  | '_'                                                   -> TyKind::Infer
  | &check_fn_front_matter parse_ty_fn_ptr(no binder)
  | 'for' '<' … '>' ( &check_fn_front_matter parse_ty_fn_ptr(binder)
                    | ('impl' | 'dyn') … /*RECOVERY "`for<...>` expected after `dyn`"*/
                    | parse_path(Type) finish_parsing_bare_trait_object_ty )
  | parse_impl_ty                                         // 'impl'
  | &can_begin_dyn_ty parse_dyn_ty                        // 'dyn' (edition rules)
  | '<' parse_qpath(Type)                                 -> TyKind::Path(Some(qself), path)   // '<<' split
  | ('const' | 'mut') &'*' parse_ty_c_style_pointer       // RECOVERY
  | &check_path parse_path_start_ty
  | &can_begin_bound parse_bare_trait_object_ty
  | '...'                                                 -> TyKind::CVarArgs if allowed, else error
  | 'unsafe' &'<' parse_unsafe_binder_ty
  | 'k#field_of' parse_ty_field_of | 'k#pattern_type' parse_pat_ty | 'k#view_type' parse_view_ty
  | /*RECOVERY*/ 'true' | 'false' → path `bool` with error; otherwise "expected type"
then: AllowPlus::Yes → maybe_recover_from_bad_type_plus   // '+' after a non-path type: error E0178
      AllowPlus::No  → maybe_report_ambiguous_plus        // `impl`/`dyn` with several bounds: error
      '?' → RECOVERY "invalid `?` in type";  '::' after a non-path type → RECOVERY `<T>::X` suggestion
```

`TyKind::ImplicitSelf` (self parameters), `TyKind::Dummy` (`impl Tr for ..`), `TyKind::Err` (recoveries) are
produced elsewhere; `TyKind::GcaMacro` only by built-in macro expansion.

**Edge cases**
- `[` is tested before `can_begin_bound`, so the maybe-const bound cannot start a bare trait-object type:
  `type T = [const] Tr;` → error (array parse). Likewise `!` is the never type: `type T = !Tr;` → error. rc+ra.
- `type T = true;` → error with "the type is called `bool`". RECOVERY; rc.
- `u8?` → "invalid `?` in type" (RECOVERY); `[T]::X`-style bad qpaths are recovered with a `<[T]>::X` suggestion. rc.

#### `parse_paren_start_ty` → `TyKind::{Tup, Paren, TraitObject}`

```
parse_paren_start_ty = '(' ( parse_ty ),* ')'
  // one element, no trailing comma:
  //   TyKind::Path(None, p) and next is '+' (AllowPlus::Yes) -> bare trait object, first bound `(p)` (Parens::Yes)
  //   TraitObject(None) with exactly one Trait/Outlives bound, no trailing '+' inside, next is '+' -> extend bounds
  //   otherwise -> TyKind::Paren
  // otherwise -> TyKind::Tup (incl. `()`)
```

**Edge cases**
- `()` unit, `(u8,)` one-tuple, `(u8)` paren, `(Tr +)` paren of a trait object with trailing `+`. rc+ra.
- `type T = (Tr) + Send;`, `(for<'a> Tr<'a>) + Send`, `(?Sized) + Tr`, `(Fn(u8) -> u8) + Send` are bare trait objects
  whose first bound is parenthesized. `(dyn Tr) + Send`, `(Tr +) + Send`, `(Tr + Send) + Sync`, `(?Sized + Tr) + Send`
  → "expected a path on the left-hand side of `+`"; `('a) + Tr` → errors. rc. tests/ui/parser/bounds-obj-parens.rs.
  DIFF: rust-analyzer rejects every `(…) + …` form. ra.

#### `parse_ty_ptr`, `parse_ty_c_style_pointer` → `TyKind::Ptr(ty, Mutability)`

```
parse_ty_ptr = '*' ( 'mut' | 'const' ) parse_ty_no_plus      // missing qualifier: RECOVERY, assumes `const`
parse_ty_c_style_pointer = ( 'const' | 'mut' ) '*' parse_ty_no_question_mark_recover    // RECOVERY
```

**Edge cases**
- `*u8` → "expected `mut` or `const` keyword in raw pointer type"; `const* u8` → "raw pointer types must be written
  as `*const T`". RECOVERY; rc+ra(err). `*const Tr + Send` → bad `+` error. `*const dyn A + B` → ambiguous `+`. rc+ra.

#### `parse_array_or_slice_ty` → `TyKind::{Array(ty, AnonConst), Slice(ty)}`

```
parse_array_or_slice_ty = '[' parse_ty ( ';' <rustc: parse_expr_anon_const> ']' | ']' )
                        // RECOVERY: '[' T ( ',' | ':' | '*' )? EXPR ']'  ("you might have meant to use `;`")
```

**Edge cases**
- The element type allows `+` (`[dyn A + B]`); the length is a full expression (`[u8; N + 1]`, `[u8; { N }]`). rc+ra.
- `[u8, 3]`, `[u8 3]` → RECOVERY. rc+ra(err).

#### `parse_borrowed_pointee` → `TyKind::Ref(Option<Lifetime>, ty, Mutability)` / `TyKind::PinnedRef(…)`

```
parse_borrowed_pointee = /*'&' eaten*/ LIFETIME? parse_pin_and_mut parse_ty_no_plus
  // RECOVERY: '&' 'mut' LIFETIME (not followed by '+') -> "lifetime must precede `mut`"
  //           '&' 'dyn' 'mut' -> "`mut` must precede `dyn`"
```

**Edge cases**
- `&'a mut u8`, `&&u8` (split), `&&mut u8`. rc+ra.
- `&pin mut u8`, `&'a pin const u8` are pinned references (UNSTABLE(pin_ergonomics)); `&pin` and `&pin::X` are
  references to a type named `pin` (`pin` only counts before `mut`/`const`). rc. DIFF: rust-analyzer rejects the
  pinned forms. ra.
- The pointee is parsed without `+`: `&dyn A + B`, `&impl A + B`, `&dyn Fn() -> u8 + Send` → "ambiguous `+` in a type";
  `&Tr + Send` → "expected a path on the left-hand side of `+`"; `&(dyn A + B)`, `&(Tr + Send)` ok. rc+ra.
- `&dyn (A + B)` → "incorrect parentheses around trait bounds" (RECOVERY). rc.

#### `parse_typeof_ty` → `TyKind::Err`

```
parse_typeof_ty = 'typeof' '(' <rustc: parse_expr_anon_const> ')'     // always E0516 "reserved but unimplemented"
```

**Edge cases**
- RECOVERY only; `typeof` is a reserved keyword so it can never be a type name. rc+ra(err).

#### `parse_ty_fn_ptr(binder)` → `TyKind::FnPtr(FnPtrTy { ext, safety, generic_params, decl })`

```
parse_ty_fn_ptr = parse_fn_front_matter(FunctionPtrType) ( parse_generics /*RECOVERY*/ )?
                  parse_fn_decl(FnParseMode{req_name: never, FunctionPtrType}, AllowPlus::No)
```

**Edge cases**
- `fn(u8, x: u8, _: u8) -> u8`, `unsafe extern "C" fn(u8, ...)`, `extern fn()`, `extern "C" fn(...)`,
  `extern "C" fn(x: u8, args: ...)`, `fn(#[a] u8)`, `fn(self)` parse. rc+ra.
- `safe fn()` and `safe extern "C" fn()` parse (rejected later). rc. DIFF: rust-analyzer rejects. ra.
- `const fn()`, `async fn()` → "an `fn` pointer type cannot be `const`/`async`"; `fn<'a>(&'a u8)` → "function pointer
  types may not have generic parameters" (lifetimes moved into the binder). RECOVERY; rc. tests/ui/parser/bad-fn-ptr-qualifier.rs.
- The return type is no-plus: `fn() -> Tr + Send` → bad `+` (the `+` follows the whole fn type); `fn() -> dyn A + B`
  → ambiguous `+`; `fn() -> impl Tr` parses. rc+ra.
- Binder forms `for<'a> fn(&'a u8)`, `for<> fn()`, `for<'a,> fn(…)`; `for<T> fn(T)`, `for<const N: usize> fn()`,
  `for<'a: 'b> fn(…)` also parse (rejected by AST validation). rc+ra.
- `fn(const N: usize)` → error (const params disabled). rc+ra.

#### `parse_impl_ty` → `TyKind::ImplTrait(NodeId, GenericBounds)`

```
parse_impl_ty = /*'impl' eaten*/ parse_generic_bounds        // always greedy over '+', even in no-plus contexts
```

**Edge cases**
- `impl Tr + Send`, `impl 'a`, `impl 'a + use<'a>`, and even a bare `impl` (empty bounds) parse. rc.
  RA validation: "At least one trait is required". ra.
- `impl 'a Tr` → "expected `+` between lifetime and Tr" (RECOVERY); `impl A + impl B`, `impl fn()` → errors;
  `for<'a> impl Tr<'a>` → RECOVERY "`for<...>` expected after `impl`". rc.
- In no-plus positions more than one bound (or a trailing `+`) is an error "ambiguous `+` in a type":
  `&impl A + B`, `x as impl A + B`, `impl Fn() -> impl A + B`. rc. DIFF: rust-analyzer accepts the last two. ra.

#### `can_begin_dyn_ty`, `parse_dyn_ty` → `TyKind::TraitObject(bounds, TraitObjectSyntax::Dyn)`

```
can_begin_dyn_ty = 'dyn' ∧ ( edition ≥ 2018 ∨ can_begin_dyn_bound_in_rust_2015(next) )
can_begin_dyn_bound_in_rust_2015(t) = ( path_start(t) ∧ t ∉ { '::', '<', '<<' } ) ∨ t ∈ { '(', '?', LIFETIME, 'for' }
parse_dyn_ty = 'dyn' parse_generic_bounds                    // greedy over '+'
```

**Edge cases**
- EDITION 2015 (`dyn` is an identifier): `dyn::X`, `dyn<X>`, `dyn<<X>::Y>`, `dyn`, `dyn!()` are paths/macros;
  `dyn Tr`, `dyn ?Sized`, `dyn 'a + Tr`, `dyn for<'a> Tr<'a>` and `dyn(X)` are trait objects (`dyn(X)` used to be
  a path with parenthesized args); `dyn const Tr` → error (`const`, `!`, `[`, `async` deliberately excluded). rc+ra.
  tests/ui/dyn-keyword/dyn-2015-edition-keyword-ident-lint.rs.
- 2018+: `dyn::X` is `dyn ::X`; `dyn(Tr)` is a trait object; bare `dyn` parses with no bounds (RA validation error);
  `dyn!()` → "expected a trait, found type". EDITION; rc+ra.
- `dyn dyn Tr`, `dyn A + dyn B` → RECOVERY "invalid `dyn` keyword"; `dyn <X as Tr>::Y` → error. rc.
- In no-plus contexts `dyn A + B` → ambiguous `+` (e.g. `Box<dyn Fn() -> dyn Tr + Send>`). rc. DIFF: rust-analyzer
  accepts that one. ra.

#### `parse_path_start_ty` → `TyKind::{Path(None, _), MacCall, TraitObject(_, None)}`

```
parse_path_start_ty = parse_path_inner(Type) ( '!' parse_delim_args                 -> TyKind::MacCall
                                             | &'+' finish_parsing_bare_trait_object_ty   // only with AllowPlus::Yes
                                             | ε )                                  -> TyKind::Path(None, path)
```

**Edge cases**
- Type macros take no `;`: `type T = m!();`, `type T = m! {};`; `m!() + Send` → bad `+`. rc+ra.
- `Tr + Send`, `Self + Send` are bare trait objects (syntactically fine in every edition; semantic error in 2021+). rc+ra.

#### `parse_bare_trait_object_ty`, `finish_parsing_bare_trait_object_ty` → `TyKind::TraitObject(bounds, TraitObjectSyntax::None)`

```
parse_bare_trait_object_ty = parse_generic_bounds_common(allow_plus)
   // LIFETIME not followed by '+': EDITION ≥ 2021 → "expected type, found lifetime" (+ RECOVERY `'a T` → `&'a T`);
   //                               2015/2018 → "lifetimes must be followed by `+`", parsing continues
finish_parsing_bare_trait_object_ty(binder, path, parens) = (first bound PolyTraitRef(binder, path)) ( '+' parse_generic_bounds )?
```

**Edge cases**
- Any bound start begins a bare trait object: `type T = ?Sized;`, `?Sized + Tr`, `~const Tr`, `const Tr`, `async Fn()`,
  `use<'a> + Tr`, `'a + Tr` all parse. rc. DIFF: rust-analyzer rejects all but `'a + Tr`. ra.
  This is why `impl const Tr for X` fails (§3.9).
- `type T = 'a;` → error in every edition (different message 2015 vs 2021). EDITION; rc+ra.
- `for<'a> Tr<'a> + Send`, `for<'a> Tr<'a> + for<'b> Tr2<'b>` ok. rc+ra.

#### `parse_unsafe_binder_ty` → `TyKind::UnsafeBinder(UnsafeBinderTy { generic_params, inner_ty })`

```
parse_unsafe_binder_ty = 'unsafe' '<' parse_generic_params '>' parse_ty      // UNSTABLE(unsafe_binders)
```

**Edge cases**
- `type T = unsafe<'a> &'a u8;` parses; `unsafe fn()` is still a fn pointer (the fn-front-matter test comes first and
  `unsafe <` is no qualifier pair). rc. DIFF: rust-analyzer rejects unsafe binders. ra.

#### `parse_pat_ty`, `parse_ty_field_of`, `parse_view_ty` (forced-keyword internal syntax, UNSTABLE(internal_syntax))

```
parse_pat_ty      = 'k#pattern_type' '(' parse_ty 'is' ( '!' 'null' | <rustc: parse_pat_no_top_guard> ) ')'
                  -> TyKind::Pat(ty, TyPat)          // TyPatKind::{Range, Or, NotNull, Err}; `is`/`null` are plain identifiers
parse_ty_field_of = 'k#field_of' '(' parse_ty ',' FIELD ( '.' FIELD )? ','? ')'
                  -> TyKind::FieldOf(container, Option<variant>, field)
parse_view_ty     = 'k#view_type' '(' parse_ty '.' '{' ( parse_field_name ),* '}' ')'
                  -> TyKind::View(ty, fields)
```

**Edge cases**
- `k#pattern_type(u8 is 1..=5)`, `k#pattern_type(u8 is 1..=5 | 7..)`, `k#pattern_type(*const u8 is !null)` parse;
  only ranges, or-patterns and parenthesized ones are kept, other patterns → "pattern not supported in pattern types". rc+ra.
- `k#field_of(S, a)`, `k#field_of(E, V.a)`, `k#view_type(S.{a, b, 0})` parse; more than two field components → error. rc.
  DIFF: rust-analyzer supports `k#pattern_type` only. ra.

#### Where `+` is allowed (summary)

| position | parser | `A + B` with a path first | `dyn`/`impl` with several bounds | `+` after a non-path type |
|---|---|---|---|---|
| `type = …`, `let x: …`, params, fn-item and closure returns, generic args, tuple/array/paren elements, qpath self `<…>`, impl self type | AllowPlus::Yes | bare trait object | ok | error E0178 |
| `&T`, `*T`, `as T`, fn-pointer return, `Fn(…) -> T` return | AllowPlus::No | `A` only, `+` belongs to the outer context | error "ambiguous `+`" | (outer context decides) |
| bound lists after `:` (params, where, supertraits, assoc bounds, `impl`, `dyn`) | always `+`-separated, trailing `+` allowed | — | — | — |

**Edge cases**
- `x as Tr + Send` is `(x as Tr) + Send` (an addition, Appendix B); `dyn Fn() -> u8 + Send` = `dyn (Fn() -> u8) + Send`;
  in `fn f() -> impl Fn() -> u8 + Send {}` the `+ Send` belongs to the outer `impl`. rc+ra.

---

### 8. Bounds (ty.rs)

#### `parse_generic_bounds`, `parse_generic_bounds_common(allow_plus)` → `GenericBounds`

```
parse_generic_bounds        = parse_generic_bounds_common(AllowPlus::Yes)
parse_generic_bounds_common = ( ( 'dyn' /*RECOVERY*/ )? parse_generic_bound ( '+' … )* '+'? )?
                            // loops while can_begin_bound; with recovery also on type starts and reserved
                            // identifiers other than `where`, to produce better errors
can_begin_bound = path_start | LIFETIME | '!' | '?' | '~' | 'for' | '(' | '[' 'const' ']' | 'const' | 'async' | 'use'
```

**Edge cases**
- Empty lists (`T:`, `trait T: {}`, `impl` alone) and trailing `+` (`T: A +`) are accepted; `T: +`, `A ++ B` errors. rc+ra.
- The list stops at `where` (so `T: Copy + where …` is a second where clause, §6). Other keywords and type starts
  are *consumed* for diagnostics: `T: fn()` (recovered to `Fn()` with an error), `T: &Tr`, `T: impl Tr` → "expected a
  trait, found type". rc.
- `can_begin_type` deliberately excludes `~`, `const`, `async`, `use`, `[`-const so that `$t:ty` matching is stable.

#### `parse_generic_bound` → `GenericBound::{Trait, Outlives, Use}`

```
parse_generic_bound  = '('? ( parse_lifetime_bound | 'use' parse_use_bound | parse_trait_bound )
parse_lifetime_bound = LIFETIME ( ')' /*RECOVERY "lifetime bounds may not be parenthesized"*/ )?
parse_use_bound      = '<' ( 'Self' | IDENT | LIFETIME ),* '>' ( ')' /*RECOVERY*/ )?   -> GenericBound::Use(args)
```

**Edge cases**
- Only trait bounds may be parenthesized: `T: (Copy)`, `T: (?Sized) + Copy`, `T: (for<'a> Tr<'a>)`, `T: (~const Tr)`,
  `T: ([const] Tr)` ok; `T: ('a)`, `impl (use<>) + Sized` → RECOVERY errors. rc. DIFF: rust-analyzer accepts `('a)` and
  `(use<>)`. ra.
- Precise capturing `use<'a, T, Self>`, `use<>`, `use<'a,>` (trailing comma); the closing check also accepts `>=`/`>>`
  (split later). Reserved identifiers are errors. `use<…>` is a bound, not a type or generic argument:
  `impl Tr<use<T>>` → error; `where T: use<>` parses (rejected later). rc. RA validation flags lists with no trait. ra.
  tests/ui/impl-trait/precise-capturing/dyn-use.rs.

#### `parse_trait_bound` → `GenericBound::Trait(PolyTraitRef { bound_generic_params, modifiers, trait_ref, parens })`

```
parse_trait_bound = parse_higher_ranked_binder parse_trait_bound_modifiers
                    ( LIFETIME /*RECOVERY: modifiers/binder on a lifetime bound*/ )
                    ( parse_higher_ranked_binder /*RECOVERY "binder should be placed before modifiers"*/ )?
                    parse_path(Type)          // RECOVERY: `fn(…)` → `Fn(…)`; a non-path type → "expected a trait, found type"
                    ( /*RECOVERY `Fn<'a>(…)` → `for<'a> Fn(…)`*/ )?
                    ( ')' )?                  // if parenthesized; RECOVERY `dyn (A + B)`
```

**Edge cases**
- The trait is a plain Type-style path, never a qualified path: `T: <X as Tr>::Y` → error. rc+ra.
- `T: for<'a> Fn(&'a u8)`, `T: for<'a> const Tr<'a>` ok; `T: const for<'a> Tr<'a>` → RECOVERY error. rc+ra.

#### `parse_trait_bound_modifiers`, `parse_bound_constness` → `TraitBoundModifiers { constness, asyncness, polarity }`

```
parse_trait_bound_modifiers = parse_bound_constness ( 'async' )? ( '?' | '!' )?
parse_bound_constness       = '~' 'const'                 -> BoundConstness::Maybe   // legacy spelling, still accepted
                            | '[' 'const' ']'             -> BoundConstness::Maybe
                            | 'const'                     -> BoundConstness::Always
                            | ε                           -> BoundConstness::Never
// UNSTABLE: const forms (const_trait_impl), 'async' (async_trait_bounds), '!' (negative_bounds)
```

**Edge cases**
- Order is binder, constness, `async`, polarity: `const async Fn()` ok, `async const Tr` → error. rc+ra.
- `async` is a modifier only in EDITION ≥ 2018; 2015 `T: async Fn()` → RECOVERY "only allowed in Rust 2018 or later". rc.
- `?` and `!` cannot combine with const/async or with a binder: `T: const ?Sized`, `T: [const] ?Sized`,
  `T: for<'a> ?Sized` → errors. rc. DIFF: rust-analyzer accepts all three. ra.
- `T: !Copy` parses (UNSTABLE(negative_bounds)). rc. DIFF: rust-analyzer rejects `!` bounds. ra.
- `T: ?'a` → "`?` may only modify trait bounds"; `T: ??Sized` → error. rc+ra.

#### `parse_higher_ranked_binder` → `(ThinVec<GenericParam>, Option<Span>)`

```
parse_higher_ranked_binder = ( 'for' '<' parse_generic_params '>' )?
```

**Edge cases**
- Any generic parameter kind, bounds and defaults are accepted syntactically (AST validation restricts them). rc+ra.

---
### 9. Paths and generic arguments (path.rs)

#### `PathStyle`

| style | used for | generic args start at | other |
|---|---|---|---|
| `Expr` | expression paths, delegation paths, `sym` operands | `::<`, `::<<`, `::<-`, `::(` | `a<b` is a comparison; single-`:` typo recovery |
| `Pat` | patterns | same as `Expr` | may be followed by `:` (no `:` recovery) |
| `Type` | types, trait bounds, qpath trait part, `impl` trait refs, `$p:path` | `<`, `<<`, `<-`, `(`, optionally preceded by `::` | |
| `Mod` | `use` trees, visibilities, attribute paths, item-macro paths, restrictions | never (`::<` → "expected identifier") | `$p:path` with args → error |

#### `parse_path`, `parse_path_inner` → `ast::Path { segments }`

```
parse_path(style) = parse_path_inner(style, None)
parse_path_inner  = $path | $ty /*is_path*/ | ( '::' )? parse_path_segments(style)   // leading '::' -> `{{root}}` segment
```

**Edge cases**
- Interpolated `$p:path` / path-shaped `$t:ty` are re-parsed as Type paths; in Mod style their generic args are
  stripped with "unexpected generic arguments in path". RECOVERY.

#### `parse_path_segments`, `eat_path_sep`

```
parse_path_segments(style) = parse_path_segment(style) ( eat_path_sep parse_path_segment(style) )*
                             // stops (without eating '::') before '::{' or '::*' (is_import_coupler)
eat_path_sep = '::' ( ':' /*RECOVERY "path separator must be a double colon"*/ )?
```

**Edge cases**
- `a:::b` → RECOVERY; in Expr style `a::b:c` (no whitespace around `:`) → RECOVERY "path separator must be a double
  colon" — never in Type/Pat style because `x: T` and `T: Bound` follow paths there. rc.
- Path-segment keywords are accepted in **any** position: `a::super::b`, `a::self::b`, `a::crate::b`, `a::Self::b`,
  `::crate::a` all parse (rejected by resolution). rc. RA validation flags `self`/`crate` in the middle. ra.
- `type T = a::fn;` → error; `a::r#fn` ok. rc+ra.

#### `parse_qpath(style)` → `(QSelf { ty, path_span, position }, Path)`

```
parse_qpath = /*'<' eaten (eat_lt)*/ parse_ty ( 'as' parse_path(Type) )? '>'
              ( '::' parse_path_segments(style)
              | &( '::{' | '::*' )                        // only meaningful for `reuse <T as Tr>::{…}` / `::*`
              | ':' /*RECOVERY: `<A as B>:C`*/ parse_path_segments(style) )
            // QSelf.position = number of segments that came from the trait path
```

**Edge cases**
- `<X as Tr>::Y`, `<X>::Y`, `<<X as Tr>::Y as Tr2>::Z` (`<<` split). `<X as Tr>` without `::` → "expected `::`". rc+ra.
- The trait part is Type style even inside expressions (`<T as Tr<u8>>::f()`), but segments after `>::` use the outer
  style: `<T>::f<u8>()` in an expression → chained-comparison error, `<T>::f::<u8>()` ok. rc. DIFF: rust-analyzer
  accepts `<T>::f<u8>()` (as comparisons). ra.
- The closing `>` is matched with plain `expect(Gt)` (no splitting needed: it is always followed by `::`). In types the
  qualified path may continue with generic args: `<X as Tr>::Y<u8>`, `<X as Tr>::Y::<u8>`. rc+ra.
- `type T = A<<B>>;` → error: the inner `<` starts a qpath that lacks `::`. rc+ra.

#### `parse_path_segment(style)` → `PathSegment { ident, args: Option<GenericArgs> }`

```
parse_path_segment = parse_path_segment_ident ( ARGS )?
ARGS = ( '::' )? /*Type: optional; Expr/Pat: required; Mod: none*/
       ( '<' parse_angle_args '>'                         -> GenericArgs::AngleBracketed   // '<' via eat_lt, '>' via expect_gt
       | '(' '..' ')'                                     -> GenericArgs::ParenthesizedElided   // UNSTABLE(return_type_notation)
                                                             //   RECOVERY: a following '-> Ty' is an error
       | '(' ( parse_param_general(ParenthesizedArgumentList) ),* ')' parse_ret_ty(AllowPlus::No, RecoverReturnSign::No)
                                                          -> GenericArgs::Parenthesized(ParenthesizedArgs { inputs: Params, output }) )
// Expr RECOVERY: `f<'a>` / `f<'a, …` (lifetime then '>' or ',') -> "use `::<...>`", parsed as args
```

**Edge cases**
- Types: `a::B<u8>::C<'a, u8, 3, { N }, -1, true, 'c'>`, `a::B::<u8>`, `dyn Fn(u8, u16) -> u8`, `dyn Fn::(u8) -> u8`,
  `dyn Fn(u8,)`, `dyn Fn(u8)::Output`, `Fn(u8)::X` parse. rc+ra.
- Expressions: generic args need `::` (`a::<u8>::b()`, `a::<u8>()`); `a<u8>::b()` is a chained comparison → error;
  `a<'a>()` → RECOVERY "use `::<...>`". `Fn::(u8)()` is a path with **parenthesized** args followed by a call. rc.
  DIFF: rust-analyzer accepts `a<u8>::b()` and rejects `Fn::(u8)()`. ra.
- Parenthesized arguments are `Param`s with `PatKind::Missing`; names, `...` and attributes inside them parse but are
  gated UNSTABLE(named_fn_trait_parameters): `dyn Fn(x: u8)`, `dyn Fn(mut x: u8)`. rc. DIFF: rust-analyzer rejects
  named `Fn` parameters. ra. tests/ui/fn/named-fn-trait-parameters.rs.
- RTN: `T::method(..): Send` (where predicate), `Tr<method(..): Send>`; `method(..) -> u8` → RECOVERY error. Note that
  `method(...)` (three dots) is *not* RTN but parenthesized args with a C-variadic parameter (gated as named
  parameters); rustc parses it. rc. DIFF: rust-analyzer rejects `(...)`. ra.
- The parenthesized output is no-plus, so `dyn Fn() -> Tr + Send` = `dyn (Fn() -> Tr) + Send`. rc+ra.
- Mod style never has args: `use a::<T>::b;`, `pub(in a::<T>)`, `#[a::<T>]`, `m::<T>!()` → "expected identifier,
  found `<`". rc+ra.
- `parse_angle_args_with_leading_angle_bracket_recovery`: `bar::<<<<T as Foo>::Output>()` → RECOVERY "unmatched angle
  brackets" (re-parse without the extra `<`s; bails out after nesting depth 10).

#### `parse_angle_args` → `ThinVec<AngleBracketedArg>`

```
parse_angle_args = ( parse_angle_arg ( ',' parse_angle_arg )* ','? )?
                 // after an argument, if the token is not ',' and not one of '>' '>=' '>>' '>>=' (should_end_const_arg):
                 //   RECOVERY ';' instead of ','; `'a mut T` missing '&'; unbraced const expression
```

**Edge cases**
- `A<>`, `A<u8,>` ok; `A<,>` → error. Arguments and constraints may appear in any order (`X<Item = u8, u8>`,
  `X<u8, 'a>`); ordering is checked later. rc+ra.

#### `parse_angle_arg` → `AngleBracketedArg::{Arg(GenericArg), Constraint(AssocItemConstraint)}`

```
parse_angle_arg = parse_generic_arg ( ':' parse_generic_bounds          -> AssocItemConstraintKind::Bound
                                    | '=' parse_assoc_equality_term )?  -> AssocItemConstraintKind::Equality
   // constraint only if the argument is a single-segment, unqualified path type; its own generic args become
   // AssocItemConstraint.gen_args (GAT args, or ParenthesizedElided for RTN)
```

**Edge cases**
- `Iterator<Item = u8>`, `Iterator<Item: Copy>`, `Tr<Item<'a> = u8>`, `Tr<Item<u8>: Copy>`, `Tr<m(..): Send>`. rc+ra.
- `Tr<a::Item = u8>` → error (multi-segment); `Tr<for<'a> Item = u8>` → "`for<...>` is not allowed on associated type
  bounds" (any bare trait object with a single unmodified one-segment trait takes this path). rc.
- `Tr<Item == u8>` → "expected one of `,` or `>`" (the `==` hint comes from `recover_const_arg`). RECOVERY; rc+ra(err).

#### `parse_generic_arg` → `Option<GenericArg>`

```
parse_generic_arg = LIFETIME &!( '+' | '+=' )                  -> GenericArg::Lifetime
                  | &check_const_arg parse_const_arg           -> GenericArg::Const
                  | &check_type parse_ty                       -> GenericArg::Type
                                                               // RECOVERY: reparse as const expr if followed by ',' or '>'
                  | 'const' …                                  // RECOVERY: `const N: T` declaration, or `const 3`
                  | <expr> /*RECOVERY "invalid const generic expression"*/
                  | ε                                          // end of list
check_const_arg = '{' | LITERAL | '-' | 'true' | 'false' | $expr | $block | $literal | 'const' &'{'
```

**Edge cases**
- `A<'a + Tr>` is a *type* argument (bare trait object), `A<'a>` a lifetime. rc+ra.
- A bare identifier (`A<N>`) is always a type path; whether it names a const is decided by resolution. rc+ra.
- `A<const { 1 }>` parses (inline const as argument, UNSTABLE(gca_min_const_items)/mgca). rc. DIFF: rust-analyzer
  rejects. ra.
- `A<const N: usize>` → "unexpected `const` parameter declaration"; `A<const 3>` → error. RECOVERY; rc+ra(err).

#### `parse_assoc_equality_term` → `Term::{Ty, Const}`

```
parse_assoc_equality_term = '=' parse_generic_arg
   // Type -> Term::Ty; Const -> Term::Const (UNSTABLE(associated_const_equality)); Lifetime -> error; none -> error
```

**Edge cases**
- `Tr<N = 3>`, `Tr<N = { 3 }>` ok; `Tr<Item = 'a>` → "lifetimes are not permitted in this context"; `Tr<Item =>`
  → error (the lexer produces `=>`). rc+ra(err).

#### `parse_const_arg`, `parse_unambiguous_unbraced_const_arg`, `expr_is_valid_const_arg` → `AnonConst`

```
parse_const_arg = <rustc: parse_expr_block>                           // '{' … '}'
                | parse_unambiguous_unbraced_const_arg
parse_unambiguous_unbraced_const_arg = e:<rustc: parse_expr_res(Restrictions::CONST_EXPR)>  ∧ expr_is_valid_const_arg(e)
expr_is_valid_const_arg(e) = ExprKind::Block | ExprKind::Lit | ExprKind::IncludedBytes
                           | '-' Lit                                  // ExprKind::Unary(Neg, Lit)
                           | single-segment path without generic args
                           | ExprKind::ConstBlock                     // UNSTABLE(gca_min_const_items)
// CONST_EXPR: binary-operator parsing stops at '>' '>>' '>=' '>>=' (so the closing angle is not eaten)
```

**Edge cases**
- `A<3>`, `A<-1>`, `A<true>`, `A<-true>`, `A<'c'>`, `A<"x">`, `A<{ N }>`, `A<{ a::B }>` ok (any literal). rc+ra.
- `A<-N>`, `A<-(1)>`, `A<1 + 2>` → "expressions must be enclosed in braces to be used as const generic arguments"
  (the expression is parsed, then rejected). RECOVERY; rc+ra(err).
- Const-parameter defaults use the same rule (`const N: usize = a::M` → error, §6). rc.

---

### 10. Macro-adjacent grammars

#### 10.1 Nonterminals: `nonterminal_may_begin_with`, `parse_nonterminal` (nonterminal.rs)

Used by `macro_rules!` matching; listed because the fragment parsers pin down entry points of this grammar.

| fragment | parser | first-token test (`nonterminal_may_begin_with`) |
|---|---|---|
| `item` | `parse_item(ForceCollect::Yes, AllowConstBlockItems::Yes)` | any token but EOF/close delim |
| `block` | `parse_block` (no outer attributes) | `{`, an interpolated `$lifetime`, `$block`/`$stmt`/`$expr`/`$literal` |
| `stmt` | `parse_stmt_nonterminal` | any token but EOF/close delim |
| `pat` | 2021+: `parse_pat_no_top_guard` (or-patterns); `pat_param`/≤2018: `parse_pat_no_top_alt` | `can_begin_pattern` |
| `expr` | `parse_expr_force_collect` | `can_begin_expr` or `_`, never `let` |
| `expr_2021` | same | `can_begin_expr`, never `let` or `const` |
| `ty` | `parse_ty_no_question_mark_recover` | `can_begin_type` |
| `ident` | one identifier token, not `_` (raw ok) | same |
| `lifetime` | one lifetime token (incl. `'keyword`) | lifetime |
| `literal` | `parse_literal_maybe_minus` | literal, `-`, `true`, `false` |
| `meta` | `parse_attr_item` (so `unsafe(…)` included) | `::`, identifier, metavar |
| `path` | `parse_path(Type)` | `::`, identifier, metavar |
| `vis` | `parse_visibility(FollowedByType::Yes)` — may match nothing | `,`, identifier, lifetime, type start, metavar |
| `guard` | `expect_match_arm_guard` | `if` |
| `tt` | `parse_token_tree` | — |

**Edge cases**
- `can_begin_type` = `(` `[` `!` `*` `&` `&&` `?` lifetime `<` `<<` `::` and identifiers that are non-reserved, path-segment
  keywords, or one of `_ for impl fn unsafe extern typeof dyn`; it excludes `~`, `const`, `async`, `use`, `[const]`
  bound starts on purpose (stability of `$t:ty` matching).
- Interpolated fragments are re-parsed through `eat_metavar_seq` at their use sites (`$i` items, `$vis`, `$ty`, `$path`,
  `$meta`, `$block` function bodies, `$pat` parameter names). Recovery is disabled while re-parsing.

#### 10.2 `cfg_select!` (cfg_select.rs + rustc_attr_parsing `parse_cfg_select`)

At parse time `cfg_select! { … }` is an ordinary macro call (`ItemKind::MacCall`, statement or expression macro); its
body is parsed during expansion:

```
parse_cfg_select            = ( recover_from_outer_attributes CFG_SELECT_BRANCH )*        // until EOF of the body
CFG_SELECT_BRANCH           = ( '_' | META_ITEM_OR_LIT /*cfg predicate*/ ) '=>' parse_cfg_select_branch_rhs
parse_cfg_select_branch_rhs = '{' TT* '}' ','?                                            // braces stripped
                            | <rustc: parse_expr_res(STMT_EXPR)> ( ',' | &'}' | EOF )      // ',' optional after a
                                                                                          // block-like (complete) expr
```

**Edge cases**
- Item form `cfg_select! { unix => { fn a() {} } _ => { fn b() {} } }` with or without commas; `cfg_select!(…)` needs
  `;` like any item macro. nightly.
- Expression arms: `cfg_select! { unix => 1, _ => 2 }`; `unix => 1 _ => 2` → error (missing `,`);
  `unix => if true { 1 } else { 2 } _ => 3` ok (complete expression). nightly.
- Predicates are meta items or literals (`all(unix, not(target_os = "macos"))`, `true`); `"x" =>` → malformed input;
  `#[a] unix => {}` → "attributes cannot be applied to `cfg_select` branches"; arms after the first `_` only lint. nightly.

#### 10.3 Inline assembly arguments: `parse_asm_args` and helpers (asm.rs)

Parsed when `asm!`, `naked_asm!`, `global_asm!` are expanded (`ItemKind::GlobalAsm` / `ExprKind::InlineAsm` are
built by the expander, never by the item parser).

```
parse_asm_args    = parse_outer_attributes <rustc: parse_expr> /*first template*/ ( ',' ASM_ARG )* ','?
ASM_ARG           = parse_outer_attributes                      // e.g. #[cfg(…)] on an operand
                    ( 'clobber_abi' parse_clobber_abi           -> AsmArgKind::ClobberAbi
                    | 'options' parse_options                   -> AsmArgKind::Options
                    | ( IDENT '=' )? parse_asm_operand          -> AsmArgKind::Operand(name, InlineAsmOperand)
                    | <rustc: parse_expr> )                     -> AsmArgKind::Template  // only before the first non-template
parse_asm_operand = 'in'        parse_reg EXPR                          -> InlineAsmOperand::In
                  | 'out'       parse_reg ( '_' | EXPR )                -> Out { late: false }
                  | 'lateout'   parse_reg ( '_' | EXPR )                -> Out { late: true }
                  | 'inout'     parse_reg EXPR ( '=>' ( '_' | EXPR ) )?  -> InOut | SplitInOut
                  | 'inlateout' parse_reg EXPR ( '=>' ( '_' | EXPR ) )?  -> InOut | SplitInOut { late: true }
                  | 'label'     <rustc: parse_block>                    -> Label
                  | 'const'     <rustc: parse_expr_anon_const>          -> Const
                  | 'sym'       EXPR /* must be ExprKind::Path */        -> Sym
parse_reg         = '(' ( IDENT_non_raw -> RegClass | STRING -> Reg ) ')'
parse_options     = '(' ( OPTION ( ',' OPTION )* ','? )? ')'
OPTION            = 'pure' | 'nomem' | 'readonly' | 'preserves_flags' | 'noreturn' | 'nostack' | 'may_unwind'
                  | 'att_syntax' | 'raw'
parse_clobber_abi = '(' STRING ( ',' STRING )* ','? ')'          // at least one ABI
```

**Edge cases**
- `asm!()` → "requires at least a template string argument"; the first template is any expression syntactically
  (`asm!(1)` is rejected later: "asm template must be a string literal"); later templates must be string literals or
  macro calls; a template after an operand/option is an error (`asm!("nop {}", in(reg) x, "nop")`). nightly.
- Operand words are matched with `eat_keyword` but are ordinary identifiers (`in`, `const`, `sym` are keywords, the rest
  weak); an operand name may itself be a keyword: `asm!("{in}", in = in(reg) x)` ok. nightly.
- `in(reg) _` / `inout(reg) _` → "_ cannot be used for input operands"; `out(reg) _` ok; `in(r#reg) x` → "expected
  register class or explicit register" (raw identifiers rejected); `sym 1 + 2` → "expected a path for argument to
  `sym`"; `options()` and trailing commas in `options(…)`/`clobber_abi(…)` ok; `clobber_abi()` → error;
  `clobber_abi(C)` → "expected string literal". nightly.
- `global_asm!`/`naked_asm!` reject register operands at parse time ("the `in` operand cannot be used with
  `global_asm!`") and only offer the options they support. nightly.

---
### 11. Summary of rustc ↔ rust-analyzer differences

All rows verified with both oracles (`rustc-dump check` vs `ra-dump check`, edition 2024 unless noted). "ok" =
syntactically accepted; RA validation-only errors are not listed.

| area | input | rustc | RA |
|---|---|---|---|
| impl header | `impl const Tr for X {}` (new syntax is `const impl Tr for X {}`) | error | ok |
| impl header | `impl (Tr) for X {}`, `impl <X as Tr>::Y for Z {}`, `impl for<'a> Tr<'a> for X {}`, `impl Tr + Send for X {}` | error | ok |
| impl header | `unsafe default impl Tr for X {}`, `impl !! {}`, `impl const !Tr for X {}` | error | ok |
| impl header | `impl Tr for .. {}` | ok (`TyKind::Dummy`) | error |
| items | `unsafe mod m {}` | ok | error |
| items | `const static X: u8 = 1;` | error | ok |
| items | module-level `const { … }` (const block item) | ok | error |
| items | `reuse …` delegation (all forms) | ok | error |
| items | `Self::m!();` as an item | ok | error |
| items | `enum E { pub A }` | ok | error |
| items | `trait T { struct S; }`, `trait T { static X: u8; }`, `extern { struct S; }`, `extern { const X: u8; }` | error | ok |
| items | `unsafe trait T = A;`, `auto trait T = A;` | error | ok |
| items | `struct S(u8 = 1);` (tuple-field default) | ok | error |
| items | `struct S { pub unsafe mut(crate) x: u8 }`, `struct S { mut(x) x: u8 }` | error | ok |
| statements | `fn f() { default fn g() {} }` | error | ok |
| statements | `fn f() { reuse < 5; }` | error | ok |
| fn header | `const async gen unsafe extern "C" fn f() {}` | ok | error |
| fn header | `unsafe safe fn f() {}` | error | ok |
| fn header | `gen safe fn f() {}` | ok | error |
| fn header | `extern "C"x fn f() {}` (suffixed ABI) | error | ok |
| params | 2015 `trait T { fn f(u8, &str); }` (anonymous parameters) | ok | error |
| params | `fn f(A \| B: u8) {}` | error | ok |
| params | `fn f(const N: usize) {}` | ok | error |
| params | `fn f(&pin mut self)`, `fn f(&'a pin const self)` | ok | error |
| params | `type T = fn(mut x: u8);`, `type T = fn(&x: &u8);` | ok | error |
| return type | `fn f() -> Box<dyn A> + Send {}` | ok | error |
| contracts | `fn f() contract_requires { true } contract_ensures \|x\| true {}` | ok | error |
| use/lexer | `use r#self;` | error | ok |
| attributes | `#[unsafe(unsafe(x))]` | error | ok |
| where | `fn f() where #[cfg(a)] T: Copy {}` | ok | error |
| where | `fn f() where 'a + Tr: Copy {}` | ok | error |
| generics | `fn f<const N: usize = a::M>() {}` | error | ok |
| types | `(Tr) + Send`, `(?Sized) + Tr`, `(for<'a> Tr<'a>) + Send`, `let x: (Tr)+= 1;` | ok | error |
| types | bare `?Sized`, `~const Tr`, `const Tr`, `async Fn()`, `use<'a> + Tr` | ok | error |
| types | `&pin mut u8`, `&'a pin const u8` | ok | error |
| types | `safe fn()`, `safe extern "C" fn()` | ok | error |
| types | `unsafe<'a> &'a u8`, `k#field_of(S, a)`, `k#view_type(S.{a})` | ok | error |
| types | `impl Fn() -> impl A + B`, `x as impl A + B`, `Box<dyn Fn() -> dyn Tr + Send>` | error | ok |
| bounds | `T: !Copy` | ok | error |
| bounds | `T: ('a)`, `impl (use<>) + Sized` | error | ok |
| bounds | `T: const ?Sized`, `T: [const] ?Sized`, `T: for<'a> ?Sized` | error | ok |
| paths | `dyn Fn(x: u8)`, `dyn Fn(mut x: u8)`, `Tr<method(...): Send>` | ok | error |
| paths | expression `Fn::(u8)()` | ok | error |
| paths | expression `a<u8>::b()`, `<T>::f<u8>()` | error (chained comparison) | ok |
| paths | `A<const { 1 }>` | ok | error |

## Appendix B. Grammar implemented by rustc: expressions, statements and patterns

Source: rustc `bdf712ee8` (= `rustc 1.102.0-nightly (bdf712ee8 2026-11-21)`).
Unless stated otherwise `file:line` is relative to `compiler/rustc_parse/src/parser/`.
Precedence tables: `compiler/rustc_ast/src/util/parser.rs` (`AssocOp`, `Fixity`, `ExprPrecedence`) and
`compiler/rustc_ast/src/ast.rs` (`BinOpKind::precedence/fixity`); statement classification:
`compiler/rustc_ast/src/util/classify.rs`; token predicates: `compiler/rustc_ast/src/token.rs`.
Appendix A (items, attributes, generics, types, paths, visibility) is referenced as `<rustc: parse_ty>`,
`<rustc: parse_path>`, `<rustc: parse_qpath>`, `<rustc: parse_item_common>`, `<rustc: parse_outer_attributes>`, ...

Notation follows the main part of this document. Extra annotations inside productions:

- `{:=X|Y}` the restriction set is *replaced* for the sub-parse (`with_res`, `parse_expr_res`);
  `{-X}` / `{+X}` a flag is removed from / added to the inherited set; no annotation = inherited unchanged.
  `parse_expr` is `{:=∅}`. See §2.
- `(>P)` / `(≥P)`: the `min_prec` argument `Bound::Excluded(P)` / `Bound::Included(P)` (§1).
- **RECOVERY** = parsed only to emit a better diagnostic, never valid Rust; **EDITION** = edition dependent;
  **UNSTABLE**(`feature`) = the parser accepts and records a gated span (so `rustc-dump check` says `ok`);
  **DIFF** = rust-analyzer behaves differently (checked with both oracles).
- "verified" = checked with `rustc-dump check`/`ast` (and `ra-dump check`/`parse` for DIFF) on the snippet
  wrapped in `fn f() { … }`, edition 2024 unless an edition is given.

Renamings vs. older descriptions: `parse_expr_assoc_with` no longer exists — the binary loop is
`parse_expr_assoc_after_attrs` + `parse_expr_assoc_rest`; `parse_pat_top` was replaced by the RFC 3637 entry
points `parse_pat_allow_top_guard` / `parse_pat_no_top_guard` / `parse_pat_no_top_alt`; `builtin # name(...)`
was replaced by forced keywords `k#name(...)`; `box` patterns were removed (RECOVERY only).

### Contents

1. Precedence and associativity
2. Restrictions
3. Token predicates
4. Composite-token splitting
5. Expression entry points
6. Binary layer (`parse_expr_assoc_rest`, casts, ranges)
7. Prefix layer (`parse_expr_prefix`)
8. Postfix layer (`parse_expr_dot_or_call_with`)
9. Primary expressions (`parse_expr_bottom`)
10. Blocks and labels
11. `if`, `let` expressions, let chains, loops
12. `match`
13. Closures
14. Jumps and other keyword expressions
15. Statements
16. Statement classification (`classify.rs`)
17. Patterns
18. Deviations from the Reference grammar
19. DIFF summary (rustc vs rust-analyzer)

---

### 1. Precedence and associativity

`AssocOp::from_token` (parser.rs:33) maps a token to an operator; `precedence()`/`fixity()` give the level.
Levels from weakest to strongest (`ExprPrecedence` is `PartialOrd` in this order):

| `ExprPrecedence` | operators (`AssocOp`) | fixity | RHS parsed with | AST |
|---|---|---|---|---|
| `Jump` | not an operator: `return` `break` `yield` `become` `do yeet` (with operand), closures without `->` | prefix | full `parse_expr` (closure body: `{-STMT_EXPR -ALLOW_LET}`) | `Ret` `Break` `Yield` `Become` `Yeet` `Closure` |
| `Assign` | `=` `+=` `-=` `*=` `/=` `%=` `^=` `&=` `\|=` `<<=` `>>=` | Right | `(≥Assign)`, `{:= r ∩ NO_STRUCT_LITERAL}` | `Assign` `AssignOp` |
| `Range` | `..` `..=` (`...` → RECOVERY as `..=`) | None, loop ends after one range | `(>Range)`, optional, inherited `r` | `Range` |
| `LOr` | `\|\|` | Left | `(>LOr)`; every binary RHS (this row and below) is `{:= r - STMT_EXPR}` | `Binary(Or)` |
| `LAnd` | `&&` | Left | `(>LAnd)` | `Binary(And)` |
| `Compare` | `==` `!=` `<` `>` `<=` `>=` (`<-` → RECOVERY as `<`) | None, chains are an error | `(>Compare)` | `Binary(Eq..Gt)` |
| `BitOr` | `\|` | Left | `(>BitOr)` | `Binary(BitOr)` |
| `BitXor` | `^` | Left | | `Binary(BitXor)` |
| `BitAnd` | `&` | Left | | `Binary(BitAnd)` |
| `Shift` | `<<` `>>` | Left | | `Binary(Shl/Shr)` |
| `Sum` | `+` `-` | Left | | `Binary(Add/Sub)` |
| `Product` | `*` `/` `%` | Left | | `Binary(Mul/Div/Rem)` |
| `Cast` | `as` | Left | a type: `parse_as_cast_ty` = `<rustc: parse_ty_common>(AllowPlus::No)` | `Cast` |
| `Prefix` | unary `-` `!` `*`, `&` `&&` `&mut` `&raw const\|mut` `&pin const\|mut` | prefix | `parse_expr_prefix_common` | `Unary` `AddrOf` |
| `Unambiguous` | postfix `?` `.await` `.use` `.match{}` `.yield` `.f` `.0` `.m::<T>()` `(…)` `[…]` | postfix, one left-to-right loop | — | `Try` `Await` `Use` `Match` `Yield` `Field` `MethodCall` `Call` `Index` |

Algorithm (`parse_expr_assoc_rest`, expr.rs:145): precedence climbing. While the current token is an operator
whose precedence is `≥ min_prec` (`> min_prec` for an excluded bound): bump it; parse the RHS with
`(≥prec)` for Right fixity, `(>prec)` for Left/None; fold into the LHS; after a Range operator the loop ends
unconditionally. Prefix ranges never enter the loop (§6).

**Edge cases**
- Comparison non-associativity is not encoded in the bounds: `a == b == c` is first folded as `(a == b) == c`,
  then `check_no_chained_comparison` (diagnostics.rs:1337) errors because the LHS of a comparison is itself an
  unparenthesized comparison `Binary`. Any mix of comparison operators is rejected: `a < b < c`, `a < b > c`,
  `a == b < c`, `a < b == c`; `(a == b) == c` and `a < b && b < c` are fine. DIFF: ra accepts all chains without
  error. tests/ui/parser/require-parens-for-chained-comparison.rs; verified.
- After one infix range the loop `break`s regardless of `min_prec`, so no operator — not even the weaker `=` —
  can follow a range at that level: `a..b = c`, `a..b..c`, `a..=b..c` are errors. DIFF: ra builds `(a..b) = c`
  and `(a..b)..c`. verified.
- The range `break` returns to the enclosing loop, so an assignment whose RHS ends with a range becomes
  left-associative: `a = b..c = d` → `(a = b..c) = d`. DIFF: ra builds `a = ((b..c) = d)`. verified.
- A range RHS absorbs every stronger operator: `a || b..c || d` → `Range(a || b, c || d)`, `..a + b` →
  `..(a + b)`, `a..b as T` → `a..(b as T)`; it is optional and present only if the next token
  `can_begin_expr` (§3). tests/ui/parser/ranges-precedence.rs; verified.
- A prefix range is a complete operand wherever an operand is expected, and swallows everything stronger than
  Range to its right: `a + ..b + c` → `a + (..(b + c))`, `a * ..b == c` → `a * (..(b == c))`, `&..x + 1` →
  `&(..(x + 1))`, `- ..x` → `-(..x)`. ra agrees. verified.
- Unary binds tighter than `as` and all binary operators, looser than every postfix operator: `-x as u8` =
  `(-x) as u8`, `-x.foo()` = `-(x.foo())`, `*x()` = `*(x())`, `!x?` = `!(x?)`; `as` is stronger than `*`:
  `h * i as j` = `h * (i as j)`. verified.
- Assignment is right-associative (`a = b = c`, `a += b -= c`); its RHS keeps only NO_STRUCT_LITERAL from the
  current restrictions, so `let` is not allowed in an assignment RHS even inside a condition.
- Jump expressions with an operand absorb a full expression: `a + return 1 + 2` = `a + (return (1 + 2))`.
  Without an operand (next token cannot begin an expression) they are atoms that continue with postfix and
  binary operators: `return + 1` = `(return) + 1`, `return == x`, `return as T`, `continue + 1`, `yield + 1`,
  `return.foo()` = `MethodCall(Ret)`. DIFF: ra rejects `return.foo()`. verified.
- A closure without `-> T` absorbs a full expression (`a + |x| x + 1` = `a + (|x| (x + 1))`); a closure *with*
  `-> T` ends at its block body and is an atom: `|| -> u8 { 1 }()` = `Call(Closure)`, `|| -> u8 { 1 } + 1` =
  `Binary(Add, Closure, 1)`. ra agrees. verified.

---

### 2. Restrictions

`Restrictions` (mod.rs:77) is a bit set; `with_res(r, f)` (mod.rs:1468) **replaces** the set by `r` for the
duration of `f`. Hence every `parse_expr()` (= `{:=∅}`) and `parse_expr_res(r)` resets it, while sub-parsers
that call `parse_expr_assoc`, `parse_expr_prefix*` or `parse_expr_dot_or_call_with` directly inherit it.

| flag | set (replacing) at | inherited by | removed by | effect |
|---|---|---|---|---|
| `STMT_EXPR` | statement expressions (`parse_stmt_without_recovery`, `parse_stmt_path_start`), match-arm bodies (`parse_arm`), `cfg_select!` arms | unary operands, infix and prefix range RHS, `let` scrutinee, postfix chain | binary/assign RHS (`r - STMT_EXPR`), closure body, everything using `parse_expr` | `expr_is_complete(e)`: a block-like `e` (§16) stops the postfix loop before `(`/`[` (not before `.`/`?`) and stops the binary loop before any operator |
| `NO_STRUCT_LITERAL` | `parse_expr_cond` (if/while: `NO_STRUCT_LITERAL\|ALLOW_LET`), `for` iterator, `match` scrutinee | binary and assign RHS, unary/range operands, `let` scrutinee, closure body (!), macro-call expression statements in blocks (!) | parens/tuples (`r ∩ ALLOW_LET`), brackets, call args, blocks' ordinary statements, struct field values | `path {` is not a struct literal (RECOVERY parse when it looks like one); range RHS may not start with `{`; `break` takes no `{…}` operand; `do catch` recovery off |
| `ALLOW_LET` | `parse_expr_cond`, match guard (`ALLOW_LET\|IN_IF_GUARD`) | non-assign binary RHS, unary operands, range RHS, paren/tuple elements | `parse_expr_bottom` (`r - ALLOW_LET` around every primary), assign RHS, closure body | `parse_expr_let` without it → error "expected expression, found `let` statement" (still builds `ExprKind::Let(.., Recovered::Yes)`); accepted `let`s are validated by `CondChecker` (§11) |
| `CONST_EXPR` | `<rustc: parse_unambiguous_unbraced_const_arg>` (path.rs:957), const-arg recovery (path.rs:1022, diagnostics.rs:2475/2528) | | | `check_assoc_op` returns no operator for `>` `>>` `>=` `>>=`, so `f::<N>` / `f::<-1>` stop at `>` |
| `IN_IF_GUARD` | match guard | | | diagnostics only: a broken struct literal in a guard fails immediately (`A if a { 1 } }`) |
| `IS_PAT` | inserted into a snapshot by `maybe_recover_trailing_expr` (pat.rs:398) | | removed afterwards | RECOVERY only: `check_assoc_op` stops at `=`, `op=`, `\|`, `..`/`..=`/`...` |
| `IN_LET` | `parse_expr_in_let` (let initializer, expr.rs:61) | | | diagnostics only (`let x = foo { return 1; };` → "missing `else`?") |

**Edge cases**
- STMT_EXPR leaks into unary operands: at statement start `&{}(1);`, `-{}[0];`, `&match x {}(1);` are errors
  (the operand `{}` is complete, `(`/`[` is not consumed, then `;` is expected), while `let x = &{}(1);` is
  `&({}(1))`. `!{}.x;` and `&{}?;` are fine (`.`/`?` are always allowed). ra agrees. verified.
- STMT_EXPR leaks into range RHS (infix and prefix): `x..{} - 1;`, `x..{}(1);`, `..{}(1);` and in an arm
  `_ => a..{}(1),` are errors; `let y = x..{} - 1;` is `x..({} - 1)`. DIFF: ra accepts the infix forms. verified.
- Binary RHS drops STMT_EXPR: `x + {}(1);`, `x = if a {} else {}(1);` are single expressions. verified.
- The closure body keeps NO_STRUCT_LITERAL: `if || S { a: 1 } {}` and `match || S { a: 1 } {}` → error "struct
  literals are not allowed here"; `if (|| S {}) == x {}` is fine. DIFF: ra accepts. verified.
- NO_STRUCT_LITERAL leaks into a block inside a condition through macro-call expression statements, because
  `parse_stmt_mac`'s expression continuation does not reset restrictions: `if { m!() + S { a: 1 }.b } {}` →
  error, while `if { x + S { a: 1 }.b } {}` (path statement, reset to STMT_EXPR) is fine. DIFF: ra accepts.
  verified.
- Struct literals are allowed in match guards (`A if a == S { a: 1 } => {}`, tests/ui/parser/struct-literal-in-match-guard.rs),
  so `A if b {} => {}` parses the guard as the struct literal `b {}`. verified.
- Delimiters reset the set: `if x == (S { a: 1 }) {}`, `if foo(S { a: 1 }) {}`, `if x[S { a: 1 }] {}`,
  `if [S { a: 1 }] == x {}`, `if { S { a: 1 } } == x {}`, `while a[S { b: 1 }.c] {}` are all fine.
  tests/ui/parser/struct-literals-in-invalid-places.rs; verified.

---

### 3. Token predicates

```
can_begin_expr = ident_can_begin_expr | '(' | '{' | '[' | LITERAL | '!' | '-' | '*' | '|' | '||' | '&' | '&&'
               | '..' | '...' | '..=' | '<' | '<<' | '::' | LIFETIME_IDENT | '#'
               | interpolated block/expr/literal/path                                     // token.rs:680
ident_can_begin_expr = non-reserved IDENT | path-segment keyword ('self' 'Self' 'super' 'crate' '$crate')
               | 'async' 'do' 'box' 'break' 'const' 'continue' 'false' 'for' 'gen' 'if' 'let' 'loop'
               | 'match' 'move' 'return' 'true' 'try' 'unsafe' 'while' 'yield' 'safe' 'static'   // token.rs:312
is_range_separator = '..' | '...' | '..='                                                 // token.rs:657
is_path_start = '::' | '<' | '<<' | path-segment keyword | non-reserved IDENT | interpolated path   // token.rs:930
can_begin_literal_maybe_minus = LITERAL | '-' | 'true' | 'false' | interpolated literal   // token.rs:823
can_begin_pattern(k) = IDENT | '(' | '[' | '&' | '&&' | '-' | LITERAL | '..' | '...' | '::' | '<' | '<<'
               | '|' (only for k = PatWithOr) | interpolated expr/literal/meta/pat/path/ty      // token.rs:714
               // note: no '..=' and no '!' — used for `$p:pat` matching and the `let` RECOVERY in patterns
```

**Edge cases**
- Reserved-ness is edition dependent (Appendix D): `async`, `await`, `dyn`, `try` are identifiers in 2015
  (`async;`, `try;`, `try!(x)` are a path / macro call), `gen` is reserved from 2024 (`gen;` error, `r#gen;`
  fine). EDITION; verified.
- `use` and `become` are missing from the list, so they cannot start the optional operand of
  `return`/`break`/`yield` or a range RHS: `return use || 1` and `return become f()` are errors. DIFF: ra accepts
  `return become f()`. verified.
- `+` cannot begin an expression: `x.. + 1` is an error and `return + 1` is `(return) + 1`.
- `box` is still listed (marked FIXME, it affects `$e:expr` matching) although `box x` is now rejected:
  "expected expression, found reserved keyword `box`" (tests/ui/parser/box-can-begin-expr.rs).
- Forced keywords `k#kw` (2021+) satisfy `is_keyword`: `k#if x {}` is an `if`. `k#gen {}` is not yet accepted as
  a gen block (FIXME(forced_keywords) in `parse_expr_bottom`). verified.

---

### 4. Composite-token splitting

The parser sees glued tokens (`&&`, `||`, `..=`, `...`, `<<`, `>>`, `>=`, `>>=`, `<-`, `->`, `=>`, `==`, …).
It splits only the *first* character of a glued token on demand — `break_and_eat` (mod.rs:763) with
`TokenKind::break_two_token_op(1)` (token.rs:555) — and never re-glues the remainder with the next token.
Split points relevant to expressions and patterns:

| site | function | split | example |
|---|---|---|---|
| borrow | `parse_expr_borrow` → `expect_and` | `&&` → `&` `&` | `&&mut x` = `&(&mut x)` |
| reference pattern | `parse_pat_deref` → `expect_and` | `&&` | `&&a` = `Ref(Ref(a))` |
| closure params | `parse_fn_block_decl` → `expect_or` | `\|\|` → `\|` `\|` | `\|x\|\|y\| 1` = `\|x\| (\|y\| 1)` |
| qualified path start | `parse_expr_path_start`, `parse_pat_with_range_pat` → `eat_lt` | `<<` → `<` `<` (only `<`/`<<` count as a path start; `<=`, `<-`, `<<=` do not) | `<<A>::B>::c()`, `<<A>::B>::C =>` |
| generic args | `<rustc: parse_path_segment>` → `eat_lt` / `expect_gt` | `<-` `<<` `<=`; `>>` `>=` `>>=` (twice) | `f::<-1>()`, `let x: Vec<Vec<u8>>= v;` |
| tuple index | `parse_dot_suffix_expr` → `break_up_float` | FLOAT `0.1` → `0` `.` `1` | `x.0.1` |

Not split: `..=` and `...` (consumed whole in expressions and patterns; the n=2 split entries are only used
for token-stream capture), `->`, `=>`, `==`, `!=`. `||` inside a pattern is a RECOVERY for `|`.

**Edge cases**
- No re-gluing: `Vec::<u8>==x` → `>=` is split into `>` + `=`, then `=` and the next `=` stay two tokens →
  `Vec::<u8> = (= x)` → error; `x as Vec<u8>>> y` (`>>>` lexes as `>>` `>`) → error; `x as Vec<u8>>= y` works
  (`>>=` → `>` + `>=`). DIFF: ra (single-char lexer, the parser glues) accepts the first two. verified.
- `<-` is one token. In the binary loop it is RECOVERY-mapped to `<` and consumed whole, so `a<-b` becomes
  `Binary(Lt, a, b)` with error "unexpected token: `<-`" — the `-` disappears. In generic args it is split
  properly: `f::<-1>()` is valid. DIFF: ra parses `a<-b` as `a < -b` without error. verified.
- `|x|| 1` is an error (after the split the second `|` opens a closure whose parameter list never closes);
  `|| || 1` is a closure returning a closure. verified.
- `let x: Vec<u8>= v;` (`>=` split) and `let (a, ..)= x;` (no split needed: `..` and `=` are separate tokens)
  are valid. verified.

---

### 5. Expression entry points

#### `parse_expr` — expr.rs:56 → `Expr`
```
parse_expr            = parse_expr_res{:=∅}
parse_expr_in_let     = parse_expr_res{:=IN_LET}                          // let initializer, expr.rs:61
parse_expr_res(r)     = OuterAttr* parse_expr_res_after_attrs(r)          // expr.rs:100
parse_expr_res_after_attrs(r) = {:=r} parse_expr_assoc_after_attrs(Unbounded)   // expr.rs:109
parse_expr_force_collect = OuterAttr* parse_expr_res_after_attrs(∅)       // `$e:expr` fragments
parse_expr_anon_const = parse_expr                                        // array repeat count → AnonConst
parse_expr_opt        = parse_expr  if can_begin_expr  | ε                // expr.rs:1696
parse_expr_paren_seq  = '(' ( parse_expr (',' parse_expr)* ','? )? ')'    // call and method-call args
```
**Edge cases**
- Outer attributes read by `parse_expr_res` go to the first primary: `parse_expr_dot_or_call_with` stitches them
  onto the whole postfix chain (`#[a] x.foo() + 1` → attrs on `x.foo()`, not on the sum), `parse_expr_prefix`
  puts them on the unary expression. Attributes are also accepted after a unary operator (`- #[a] y`,
  `& #[a] y`) and on call args / array and tuple elements / struct field values. verified (`rustc-dump debug`).
- Attributes before a prefix range are an error: `let y = #[a] ..x;` → "attributes are not allowed on range
  expressions starting with `..`". DIFF: ra accepts. verified.
- `parse_expr` also resets `current_closure` (closure-body recovery state) — no grammatical effect.

---

### 6. Binary layer

#### `parse_expr_assoc_after_attrs` — expr.rs:129 (successor of `parse_expr_assoc_with`)
```
parse_expr_assoc(min) = OuterAttr* parse_expr_assoc_after_attrs(min)     // expr.rs:118
parse_expr_assoc_after_attrs(min) =
      parse_expr_prefix_range                    // if is_range_separator — returned directly, no binary loop
    | parse_expr_prefix parse_expr_assoc_rest(min)
```

#### `parse_expr_assoc_rest` — expr.rs:145 → `ExprKind::{Binary, AssignOp, Assign, Cast, Range}`
```
parse_expr_assoc_rest(min) = lhs ( op rhs )*        // op = check_assoc_op with prec(op) fitting min; ends after a range
  // if {STMT_EXPR} and expr_is_complete(lhs): return lhs at once (RECOVERY for `= op= as ^ / >= > <= % >>`, §16)
rhs = {:= r ∩ NO_STRUCT_LITERAL} parse_expr_assoc(≥Assign)     after '=' / op=  → Assign / AssignOp
    | {:= r - STMT_EXPR}        parse_expr_assoc(>prec)        after a binary op → Binary
    | parse_assoc_op_cast                                       after 'as'        → Cast
    | parse_expr_range                                          after '..' '..=' '...'
```
**Edge cases**
- See §1 for associativity, chained comparisons and the range `break`.
- Before folding, RECOVERY lookalikes are consumed with an error: `a === b`/`a !== b` (`==`+`=` adjacent),
  `a <> b`, `a <=> b`, postfix `x++`, `x--` (only when `--` is not followed by an expression start, so
  `x--y` = `x - (-y)` is valid), `a and b` / `a or b` (identifiers `and`/`or` in operator position),
  `...` → `..=`, `<-` → `<`. tests/ui/parser/increment-autofix.rs, tests/ui/parser/dotdotdot-expr.rs; verified.
- The RHS of every non-assign operator inherits `ALLOW_LET` and `NO_STRUCT_LITERAL`, which is how
  `if a && let x = y` and `if x == S { a: 1 } {}` (RECOVERY) arise.

#### `check_assoc_op` — expr.rs:231
```
check_assoc_op = AssocOp::from_token(token)   minus { '>' '>>' '>=' '>>=' }        if {CONST_EXPR}
                                              minus { '=' op= '|' '..' '..=' '...' } if {IS_PAT}
               | RECOVERY 'and' → '&&' | 'or' → '||'
```

#### `parse_assoc_op_cast` — expr.rs:495 → `ExprKind::Cast(e, ty)`
```
parse_assoc_op_cast = <rustc: parse_as_cast_ty>              // parse_ty_common(AllowPlus::No, RecoverQPath::Yes, …)
                      [RECOVERY postfix operators applied to the cast]
```
**Edge cases**
- `x as usize < y`, `x as usize << y`: the type parser takes `<` as generic args; on failure rustc rewinds to a
  snapshot, re-parses the type as a bare path, reports "`<` is interpreted as a start of generic arguments" and
  keeps `Binary(Lt, Cast(x, usize), y)` — RECOVERY, the code is invalid. `x as usize > y`, `x as Vec<u8>`,
  `x as u8 == 1` are fine. tests/ui/parser/cast-angle-bracket-precedence.rs; verified.
- A postfix operator after a cast is RECOVERY: `x as u8.foo()`, `x as u8?`, `x as T[0]` → "cast cannot be
  followed by …" (parsed as `(x as T)…`); `x as T(0)` → type error. Binary operators are fine: `x as u8 * 2`,
  `x as u8 as u16`. verified.
- No `+` in the cast type: `x as &dyn A + B` → error "ambiguous `+` in a type"; `x as fn() -> u8 + 1` →
  `(x as fn() -> u8) + 1`. verified.
- The cast type may end in a braced macro (`if x as m!{} {}` is valid), which matters for let-else (§15).

#### `parse_expr_range` — expr.rs:269 → `ExprKind::Range(Some(lhs), rhs?, HalfOpen|Closed)`
```
parse_expr_range = ('..' | '..=' | '...'(RECOVERY→Closed)) parse_expr_assoc(>Range)?   // RHS iff is_at_start_of_range_notation_rhs
is_at_start_of_range_notation_rhs = can_begin_expr ∧ ¬(token = '{' ∧ {NO_STRUCT_LITERAL})   // expr.rs:291
```
**Edge cases**
- `for i in 1.. {}` is an infinite range followed by the body; `for i in 1..{2} {}` is likewise `1..` with body
  `{2}` followed by an empty block statement; `let r = 1..{2};` is `1..{2}`. ra agrees. verified.
- RHS start tokens follow `can_begin_expr`: `x.. * z` = `x..(*z)`, `x.. | z | z` = `x..(closure)`,
  `x.. < T>::C` = `x..<T>::C`, `x.. - 1` = `x..(-1)`; `x.. + 1`, `x.. == z`, `x.. as T`, `x..?` are errors
  (a half-open range cannot be followed by any operator or postfix). verified.
- `..=` with no RHS: `mk_range` reports "inclusive range with no end" and builds `ExprKind::Err`: `a..=;`.
  tests/ui/parser/range_inclusive.rs; verified.
- RECOVERY `a..<b` → suggestion to drop `<` (tests/ui/parser/range-exclusive-dotdotlt.rs).
- The RHS inherits STMT_EXPR (§2): `x..{} - 1;` is an error at statement start.

#### `parse_expr_prefix_range` — expr.rs:304 → `ExprKind::Range(None, rhs?, …)`
```
parse_expr_prefix_range = ('..' | '..=' | '...'(RECOVERY)) parse_expr_assoc(>Range)?
```
**Edge cases**
- Returned without entering `parse_expr_assoc_rest`: `..x = y;`, `let y = .. + 1;` are errors. DIFF: ra
  accepts both (`(..x) = y`, `(..) + 1`). verified.
- `..` alone is `Range(None, None, HalfOpen)` (`x[..]`, `f(..)`, `a = ..`, `break ..`, `return ..`); `..=` alone
  is an error; `...x` RECOVERY. verified.
- A prefix range may follow a unary operator or a binary operator (`- ..x`, `&..=x`, `a + ..b`) — see §1.

---

### 7. Prefix layer

#### `parse_expr_prefix` — expr.rs:341 → `ExprKind::{Unary, AddrOf}` or delegates
```
parse_expr_prefix =
      '!' parse_expr_prefix_common                    → Unary(Not)
    | '-' parse_expr_prefix_common                    → Unary(Neg)
    | '*' parse_expr_prefix_common                    → Unary(Deref)
    | ('&' | '&&') parse_expr_borrow                  → AddrOf
    | '~' parse_expr_prefix_common                    RECOVERY → Unary(Not)
    | '+' (INT_NUMBER|FLOAT_NUMBER) …                 RECOVERY "leading `+` is not supported" (operand only)
    | '+' '+' parse_expr_dot_or_call                  RECOVERY prefix increment (error)
    | 'not' <token that can begin but not continue an expression>   RECOVERY → Unary(Not)
    | parse_expr_dot_or_call
parse_expr_prefix_common = OuterAttr* ( parse_expr_prefix_range | parse_expr_prefix )   // expr.rs:420
```
**Edge cases**
- The operand inherits restrictions (STMT_EXPR leak, §2) and may be a prefix range (§1).
- `-1` is `Unary(Neg, Lit(1))` in expressions; negative literals exist only in `parse_literal_maybe_minus`
  (patterns, `$l:literal`), which also produces `Unary(Neg, Lit)`.
- `box x` → error (box expressions are gone). `~x`, `+1`, `++x`, `not x` RECOVERY. The `not` recovery only
  fires in expression position: at statement start `not x;` goes through the path-statement route and fails
  with "expected one of … found `x`". verified.

#### `parse_expr_borrow` — expr.rs:621 → `ExprKind::AddrOf(BorrowKind, Mutability, e)`
```
parse_expr_borrow = '&'(split from '&&') [LIFETIME_IDENT not followed by ':' — RECOVERY]
                    parse_borrow_modifiers parse_expr_prefix_common
parse_borrow_modifiers =                                       // expr.rs:653
      'raw' ('const' | 'mut')     → (Raw, Not|Mut)              // `raw` is contextual: only before const/mut
    | 'pin' ('const' | 'mut')     → (Pin, Not|Mut)              UNSTABLE(pin_ergonomics)  // ty.rs:806 parse_pin_and_mut
    | 'mut'?                      → (Ref, Mut|Not)
```
**Edge cases**
- `&raw const x`, `&raw mut x`; `&raw` alone and `&raw.f` are borrows of the path `raw`; `&raw x` → error
  "expected one of … `const`, `mut` …". DIFF: ra accepts `&raw x` (REF_EXPR with RAW_KW, no error). verified.
- `&pin mut x`, `&pin const x` UNSTABLE(pin_ergonomics) (DIFF: ra rejects); `&pin x` = `&(pin)` followed by an
  error at `x`. verified.
- `&'a x` / `&'a mut x` RECOVERY ("borrow expressions cannot be annotated with lifetimes"); `&'a: loop {}` is a
  borrow of a labeled loop (a lifetime followed by `:` is a label). verified.
- `&&x` = `AddrOf(Ref, AddrOf(Ref, x))`, `&&mut x` = `&(&mut x)`, `&&raw const x` = `&(&raw const x)`. verified.

---

### 8. Postfix layer

#### `parse_expr_dot_or_call` — expr.rs:673
```
parse_expr_dot_or_call      = parse_expr_bottom parse_expr_dot_or_call_with
parse_expr_dot_or_call_with(e) = e postfix*                                 // expr.rs:681
postfix = '?'                                          → Try
        | ('.' | '->' RECOVERY) parse_dot_suffix_expr
        | '(' parse_expr_paren_seq                     → Call      // unless {STMT_EXPR} ∧ expr_is_complete(e)
        | '[' parse_expr ']'                           → Index     // same condition       (parse_expr_index, expr.rs:1157)
```

#### `parse_dot_suffix_expr` — expr.rs:739
```
parse_dot_suffix_expr =
      IDENT parse_dot_suffix                                  // any ident token incl. keywords (filtered later)
    | INT_NUMBER                                → Field(e, digits)               // suffix → error, still Field
    | FLOAT_NUMBER  (break_up_float, expr.rs:844):
          "1e2"          → Field(e, "1e2")
          "1."           → Field(e, "1") + a synthesized '.' token
          "1.2" | "1.2e3"→ Field(Field(e, "1"), "2" | "2e3")
          "1e+2" | "1.2e-3" | "1e+" … → error "unexpected token", e unchanged
```

#### `parse_dot_suffix` — expr.rs:1181 → `ExprKind::{Await, Use, Match, Yield, MethodCall, Field}`
```
parse_dot_suffix =
      'await'                                   → Await          EDITION 2018+ (2015: field named `await`)
    | 'use'                                     → Use            UNSTABLE(ergonomic_clones)
    | 'match' parse_match_block                 → Match(e, arms, MatchKind::Postfix)   UNSTABLE(postfix_match)
    | 'yield'                                   → Yield(YieldKind::Postfix(e))         UNSTABLE(yield_expr)
    | <rustc: parse_path_segment>(PathStyle::Expr)
          ( parse_expr_paren_seq                → MethodCall(seg, receiver, args)
          | ε                                   → Field(e, ident) )   // generic args on a field → error (stashed)
```
**Edge cases**
- Tuple indices: `x.0`, `x.0.1` (FLOAT split), `x.0.1.2`, `x. 0.1` (whitespace irrelevant), `x.0 .1`, `x.1.foo()`
  and `x.1.y` (the lexer stops the number before `.ident`, giving INT `1`). `x.0()` is `Call(Field(x, 0))`, not a
  method call. verified.
- The parser accepts any numeric spelling as a field name; validity is checked later: `x.0e1` (Field "0e1"),
  `x.0.1e1`, `x.0x1`, `x.1_0`, `x.01`. DIFF: ra reports errors for the exponent/hex/underscore forms (accepts
  `x.01`). `x.1e+1` is an error in both. `x.0u8`, `x.0.1f32` → "suffixes on a tuple index are invalid" (still
  parsed). tests/ui/parser/float-field.rs, tests/ui/parser/tuple-index-suffix.rs; verified.
- `x.1.` + non-ident → error after the synthesized dot.
- Field names: non-reserved identifiers, raw identifiers (`x.r#type`, `x.r#match()`), and the path-segment
  keywords `x.self`, `x.Self`, `x.super`, `x.crate` (accepted by the parser; ra too); other keywords error
  (`x.fn`, `x.true`, `x._`, `x.async`/`x.dyn` 2018+, `x.gen` 2024). verified.
- Generic args: `x.foo::<T>()` fine; `x.foo::<T>` → "field expressions cannot have generic arguments";
  `x.foo<T>()` is parsed as comparisons → chained-comparison error (DIFF: ra no error); `x.foo::(u8)()` is
  accepted by the parser (DIFF: ra rejects); `x.a::b()` error. verified.
- `.await`: `x.await()` RECOVERY ("incorrect use of `await`"), `await x` RECOVERY; 2015 `x.await` = Field.
- `.use`, `.match {}`, `.yield`: DIFF — ra rejects all three ("expected field name or number"). verified.
- After an operand-less `return`, `?` and `.` are still consumed (`eat_noexpect`): `return?;`, `return.foo();`
  are valid parses (§1).
- Under STMT_EXPR a block-like receiver accepts `.` and `?` but not `(` / `[`: `match x {}.foo();` and
  `{}?;` are single expressions; `match x {}(1);` is `match` + statement `(1)` (`Paren`), `match x {}[0];` is
  `match` + `[0]` (`Array`). tests/ui/parser/block-expr-statement-vs-expr.rs; verified.
- RECOVERY: `x->foo()` (`->` treated as `.`), `S(a: 1)` (struct literal with parentheses, in
  `parse_expr_fn_call`), `y[a, b]` across lines ("missing `;` before array").

#### `parse_expr_fn_call` / `parse_expr_index` — expr.rs:1048 / 1157 → `ExprKind::Call(f, args)` / `ExprKind::Index(e, idx, span)`
```
parse_expr_fn_call = parse_expr_paren_seq              // '(' (parse_expr (',' parse_expr)* ','?)? ')'
parse_expr_index   = '[' parse_expr ']'
```
**Edge cases**
- Arguments and the index are `parse_expr` (`{:=∅}`), so struct literals and `..` are allowed inside them even
  in conditions: `if foo(S { a: 1 }) {}`, `x[..]`, `x[1..]`, `x[..=2]`, `f(..)`. `f(,)` → error; a trailing
  comma is fine (`f(1, 2,)`). verified.
- `if` / `match` / blocks used as callees need parentheses at statement start (`({})(1);`), but not inside an
  expression (`let x = if a {f} else {g}(1);`).

---

### 9. Primary expressions

#### `parse_expr_bottom` — expr.rs:1246
Ordered dispatch; everything below is parsed `{-ALLOW_LET}` (except that tuple parens re-add it, see
`parse_expr_tuple_parens`).
```
parse_expr_bottom =
      interpolated $e:expr | $l:literal | $b:block | $p:path              // macro_rules fragments
    | LITERAL parse_expr_lit
    | '(' parse_expr_tuple_parens
    | '{' parse_expr_block                    // RECOVERY first: `{ a: 1 }` (pathless struct), `{1, 2, 3}` (C array)
    | ('|' | '||') parse_expr_closure
    | '[' parse_expr_array_or_repeat
    | is_path_start parse_expr_path_start     // non-reserved IDENT, self/Self/super/crate/$crate, '::', '<', '<<'
    | 'move' '(' parse_expr_move                                          UNSTABLE(move_expr)
    | ('move' | 'use' | 'static' | 'const' <move|use|static|'|'|'||'>) parse_expr_closure
    | 'if' parse_expr_if
    | 'for' ( choose_generics_over_qpath(1) parse_expr_closure | parse_expr_for )
    | 'while' parse_expr_while
    | LIFETIME_IDENT parse_expr_labeled
    | 'loop' parse_expr_loop
    | 'match' parse_expr_match
    | 'unsafe' parse_expr_block(Unsafe(UserProvided))
    | 'const' ('{' | $b) parse_const_block                               → ConstBlock
    | 'do' 'catch' '{'                                                    RECOVERY → TryBlock (not under NO_STRUCT_LITERAL)
    | 'try' ('{' | $b | 'bikeshed') parse_try_block                       EDITION 2018+
    | 'return' parse_expr_return | 'continue' parse_expr_continue | 'break' parse_expr_break
    | 'yield' parse_expr_yield | 'do' 'yeet' parse_expr_yeet | 'become' parse_expr_become
    | 'let' parse_expr_let
    | '_'                                                                 → Underscore   (RECOVERY `_ { a: 1 }`)
    | 'k#offset_of' parse_expr_offset_of | 'k#type_ascribe' parse_expr_type_ascribe
    | ('k#wrap_binder' | 'k#unwrap_binder') parse_expr_unsafe_binder_cast
    | [2024+] 'async'? 'gen' ('move' | 'use')? '{' parse_gen_block
    | [2018+] 'async' ('move' | 'use')? '{' parse_gen_block
    | [2018+] 'async' parse_expr_closure
    | [2018+] 'await' …                                                   RECOVERY
    | parse_expr_lit                       // `true`/`false`; otherwise try_macro_suggestion → error
```
**Edge cases**
- `true`/`false` are IDENT tokens; they are not path starts and end up in `parse_expr_lit` (`Lit(Bool)`);
  `r#true` is a path.
- `const` starts a closure only before `move`/`use`/`static`/`|`/`||` (`check_const_closure`, mod.rs:728), so
  `const async || 1` → error (FIXME #146122). DIFF: ra accepts. verified.
- `for <`: `choose_generics_over_qpath(1)` (generics.rs:660) treats `for <` followed by `>`, `#`, `const`, or
  (LIFETIME|IDENT) + (`>` `,` `:` `=`) as a closure binder. Hence `for <T>::C in x {}` is mis-dispatched to a
  closure → error, whereas `for <T as Tr>::C in x {}` is a `for` loop over a qualified-path pattern. DIFF: ra
  rejects both. verified.
- `gen` closures cannot start an expression: the dispatch only knows `gen {` / `gen move {` / `gen use {`, so
  `gen || 1` and `gen move || 1` are errors in 2024, while `async gen || 1`, `static gen || 1` and
  `for<'a> gen || 1` work (the marker is parsed inside `parse_expr_closure`). In 2021 `gen || 1` is
  `Binary(Or, gen, 1)`. EDITION; verified.
- `async` (2018+): `async {` / `async move {` / `async use {` → block, any other `async` → closure. In 2015
  `async` is an identifier: `async { a: 1 }` is a struct literal, `async move || 1` → RECOVERY "`async move`
  blocks are only allowed in Rust 2018 or later". EDITION; verified.
- `gen` blocks exist only in 2024; in 2021 `gen { 1 }` is a (broken) struct literal. `k#gen {}` is not
  recognised yet. EDITION; verified.
- `move(e)` → `ExprKind::Move` UNSTABLE(move_expr) (tests/ui/move-expr; DIFF: ra rejects); `move {}` → error.
- `_` → `ExprKind::Underscore` in any position (only meaningful in destructuring assignment: `_ = x`,
  `(_, a) = x`, `S { a, .. } = x`).
- `builtin # name(…)` no longer exists: `builtin # offset_of(S, a)` → error. Its replacements are the forced
  keywords `k#offset_of`, `k#type_ascribe`, `k#wrap_binder`, `k#unwrap_binder` (all UNSTABLE(internal_syntax),
  `k#` needs edition ≥ 2021; in 2015 `k#offset_of(…)` lexes as `k` `#` … → error). DIFF: ra still parses
  `builtin # offset_of/format_args/asm/global_asm/naked_asm/include_bytes` and `k#offset_of`, but not
  `k#type_ascribe`/`k#wrap_binder`. tests/ui/feature-gates/feature-gate-internal_syntax.rs; verified.
- A lifetime not forming a label: `'a;`, `let c = 'a;` → error "expected `while`, `for`, `loop` or `{` after a
  label" (RECOVERY treats `'a` as an unclosed char literal where plausible); `return 'a` → same error.
- `do x` → error; `yeet 1` (without `do`) → error (`yeet` is an ordinary identifier).
- `try!(x)` in 2018+ → RECOVERY "use of deprecated `try` macro"; `r#try!(x)` and 2015 `try!(x)` are macro
  calls. EDITION; verified.
- `ExprKind` variants never produced by this parser: `InlineAsm`, `FormatArgs`, `IncludedBytes`, `GcaMacro`
  (built by macro expansion from `asm!`, `format_args!`, `include_bytes!`, `gca!`) and `Dummy`; `Err` comes only
  from recovery. All other variants have a production in §6–§14.

#### `parse_expr_lit` — expr.rs:1422 → `ExprKind::Lit(token::Lit)`
```
parse_expr_lit = ('.' INT_NUMBER  RECOVERY → "0.N") ( LITERAL | 'true' | 'false' )    // eat_token_lit, expr.rs:2002
parse_literal_maybe_minus = '-'? (LITERAL | 'true' | 'false')    → Lit | Unary(Neg, Lit)   // expr.rs:2075
```
**Edge cases**
- The parser does not validate suffixes or literal kinds: `1foo`, `"s"suffix`, `'c'x`, `b'a'y`, `1.0u8`, `1e3`
  all parse (`rustc-dump check` ok); errors come from `LitKind::from_token_lit` later. verified.
- `.5` → RECOVERY "float literals must have an integer part".
- Lexer interplay: `1.` is a float unless followed by `.` or an identifier start: `1.()` = `Call(Lit "1.")`,
  `1.foo()` = `MethodCall(Lit 1)`, `1..2` = range, `1.0.foo()`, `1.0.x`. verified.

#### `parse_expr_tuple_parens` — expr.rs:1433 → `ExprKind::{Paren, Tup}`
```
parse_expr_tuple_parens = '(' ( e (',' e)* ','? )? ')'       // e = parse_expr_res{:= r ∩ ALLOW_LET}
                          // exactly one element without trailing comma → Paren, otherwise Tup (`()` = Tup([]))
```
**Edge cases**
- `Paren` is kept in the AST; it matters for chained comparisons, let chains and let-else.
- Only ALLOW_LET survives: struct literals are allowed inside parens even in conditions, and
  `if (let x = 1) {}` is parsed, then rejected by `CondChecker`. DIFF: ra accepts `if (let …) {}`. verified.
- RECOVERY `(T)::x`, `[u8]::foo()` → "missing angle brackets in associated item path" (`maybe_recover_from_bad_qpath`).

#### `parse_expr_array_or_repeat` — expr.rs:1463 → `ExprKind::{Array, Repeat}`
```
parse_expr_array_or_repeat = '[' ']' | '[' parse_expr ';' parse_expr_anon_const ']'
                           | '[' parse_expr (',' parse_expr)* ','? ']'
```
**Edge cases**: `[1; N + 1]` (count is a full expression); `[1; 3,]` → error. verified.

#### `parse_expr_path_start` — expr.rs:1494 → `ExprKind::{Path, MacCall, Struct}`
```
parse_expr_path_start = ( '<'(split from '<<') <rustc: parse_qpath>(Expr) | <rustc: parse_path>(Expr) )
                        ( '!' <rustc: parse_delim_args>     → MacCall      // with qself: error
                        | '{' maybe_parse_struct_expr       → Struct
                        | ε                                 → Path(qself?, path) )
```
**Edge cases**
- `<T>::m!()` → error "macros cannot use qualified paths" (DIFF: ra accepts); `a::<T>::m!()` is accepted by
  the parser; `m! x` → error (delimiter required). verified.
- Generic args in expression paths need `::<`: `Vec<u8>::new()` → chained-comparison error (DIFF: ra no
  error); `Vec::<u8>::new()` fine. verified.
- `<S as T>::A { a: 1 }` struct literal with qualified path: UNSTABLE(more_qualified_paths). verified.
- RECOVERY `<=A>::c()` (not split into a qpath: error "expected expression, found `<=`").

#### `maybe_parse_struct_expr` — expr.rs:3441
```
maybe_parse_struct_expr =
      ¬{NO_STRUCT_LITERAL}                        '{' parse_expr_struct
    | {NO_STRUCT_LITERAL} ∧ is_likely_struct_lit  RECOVERY '{' parse_expr_struct + "struct literals are not allowed here"
    | otherwise: not a struct literal (the `{` is left for the caller)
is_likely_struct_lit = '{' IDENT (',' | ':')                                         // expr.rs:3435
```
**Edge cases**
- `if x == S { a: 1 } {}` (and `match S { a: 1 } {}`, `for x in S { a: 1 } {}`, `while S { a: 1 } == x {}`,
  `if S { a: 1 }.foo() {}`) → RECOVERY error. `if x == S {} {}` and `if x == S { a } {}` are *valid*: `S` is the
  operand, the first block the body, the second block a separate statement. tests/ui/parser/struct-literals-in-invalid-places.rs;
  verified.
- `match x { A, }` → the scrutinee `x { A, }` looks like a struct literal → error. verified.

#### `parse_expr_struct` / `parse_struct_fields` / `parse_expr_field` — expr.rs:3734 / 3530 / 3791 → `ExprKind::Struct(StructExpr { qself, path, fields, rest })`
```
parse_expr_struct   = parse_struct_fields '}'
parse_struct_fields = ( parse_expr_field ',' )* ( parse_expr_field | '..' parse_expr | '..' )?
                      // '..' expr → StructRest::Base, '..' before '}' → StructRest::Rest, else None
                      // (NoneWithError after a recovered error)
parse_expr_field    = OuterAttr* ( IDENT                                   // shorthand: field `x: x`
                                 | (IDENT | INT_NUMBER) ':' parse_expr )   // parse_field_name, mod.rs:1358
```
**Edge cases**
- `S { .. }` and `S { a: 1, .. }` (StructRest::Rest; default field values / destructuring assignment) parse
  in every expression position. verified.
- The base must be last and without trailing comma: `S { a: 1, ..base, }`, `S { ..base, a: 1 }` → error
  "cannot use a comma after the base struct". The base is a full expression: `S { ..x.. }` has base `x..`.
- Numeric field names only with `:`: `S { 0: a, 1: b }`; shorthand `S { 0 }` → error "expected identifier".
  DIFF: ra accepts numeric shorthand (which also makes ra accept the 2015 struct literal `async { 1 }`). verified.
- RECOVERY: `S { a = 1 }`, `S { a: 1, ...base }`, `_ { a: 1 }`, `{ a: 1 }` (pathless), `foo { return 42; }`
  in a let initializer ("missing `else`?" via IN_LET).

---

### 10. Blocks and labels

#### `parse_block_common` — stmt.rs:719 → `ast::Block { stmts, rules: Default | Unsafe(UserProvided) }`
```
parse_block_common(lo, mode) = $b:block | [RECOVERY block label] '{' InnerAttr* parse_block_tail     // §15
parse_inner_attrs_and_block  = parse_block_common(Default)          // stmt.rs:708; loop/while/for bodies, async/gen/try/const blocks
parse_block                  = parse_inner_attrs_and_block, inner attributes → error   // stmt.rs:524; if/else/let-else blocks
parse_expr_block(label?, mode) = parse_block_common → ExprKind::Block(block, label?)   // expr.rs:2112; `{}`, `unsafe {}`, `'a: {}`
parse_simple_block           = parse_block → ExprKind::Block(block, None)               // else branch
parse_const_block(pat)       = 'const' parse_inner_attrs_and_block → ExprKind::ConstBlock(AnonConst)   // mod.rs:1296; pat ⇒ error
parse_gen_block              = ('async' 'gen'? | 'gen') ('move' | 'use')? parse_inner_attrs_and_block
                               → ExprKind::Gen(CaptureBy, block, Async | Gen | AsyncGen, decl_span)   // expr.rs:3399
parse_try_block              = ('bikeshed' <rustc: parse_ty>)? parse_inner_attrs_and_block → ExprKind::TryBlock(block, ty?)   // expr.rs:3361
```
**Edge cases**
- Inner attributes are accepted in plain, `unsafe`, labeled, `const`, `async`/`gen`, `try` blocks, loop bodies,
  closure bodies after `->`, `match` bodies and function bodies; rejected in `if`/`else` blocks and the
  let-else block ("an inner attribute is not permitted in this context"). DIFF: ra rejects inner attributes in
  block expressions outside statement position (`let c = { #![a] 1 };`, `|| -> u8 { #![a] 1 }`). verified.
- `unsafe {}` is `ExprKind::Block` (rules `Unsafe`), hence block-like; `async {}`/`gen {}` are `ExprKind::Gen`
  and NOT block-like (§16).
- `async use {}`, `gen use {}` UNSTABLE(ergonomic_clones) (DIFF: ra rejects `async use {}`); `gen`,
  `async gen` UNSTABLE(gen_blocks) EDITION 2024; `gen async {}` → error. verified.
- `try {}` UNSTABLE(try_blocks), EDITION 2018+ (2015: struct literal `try { … }`); `try bikeshed T {}`
  UNSTABLE(try_blocks_heterogeneous); `try {} catch {}` and `do catch {}` RECOVERY. verified.
- `const {}` in pattern position → error "const blocks cannot be used as patterns" (§17).

#### `parse_expr_labeled` — expr.rs:1544 / `eat_label` — expr.rs:2906
```
parse_expr_labeled = LIFETIME_IDENT ':' ( 'while' parse_expr_while | 'for' parse_expr_for
                                        | 'loop' parse_expr_loop   | ('{' | $b) parse_expr_block )
                     // RECOVERY: missing ':', unclosed char literal, non-block expression after the label
eat_label = LIFETIME_IDENT                    // keyword names (`'fn`) → error, label still built
```
**Edge cases**
- Only `{`, `loop`, `while`, `for` may follow a label: `'a: unsafe {}`, `'a: async {}`, `'a: 1 + 2` → error.
- `'fn: loop {}` → "labels cannot use keyword names". DIFF: ra accepts. verified.
- RECOVERY: `'a { 1 }` (missing colon), `a: loop {}` at statement start ("malformed loop label"), `loop 'a: {}`
  ("block label not supported here"). verified.

---

### 11. `if`, `let` expressions, let chains, loops

#### `parse_expr_if` — expr.rs:2383 → `ExprKind::If(cond, block, else?)`
```
parse_expr_if       = 'if' parse_expr_cond(EditionDependent(edition of `if`)) parse_if_after_cond
parse_if_after_cond = [RECOVERY OuterAttr*] parse_block ( 'else' parse_expr_else )?      // expr.rs:2392
parse_expr_else     = [RECOVERY OuterAttr*] ( 'if' parse_expr_if                → If
                                            | parse_simple_block                → Block )   // RECOVERY `else cond {`
parse_expr_cond(p)  = parse_expr_res{:= NO_STRUCT_LITERAL | ALLOW_LET} ; CondChecker(p)   // expr.rs:2516
```
**Edge cases**
- `if {} {}` is valid (block condition); `if x + {}` / `if x` followed by `else` → RECOVERY missing block;
  `if x #[a] {}` → error; `if x {} else 1;` → error; the then-block forbids inner attributes. verified.
- The else branch is always `Block` or `If` in the AST.

#### `parse_expr_let` — expr.rs:2533 → `ExprKind::Let(pat, scrutinee, span, Recovered)`
```
parse_expr_let = 'let' parse_pat_no_top_guard(RecoverComma::Yes) ('=' | '==' RECOVERY) parse_expr_assoc(>LAnd)
```
**Edge cases**
- Scrutinee bound `(>LAnd)`: `if let x = a && b` = `(let x = a) && b`; `a == b`, `a | b`, `a as T` stay inside
  the scrutinee; `if let x = a || b` → error "`||` operators are not supported in let chain conditions";
  `if let x = a..b`, `if let x = a = b` → error (`Range`/`Assign` over a `let`). verified.
- Top-level or-patterns and a leading `|` are allowed (`if let A | B = x`, `if let | A = x` → single-element
  `Or`), guards are not. verified.
- The scrutinee inherits NO_STRUCT_LITERAL: `if let x = S { a: 1 } {}` → RECOVERY error; parenthesize. verified.
- Without ALLOW_LET the `let` is still parsed (Recovered::Yes) with an error: `let x = let y = 1;`,
  `foo(let x = 1)`, `match let x = y {}`, `|| let x = 1`, `1..let x = y`. verified.

#### `CondChecker` — expr.rs:3979
Post-parse visitor over a condition / guard. `Binary(And)` is transparent; `Binary(Or)` forbids `let` below it
("`||` operators are not supported in let chain conditions"); `Paren` forbids it; any other operator node
(`Unary`, `Assign`, `AssignOp`, `Range`, `Cast`, `Call`, `MethodCall`, `Field`, `Index`, `Tup`, …) forbids it
("expected expression, found `let` statement"); nested `let` (depth > 1, i.e. in a chain) requires both the
`if`/`while` and the `let` to be edition 2024 (`LetChainsPolicy::EditionDependent`); match guards use
`AlwaysAllowed`.

**Edge cases**
- EDITION: `if let Some(x) = y && z {}`, `if z && let Some(x) = y {}`, `while let … && … {}` → "let chains are
  only allowed in Rust 2024 or later" in 2015/2018/2021 (a single top-level `let` is fine everywhere). DIFF: ra
  accepts chains in every edition. tests/ui/rfcs/rfc-2497-if-let-chains/edition-gate.rs; verified.
- Match guards accept `if let` and chains in every edition: `_ if let Some(y) = z && w =>` (2021). verified.
- Rejected positions: `if (let x = y) {}`, `if (let x = y) && z {}`, `if !let x = y {}`, `if [let x = 1] {}`,
  `if (let x = 1, true).0 {}`, `if let x = a && b = c {}`, `_ if (let Some(y) = z) =>`. DIFF: ra accepts the
  parenthesized forms. tests/ui/rfcs/rfc-2497-if-let-chains/disallowed-positions.rs; verified.
- A `let` statement inside a block in a condition is a different construct: `if { let x = 1; x } {}` is fine.

#### `parse_expr_while` — expr.rs:2863 → `ExprKind::While(cond, block, label?)`
```
parse_expr_while = 'while' parse_expr_cond(EditionDependent) parse_inner_attrs_and_block [RECOVERY 'else' …]
```
#### `parse_expr_loop` — expr.rs:2891 → `ExprKind::Loop(block, label?, loop_span)`
```
parse_expr_loop = 'loop' parse_inner_attrs_and_block [RECOVERY 'else' …]
```
#### `parse_expr_for` / `parse_for_head` — expr.rs:2756 / 2692 → `ExprKind::ForLoop(ForLoop { pat, iter, body, label, kind })`
```
parse_expr_for = 'for' 'await'? parse_for_head parse_inner_attrs_and_block [RECOVERY 'else' …]
parse_for_head = parse_pat_allow_top_guard 'in' parse_expr_res{:=NO_STRUCT_LITERAL}
```
**Edge cases**
- `for await x in y {}` → `ForLoopKind::ForAwait`, UNSTABLE(async_for_loop), EDITION 2018+ (2015: error).
  DIFF: ra rejects. verified.
- The head pattern allows top-level `|` and a top-level guard: `for A | B in y {}`,
  `for x if x > 0 in y {}` UNSTABLE(guard_patterns) (DIFF: ra rejects the guard). verified.
- RECOVERY: `for (x in y) {}`, `for x y {}` / `for x of y {}` / `for x = y` (missing `in`), `for x in {}`
  (missing iterator), `for … else {}`, `while … else {}`, `loop {} else {}`. verified.
- `while`/`for`/`loop` bodies accept inner attributes; the `if` block does not. verified.

---

### 12. `match`

#### `parse_expr_match` / `parse_match_block` — expr.rs:2921 / 2930 → `ExprKind::Match(scrutinee, arms, Prefix | Postfix)`
```
parse_expr_match  = 'match' parse_expr_res{:=NO_STRUCT_LITERAL} parse_match_block
parse_match_block = '{' InnerAttr* parse_arm* '}'                 // also the body of postfix `.match`
```

#### `parse_arm` — expr.rs:3068 → `ast::Arm { attrs, pat, guard?, body: Option<Expr> }`
```
parse_arm = OuterAttr* parse_pat_no_top_guard(RecoverComma::Yes, EitherTupleOrPipe) parse_match_arm_guard?
            ( '=>' parse_expr_res{:=STMT_EXPR} ( ',' | <next is '}'> | <body is complete> )   // a ',' is always eaten if present
            | <armless: next is ',' or '}', or pat could be a never pattern> (',' | '}')  )    // body None, UNSTABLE(never_patterns)
parse_match_arm_guard = $guard | 'if' OuterAttr* parse_expr_res_after_attrs{:=ALLOW_LET | IN_IF_GUARD} ; CondChecker(AlwaysAllowed)
```
**Edge cases**
- A comma is required iff `!classify::expr_is_complete(body)` and the next token is not `}`. Complete =
  `If`, `Match` (prefix or postfix), `Block` (plain, `unsafe`, labeled), `While`, `Loop`, `ForLoop`, `TryBlock`,
  `ConstBlock`. So `A => {} B`, `A => if a {} B`, `A => loop {} B`, `A => unsafe {} B`, `A => const {} B`,
  `A => try {} B`, `A => 'a: {} B`, `A => y.match {} B` need no comma, but `A => async {} B`, `A => || {} B`,
  `A => S {} B`, `A => m!{} B`, `A => m!() B`, `A => 1 B` do. DIFF: ra accepts the `async {}` and `m!{}` forms
  without comma. verified.
- The body is parsed with STMT_EXPR, so after a block-like body the next tokens begin the next arm:
  `_ => {} - 1 => {}` (second pattern `-1`), `_ => {} (1) => {}` (pattern `(1)`), `_ => {} | B => {}`,
  `_ => {} &B => {}`; `_ => {} + 1,` → error. `.` and `?` still continue the body: `_ => {}.foo(),`,
  `_ => if a {} else {}.foo(),`. tests/ui/parser/match-arrows-block-then-binop.rs; verified.
- Braced macro calls are not complete for arms (only for statements): `_ => m!{} (1),` is
  `Call(MacCall, [1])` (classify.rs:67). DIFF: ra ends the arm after `m!{}`. verified.
- Armless arms: `match x { Some(!) }`, `match x { Some(!) if a }` (guard kept, body `None`) and also
  `match x { A => 1, B }` — a non-never pattern directly followed by `}` — are accepted by the parser (gated
  never_patterns); `match (x) { A, }` errors instead ("unexpected `,` in pattern": comma recovery runs first for
  patterns that cannot be never patterns). DIFF: ra rejects all armless arms. tests/ui/parser/match-arm-without-body.rs; verified.
- Guards allow struct literals and `let` (chains in every edition): `A if a == S { a: 1 } =>`,
  `A if let Some(y) = z && y > 0 =>`; `A if a { 1 } }` → error (struct literal attempt, IN_IF_GUARD); `A if
  let Some(y) = z else {} =>` → error. verified.
- RECOVERY: missing comma between arms (also after an armless arm: `Some(!) None => {}`), `;` instead of `,`
  (arm body statements without braces), `=`/`->` instead of `=>`, `0..=> {}`.
- Guard conditions may start with outer attributes (`_ if #[a] y =>`), which are parsed before the restriction
  set is installed.
- Inner attributes in the match body are allowed (`match x { #![a] _ => {} }`); outer attributes on arms too.

---

### 13. Closures

#### `parse_expr_closure` — expr.rs:2151 → `ExprKind::Closure(Closure { binder, constness, movability, coroutine_marker, capture_clause, fn_decl, body })`
```
parse_expr_closure = ('for' <rustc: parse_higher_ranked_binder>)?    UNSTABLE(closure_lifetime_binder) → ClosureBinder::For
                     'const'?                                         UNSTABLE(const_closures)  // parse_closure_constness, mod.rs:1275
                     'static'?                                        UNSTABLE(coroutines)      → Movability::Static
                     ('async' 'gen'? | 'gen')?                        EDITION 2018+ ('gen': 2024+, UNSTABLE gen_blocks)
                     parse_capture_clause parse_fn_block_decl
                     ( parse_expr_res{-STMT_EXPR -ALLOW_LET}          // no return type
                     | parse_closure_block_body )                     // after `-> T`
parse_capture_clause = 'move' → Value | 'use' → Use UNSTABLE(ergonomic_clones) | ε → Ref   // `move async`, `use async`: RECOVERY
parse_fn_block_decl  = ( '||' | '|' (parse_fn_block_param (',' parse_fn_block_param)* ','?)? '|'(split '||') )
                       <rustc: parse_ret_ty>(AllowPlus::Yes)
parse_fn_block_param = OuterAttr* parse_pat_no_top_alt (':' <rustc: parse_ty>)?    // no type → TyKind::Infer
parse_closure_block_body = parse_expr_block                         // RECOVERY: expression body after `->`
```
**Edge cases**
- Qualifier order is fixed (`for<…> const static async gen move|use`): `async static ||`, `move static ||`,
  `move async ||` (RECOVERY), `static async ||` in 2015 → errors. verified.
- With `-> T` the body must be a block (`|| -> u8 1` RECOVERY) and the closure becomes an atom (§1); without it
  the body is a full expression (`|x| y = x`).
- The body keeps NO_STRUCT_LITERAL (§2): `if || S { a: 1 } {}` → error (DIFF: ra accepts).
- Parameters are PatternNoTopAlt: `|A | B| 1` is the closure `|A|` with body `B | 1`; or-patterns need parens
  (`|(A | B)| 1`); `|x: u8 = 1|` → error; attributes on params OK; `|&&x|` splits `&&`. verified.
- At statement start closures compete with items: `static move || 1;` is a closure, but `static async || 1;`
  is parsed as a `static` item (`parse_global_static_front_matter` only sees a closure before `move`/`use`/`|`/
  `||`) → error, although `let c = static async || 1;` is fine; `const || 1;` and `const move || 1;` are
  closures. DIFF: ra accepts `static async || 1;` and rejects `const ||` at statement start. verified.
- `use || 1`, `async use || 1` UNSTABLE(ergonomic_clones) (DIFF: ra rejects); `use` cannot begin the operand of
  `return`/`break` (§3). verified.
- `async` closures EDITION 2018+; `gen || 1` cannot start an expression (§9).

---

### 14. Jumps and other keyword expressions

```
parse_expr_return   = 'return' parse_expr_opt                          → Ret            // expr.rs:1701
parse_expr_yield    = 'yield' parse_expr_opt                           → Yield(Prefix)  UNSTABLE(yield_expr)   // expr.rs:1826
parse_expr_yeet     = 'do' 'yeet' parse_expr_opt                       → Yeet           UNSTABLE(yeet_expr)    // expr.rs:1709
parse_expr_become   = 'become' parse_expr                              → Become         UNSTABLE(explicit_tail_calls)  // expr.rs:1724
parse_expr_continue = 'continue' LIFETIME_IDENT?                       → Continue       // expr.rs:1809
parse_expr_break    = 'break' ( LIFETIME_IDENT ':' parse_expr_labeled                   // value = labeled loop, error
                              | LIFETIME_IDENT? ( parse_expr_opt  unless token = '{' ∧ {NO_STRUCT_LITERAL} ) )
                      → Break(label?, value?)                                            // expr.rs:1741
parse_expr_move     = 'move' '(' parse_expr ')'                        → Move           UNSTABLE(move_expr)    // expr.rs:2139
parse_expr_offset_of = 'k#offset_of' '(' <rustc: parse_ty> ',' parse_floating_field_access ','? ')'  → OffsetOf
parse_expr_type_ascribe = 'k#type_ascribe' '(' parse_expr ',' <rustc: parse_ty> ')'    → Type
parse_expr_unsafe_binder_cast = ('k#wrap_binder' | 'k#unwrap_binder') '(' parse_expr (',' <rustc: parse_ty>)? ')' → UnsafeBinderCast
parse_floating_field_access = parse_expr+    // a dotted field path parsed as Field/Lit/Path exprs and flattened (floats split), expr.rs:926
```
**Edge cases**
- `break` in a condition never takes a `{`-operand: `loop { if break {} }` = `if (break) {}`.
  Once the value has started, it is parsed without restrictions: `loop { if break S {} {} }` breaks
  with the struct literal `S {}`, and the second `{}` is the body. Elsewhere `break {} - 1` has value
  `{} - 1`. verified.
- `break 'a: loop {}` → error "parentheses are required" (value still parsed); `break 'b 'a: loop {}` is fine;
  `break 'b loop {}` is fine but linted (`BREAK_WITH_LABEL_AND_LOOP`). tests/ui/parser/lifetime_starts_expressions.rs; verified.
- RECOVERY: `break a 1`, `continue a` (identifier used as label). `continue 1`, `become;`, `return 'a` →
  errors. verified.
- `yield` is reserved in all editions, so `yield;` is a yield expression even in 2015. verified.
- `do yeet` requires both keywords; `do x` / `yeet 1` → errors.
- See §1 for operand-less jumps followed by operators.

---

### 15. Statements

#### `parse_block_tail` — stmt.rs:745 → `ast::Block`
```
parse_block_tail = parse_full_stmt* '}'         // RECOVERY per statement; `<<<<<<<` VCS markers
```

#### `parse_full_stmt` — stmt.rs:966 → `ast::Stmt`
```
parse_full_stmt = $s:stmt                                   // re-parsed with force_full_expr (no STMT_EXPR), no ';' logic
                | parse_stmt_without_recovery stmt_semi
stmt_semi = StmtKind::Expr(e), expr_requires_semi_to_be_stmt(e):  ';' → Semi(e) | <'}' or EOF> → Expr(e) (tail) | error
          | StmtKind::Expr(e), block-like:                         ';'? → Semi(e) | Expr(e)
          | StmtKind::MacCall:                                     ';'? → style Semicolon
          | StmtKind::Let:                                         ';' required
          | StmtKind::Item | StmtKind::Empty:                      nothing (a following ';' is its own Empty statement)
```
**Edge cases**
- There is no separate tail-expression node: the block's value is a trailing `StmtKind::Expr`. `if x {};` is
  `Semi(If)`; `fn f() { struct S; ; }` = `Item` + `Empty`.
- `#[a] expr` that requires `;` and is followed by something other than `;`/`}`/EOF → error
  (`#[a] x + 1 let y = 1;`); `#[a] 1 #[b] 2` → error. verified.
- RECOVERY: `:` typed for `;`, C ternary `a ? b : c`, `foo<bar, baz>()` (missing turbofish), `a: loop {}`.

#### `parse_stmt_without_recovery` — stmt.rs:51 → `ast::Stmt`
```
parse_stmt_without_recovery = OuterAttr* (
      $s:stmt
    | 'super' 'let' parse_local                   → StmtKind::Let (super_ = Some(span))   UNSTABLE(super_let)
    | 'let' parse_local                           → StmtKind::Let
    | RECOVERY 'mut' 'let' … | 'mut' IDENT … | 'auto' IDENT … | 'var' IDENT …   → Let + error
    | parse_stmt_path_start                       // if is_path_start ∧ ¬is_qpath_start ∧ ¬is_path_start_item
    | <rustc: parse_item_common>(…, AllowConstBlockItems::No)   → StmtKind::Item
    | ';'                                         → StmtKind::Empty         // attributes before it → error
    | parse_expr_res_after_attrs{:=STMT_EXPR}     → StmtKind::Expr          // {:=∅} if force_full_expr
                                                  //   RECOVERY: `(a, b) = c else { … }`
)
is_path_start_item = 'union' IDENT | 'reuse' item | trait front matter ('auto'? 'trait', 'unsafe'/'const' …, 'impl(' …)
                   | 'async' 'fn' | 'macro_rules' '!' IDENT                                  // item.rs:473
```
**Edge cases**
- Path statements are tried before items, so weak keywords start expressions unless `is_path_start_item`
  recognises an item: `union::a();`, `union {}` (struct literal), `macro_rules::a();`, `safe;`, `default;`,
  `auto;` vs. items `union U { a: u8 }`, `auto trait T {}`, `macro_rules! m { … }`. verified.
- Keywords starting both items and expressions (`parse_item_common` returns `None` for non-items):
  `const {}` (expression; `AllowConstBlockItems::No`) vs `const X: u8 = 1;`; `const ||` (closure);
  `static ||`/`static move ||` (closure) vs `static X: u8 = 1;` vs `static async || 1;` (item → error);
  `async {}`/`async ||` vs `async fn`; `unsafe {}` vs `unsafe fn`/`unsafe impl`/`unsafe extern "C" {}`.
  verified.
- `::a::b();`, `crate::x();`, `self::x();`, `super::x();` use `parse_stmt_path_start`; `<T>::x();` and
  `<<T>::A as B>::x();` use the generic expression route. verified.
- Outer attributes followed by `;` or `}` → "expected statement after outer attribute"; a doc comment right
  before `}` → "found a documentation comment that doesn't document anything". verified.

#### `parse_stmt_path_start` — stmt.rs:204
```
parse_stmt_path_start = <rustc: parse_path>(Expr)
      ( '!' parse_stmt_mac
      | '{' parse_expr_struct then_rest               // ALWAYS a struct literal here (no restriction check)
      | then_rest )
then_rest = {:=STMT_EXPR} parse_expr_dot_or_call_with ; {:=STMT_EXPR} parse_expr_assoc_rest(Unbounded, starts_stmt)
```
**Edge cases**
- `S {}.foo();`, `S {} - 1;` (`(S {}) - 1`: struct literals are not block-like), `S {} let x = 1;` → error.
  verified.
- The statement's outer attributes become the expression's attributes (`UsePreAttrPos::Yes`).
- Every macro invocation at statement start goes through this route (`m!(…)`, `a::m!{…}`) and becomes
  `StmtKind::MacCall` or an expression — never `StmtKind::Item`; only `macro_rules! name {…}` (an item thanks to
  `is_path_start_item`) and `macro name …` are items.

#### `parse_stmt_mac` — stmt.rs:249 → `StmtKind::MacCall(MacCallStmt { style, .. })` | `StmtKind::Expr(MacCall …)`
```
parse_stmt_mac = <rustc: parse_delim_args>
      ( <'{…}' ∧ next ∉ {'.', '?'}> | <next ∈ {';', EOF}> )    → StmtKind::MacCall (Braces | NoBraces; ';' → Semicolon)
    | otherwise: ExprKind::MacCall parse_expr_dot_or_call_with parse_expr_assoc_rest(Unbounded)   // inherited restrictions
                                                               → StmtKind::Expr
```
**Edge cases**
- `m!{} (1);` = MacCall statement + `(1)`; `m!{} - 1;` = MacCall + `-1`; `m!{}.foo();` and `m!{}?;` are
  expression statements; `m!() - 1;` = `Binary(MacCall, 1)`; `m!() (1);` = `Call`. classify.rs:67; verified.
- `m!{} let x = 1;` is fine; `m!() let x = 1;` and `m![] let x = 1;` → error (`;` required). A tail `m![]`
  before `}` is `Stmt::Expr(MacCall)`, while `m!();` is `Stmt::MacCall`. verified.
- The expression continuation does not reset restrictions (NO_STRUCT_LITERAL leak, §2).

#### `parse_local` — stmt.rs:321 → `ast::Local { super_, pat, ty?, kind: Decl | Init(e) | InitElse(e, block) }`
```
parse_local = [RECOVERY 'const' IDENT] parse_pat_before_ty(None, RecoverComma::Yes, LetBinding)
              (':' <rustc: parse_ty>)?                       // RECOVERY `:` typed for `=`
              parse_initializer?
              ('else' parse_block)?                          // only after an initializer; `else if` → error
parse_initializer = ('=' | RECOVERY '+=' '-=' '*=' '/=' '%=' '^=' '&=' '|=' '<<=' '>>=') parse_expr_in_let   // stmt.rs:493
```
**Edge cases (let-else)**
- The initializer must not be a lazy boolean (`check_let_else_init_bool_expr`, stmt.rs:452): `let x = a && b
  else {}` and `|| b` → error, unless the initializer is a single token tree (`(a && b)`, an invisible-delimited
  `$e`). DIFF: ra accepts. tests/ui/let-else/let-else-bool-binop-init.rs; verified.
- The initializer must not end with `}` (`check_let_else_init_trailing_brace`, stmt.rs:467; checked only when the
  token before `else` is `}`): `expr_trailing_brace` walks the rightmost operand of
  AddrOf/Assign/AssignOp/Binary/Break/Let/Range/Ret/Unary/Yeet/Move/Become/Yield/closure body and reports
  Block/If/Match/Loop/While/ForLoop/Struct/TryBlock/Gen/ConstBlock, a braced MacCall, or a cast whose type ends
  in a braced macro. Errors: `let x = {} else`, `= if a {1} else {2} else`, `= match a {} else`, `= S {} else`,
  `= a + {b} else`, `= || {} else`, `= m!{} else`, `= a..{b} else`, `= return {} else`, `= unsafe {} else`,
  `= &{} else`, `= a as m!{} else`. Fine: `= m!() else`, `= (if a {1} else {2}) else`, `= {}.foo() else`,
  `= [{}] else`. ra implements the same rule. tests/ui/let-else/let-else-brace-before-else.rs; verified.
- `let x else {}` → error (DIFF: ra accepts); `let x = a else if b {}` → "conditional `else if` is not
  supported for `let...else`"; the else block rejects inner attributes; `;` after it is mandatory. verified.

**Edge cases (other)**
- `let` statements always end with `;`, even last in a block (`{ let x = 1 }` → error). verified.
- Top-level or-patterns are parsed only to be rejected: `let A | B = x;`, `let | a = x;` → "`let` bindings
  require top-level or-patterns in parentheses" (PatternLocation::LetBinding). DIFF: ra accepts both.
  `let (A | B) = x;` is fine. verified.
- Guards only inside parentheses: `let (x if c) = y;` UNSTABLE(guard_patterns) (DIFF: ra rejects);
  `let x if c = y;` → error. verified.
- `super let x = 1;` and `super let Some(x) = y else { return };` UNSTABLE(super_let)
  (tests/ui/feature-gates/feature-gate-super-let.rs).
- RECOVERY: `mut let x`, `let const x`, `auto x = 1`, `var x = 1`, `mut x = 1`, `let x += 1`, `let a, b = x;`,
  `let x<T> = y;`, `let x: = 1;`. verified.

---

### 16. Statement classification (`classify.rs`)

```
expr_is_complete(e)              = e ∈ { If, Match (Prefix or Postfix), Block (any rules, labeled or not),
                                         While, Loop, ForLoop, TryBlock, ConstBlock }          // classify.rs:40
expr_requires_semi_to_be_stmt(e) = e is MacCall ? delimiter ≠ Brace : ¬expr_is_complete(e)     // classify.rs:78
expr_trailing_brace(e)           = innermost rightmost subexpression ending in '}'             // classify.rs:178 (let-else)
leading_labeled_expr(e)          = leftmost subexpression is a labeled Block/Loop/While/ForLoop  // classify.rs:101 (parens for `break`)
Parser::expr_is_complete(e)      = {STMT_EXPR} ∧ classify::expr_is_complete(e)                  // expr.rs:263
```
**Edge cases**
- `Gen` (async/gen blocks) and closures are never complete: `async {} - 1;` = `Binary(Sub, Gen, 1)`,
  `async {} let x = 1;` and `gen {} let x = 1;` → error. DIFF: ra treats async/gen blocks as block-like (two
  statements, no error). verified.
- Postfix `match` is complete: `y.match {} - 1;` = two statements, `y.match {} let z = 1;` is fine.
- A braced macro call needs no `;` as a statement but is not complete for arms or for the binary/postfix
  loops (`let v = m!{} - 1;` is a subtraction).
- After a complete statement expression the next operator falls into two classes
  (`op_can_continue_stmt_expr_unambiguously`, expr/diagnostics.rs:355):
  `=`, `op=`, `as`, `^`, `/`, `>=`, `>`, `<=`, `%`, `>>` cannot start a statement → RECOVERY: error, then parsed
  as a binary expression (`{ 4 } / 2;`, `{} as T;`, `{} = x;`, `{} > 1;`, `if x {} else {} as T;`);
  `+`, `-`, `*`, `&`, `&&`, `|`, `||`, `<`, `<<`, `==`, `!=`, `..`, `..=` end the statement and start the next one:
  `{} - 1;` (`-1`), `{} *x;` (deref), `{} && x;` (`&&x`), `{} ..x;` (prefix range), `{} || 1;` (closure),
  `{} <T>::x();` (qpath), `{} + 1;` (RECOVERY "leading `+`"), `{} == 1;` (error). ra agrees.
  tests/ui/parser/expr-as-stmt.rs; verified.
- Position decides: `if x {} else {} as T` and `{} - 1` are single expressions inside `let y = …;` but not at
  statement start; `if x {} let y = 1;`, `while x {} (1, 2);`, `loop {} [1];`, `unsafe {} (1);`,
  `const {} - 1;`, `'a: {} - 1;` are each two statements. verified.

---

### 17. Patterns

#### Entry points — pat.rs:103 / 135 / 152 / 164 / 256 / 309
```
parse_pat_allow_top_guard = parse_pat_no_top_guard ( 'if' ($guard | parse_expr) → PatKind::Guard(p, guard) )?   UNSTABLE(guard_patterns)
parse_pat_no_top_guard    = parse_pat_no_top_guard_inner
parse_pat_no_top_guard_inner = eat_or_separator? parse_pat_no_top_alt ( eat_or_separator parse_pat_no_top_alt )*
                            // ≥2 alternatives → Or(ps); a leading '|' with ONE alternative → Or([p])
eat_or_separator = '|' | '||' (RECOVERY) | '|' or '||' before '=>' 'if' '=' ';' ':' ',' ']' ')' '}' (RECOVERY trailing vert)
parse_pat_no_top_alt      = parse_pat_with_range_pat(allow_range_pat = true)
parse_pat_before_ty(loc)  = parse_pat_no_top_guard_inner ':'?        // a top-level Or → error (LetBinding / FunctionParameter)
parse_fn_param_pat_colon  = ['||' RECOVERY] parse_pat_before_ty(FunctionParameter)
```

| context | entry | top-level `\|` | top-level `if` guard |
|---|---|---|---|
| match arm (`parse_arm`) | `parse_pat_no_top_guard` | yes | arm guard instead |
| `if let` / `while let` (`parse_expr_let`) | `parse_pat_no_top_guard` | yes | no |
| `let` statement (`parse_local`) | `parse_pat_before_ty` | error | no |
| fn params / closure params | `parse_fn_param_pat_colon` / `parse_pat_no_top_alt` | error / no | no |
| `for` head | `parse_pat_allow_top_guard` | yes | yes (UNSTABLE) |
| tuple, slice, tuple-struct elements; struct field `name: pat`; `k#deref(…)` | `parse_pat_allow_top_guard` | yes | yes (UNSTABLE) |
| `@` subpattern, `mut` operand | `parse_pat_no_top_alt` | no | no |
| `&` operand, `box` operand | `parse_pat_with_range_pat(false)` | no | no |
| `$p:pat` (2021+) / `$p:pat_param` | `parse_pat_no_top_guard` / `parse_pat_no_top_alt` | yes / no | no |

**Edge cases**
- `| A => {}` and `if let | a = x` produce a single-element `PatKind::Or` (contrary to the documented
  `len >= 2` invariant). Leading `|` is allowed in nested positions (`Some(| A | B)`) and in arms/let
  expressions, but is an error in `let` statements and fn params. verified.
- `RecoverComma::Yes` (let statements, arms, `let` expressions, `for` heads): `let a, b = x;`,
  `match x { a, b => {} }` → RECOVERY "unexpected `,` in pattern" (skipped when the pattern could be a never
  pattern). `CommaRecoveryMode::LikelyTuple` (let, `let` expressions, `for`) vs `EitherTupleOrPipe` (arms,
  nested elements) only changes the suggestion. `PatternLocation` only selects diagnostics (and disables the
  `x<T>` turbofish hint for params).
- RECOVERY: `A || B` (`||` as `|`), `A | =>` (trailing vert), `let` before a pattern (`match x { let a => }`).
  Only one leading `|` is allowed: `| | A =>` → error. verified.
- `PatKind` coverage: every variant except `Missing` has a production in this section; `Missing` is produced
  only for anonymous parameters (`trait T { fn f(u8); }` in 2015, fn-pointer types) by Appendix A
  (`<rustc: parse_param_general>`), and `Err` only by recovery.
- `fn g(A | B: u8) {}` and `fn g(| a: u8) {}` → "function parameters require top-level or-patterns in
  parentheses". DIFF: ra accepts the former. verified.

#### `parse_pat_with_range_pat` — pat.rs:720 → `ast::Pat`
```
parse_pat_with_range_pat(allow_range) = $p:pat | $p:pat_param | [RECOVERY 'let'] (
      ('&' | '&&') parse_pat_deref                                   → Ref
    | '(' parse_pat_tuple_or_parens                                  → Tuple | Paren
    | '[' ( parse_pat_allow_top_guard (',' parse_pat_allow_top_guard)* ','? )? ']'   → Slice
    | '..'  ¬is_pat_range_end_start(1)                               → Rest
    | '...' ¬is_pat_range_end_start(1)                               RECOVERY → Rest
    | parse_range_end parse_pat_range_to                             → Range(None, Some(end), form)
    | '!'                                                            → Never      UNSTABLE(never_patterns)
    | '_'                                                            → Wild
    | 'mut' parse_pat_ident_mut
    | 'ref' parse_pin_and_mut parse_pat_ident                        → Ident(BindingMode(ByRef::Yes(pin, mut), Not), …)
    | 'box' parse_pat_box                                            RECOVERY → Deref
    | 'const' '{' … (parse_range_end parse_pat_range_begin_with)?    error "const blocks cannot be used as patterns"
    | 'k#deref' '(' parse_pat_allow_top_guard ')'                    → Deref      UNSTABLE(internal_syntax)
    | can_be_ident_pat parse_pat_ident(BindingMode::NONE)            → Ident
    | is_start_of_pat_with_path ( '<' <rustc: parse_qpath>(Pat) | <rustc: parse_path>(Pat) )
          ( '!' <rustc: parse_delim_args>                            → MacCall    // only without qself
          | parse_range_end parse_pat_range_begin_with               → Range(Some(Path), …)
          | '{' parse_pat_struct                                     → Struct
          | '(' parse_pat_tuple_struct                               → TupleStruct
          | ε                                                        → Path(qself?, path) )
    | LIFETIME_IDENT ¬':'                                            RECOVERY → Expr(Lit char)
    | parse_literal_maybe_minus (parse_range_end parse_pat_range_begin_with)?   → Expr(lit) | Range
  ) ( '@' RECOVERY recover_intersection_pat )?
  // allow_range = false: any Range except `a...b` → error "the range pattern here has ambiguous interpretation"
can_be_ident_pat = IDENT ∧ ¬'true'/'false' ∧ ¬path-segment keyword ∧ ¬'in'
                   ∧ next ∉ { '(' '{' '...' '..=' '..' '::' '!' }                              // pat.rs:1498
is_start_of_pat_with_path = is_path_start | (RECOVERY) IDENT other than 'true' 'false' 'in'    // pat.rs:1491
```
**Edge cases**
- `true`/`false` are literal patterns; `self`/`Self`/`super`/`crate` start paths (`Self`, `Self(a)`,
  `Self { a }`, `self::A`, `crate::A`). `A` alone is `Ident` (binding vs unit struct is decided later);
  `A::B`, `::a::B` are `Path`. verified.
- Qualified paths: `<T>::C`, `<T as Tr>::C`, `<<T as A>::B as C>::D` (`<<` split), `<T>::C(a)`, `<T>::C { a }`
  (UNSTABLE more_qualified_paths), `<T>::A..=<T>::B`; `<T>::m!()` → error. DIFF: ra accepts the macro. verified.
- Generic args need `::<`: `S::<T>(a)` fine, `S<T>(a)` / `let x<T> = y` → RECOVERY "generic args in patterns
  require the turbofish syntax". verified.
- Macro patterns: `m!()`, `a::m![x]`, `m!{}`; `deref!(p)` is an ordinary macro pattern, `k#deref(p)` is the
  built-in `PatKind::Deref`. verified.
- Literals: any literal token (suffixes, byte/C/raw strings) and `-` before a numeric literal: `-1`, `-1.5`
  (`Expr(Unary(Neg, Lit))`); `-A`, `--1`, `+1` → error. verified.
- `!` never pattern anywhere a pattern is expected (`let ! = x;`, `fn g(!: Void)`, `a @ !`). DIFF: ra rejects.
  tests/ui/rfcs/rfc-0000-never_patterns/; verified.
- `..` is a pattern on its own syntactically (`let .. = x;`, `match x { .. => {} }`); meaning is checked later.
- `const { 1 }` (also as a range bound) → error "const blocks cannot be used as patterns" (inline const patterns
  were removed). DIFF: ra accepts. tests/ui/inline-const/in-pat-recovery.rs; verified.
- RECOVERY (`maybe_recover_trailing_expr`, IS_PAT): an ident/path/literal/paren pattern followed by `.x`, `.0`,
  `?`, `[expr]`, `as` or a binary operator other than `|` is re-parsed as an expression and reported "expected a
  pattern, found an expression": `a.b() =>`, `a[0] =>`, `1 + 1 =>`, `0..=1 + 2 =>`. verified.
- RECOVERY: `Some(_) @ a` (swapped `@`), `A(x) @ B(y)`, `'a =>` (unclosed char), `[u8]::A` (bad qpath),
  `a:b` (`::` typo).

#### `parse_pat_deref` — pat.rs:1000 → `PatKind::Ref(pat, Pinnedness, Mutability)`
```
parse_pat_deref = '&'(split '&&') [LIFETIME_IDENT RECOVERY] parse_pin_and_mut parse_pat_with_range_pat(allow_range = false)
parse_pin_and_mut = 'pin' ('const' | 'mut')  UNSTABLE(pin_ergonomics) | 'mut'?                 // ty.rs:806
```
**Edge cases**
- `&&a` = `Ref(Ref(a))`, `&&mut a` = `&(&mut a)`; `&pin mut a` UNSTABLE (DIFF: ra rejects); `&'a x` RECOVERY.
- `&0..=5`, `&0..5`, `&0..` → error "the range pattern here has ambiguous interpretation"; the legacy
  `&0...5` is exempt and accepted; `&(0..=5)` is the fix. DIFF: ra accepts `&0..=5`. verified.

#### `parse_pat_tuple_or_parens` — pat.rs:1018 → `PatKind::{Tuple, Paren}`
```
parse_pat_tuple_or_parens = '(' ( parse_pat_allow_top_guard [RECOVERY ':' Ty] (',' …)* ','? )? ')'
                            // exactly one element, no trailing comma, not `..` → Paren; otherwise Tuple
```
**Edge cases**: `(a)` Paren, `(a,)` / `()` / `(a, .., b)` Tuple, `(..)` = `Tuple([Rest])` (not Paren);
`(A | B)` and `(x if c)` allowed; RECOVERY `(0)..=5` ("range pattern bounds cannot have parentheses"),
`(a: bool, b)` inline type annotations. DIFF: ra accepts `(0)..=5`. verified.

#### `parse_pat_ident` — pat.rs:1515 → `PatKind::Ident(BindingMode, ident, sub?)`
```
parse_pat_ident(mode) = IDENT [RECOVERY '<' type…] ( '@' parse_pat_no_top_alt )?     // followed by '(' → error
```
**Edge cases**
- `a @ b @ c` nests to the right; in an arm `a @ B | C` = `Or[a @ B, C]`; `a @ (B | C)`, `a @ 0..5`,
  `[a, rest @ ..]`, `[ref rest @ ..]` are fine. verified.
- `ref Some(x)` / `ref (a, b)` → error ("expected identifier"); `ref box a` RECOVERY (order swapped). verified.

#### `parse_pat_ident_mut` — pat.rs:1241
```
parse_pat_ident_mut = 'mut' [RECOVERY 'mut'+] parse_byref [RECOVERY 'mut'+] parse_pat_no_top_alt
    // result Ident(by-value, Not) → BindingMode(byref, Mut); anything else → error and every by-value
    // binding inside is made `mut`
parse_byref = 'ref' parse_pin_and_mut | ε                                              // mod.rs:1329
```
**Edge cases**
- `mut x`, `mut x @ p`; `mut ref x`, `mut ref mut x` UNSTABLE(mut_ref); `mut ref pin mut x` (+pin_ergonomics).
  DIFF: ra rejects `mut ref`. verified.
- `mut (a, b)` → error "`mut` must be attached to each individual binding" (AST keeps both bindings `mut`);
  `mut 1` → "`mut` must be followed by a named binding"; `mut mut a` RECOVERY. tests/ui/parser/mut-patterns.rs; verified.

#### Range patterns — `parse_range_end` pat.rs:1353, `parse_pat_range_begin_with` 1368, `parse_pat_range_to` 1419, `is_pat_range_end_start` 1429, `parse_pat_range_end` 1446 → `PatKind::Range(start?, end?, Spanned<RangeEnd>)`
```
parse_range_end = '...' → Included(DotDotDot) | '..=' → Included(DotDotEq) | '..' → Excluded
parse_pat_range_begin_with(begin, form) = ( is_pat_range_end_start(0) parse_pat_range_end )?   // Included without end → error
parse_pat_range_to(form) = parse_pat_range_end                                                // `...X` → error, rewritten to `..=`
is_pat_range_end_start = 'const' '{' | is_path_start | LITERAL | '-' | 'true' | 'false' | interpolated expr
                       | '.' (RECOVERY) | LIFETIME_IDENT (RECOVERY) | '(' (RECOVERY)
parse_pat_range_end = [RECOVERY '('] ( 'const' block (error) | '<' qpath | path → Expr(Path) | parse_literal_maybe_minus ) [RECOVERY ')']
```
**Edge cases**
- Accepted forms: `0..=5`, `0..5`, `0..`, `..=5`, `..5`, `-5..=-1`, `'a'..='z'`, `1.0..2.0`, `A..=B`,
  `<T>::A..=<T>::B`, even `true..=false` (rejected later). verified.
- Half-open ranges end where no range end can start: `[0..]`, `[0.., 1]`, `(0.., 1)`, `0.. | 5`, `0.. =>`,
  `let 0.. = x;`. Directly inside a slice (also as `[a @ 0..]`) they are gated after parsing:
  UNSTABLE(half_open_range_patterns_in_slices) (rustc_ast_passes/src/feature_gate.rs:321); exclusive ranges
  in slices are stable (`[0..5]`). tests/ui/half-open-range-patterns/; verified.
- `box 0..5` reports both the removed-`box` error and the ambiguous-range error (operand parsed with
  `allow_range = false`). verified.
- `0...5` is accepted by the parser in every edition (the 2021+ hard error and the 2015/2018 lint come
  later); `...5` → "range-to patterns with `...` are not allowed"; `0..=` / `0...` (no end) → "inclusive range
  with no end". DIFF: ra accepts the end-less forms. tests/ui/parser/pat-ranges-*.rs; verified.
- RECOVERY: `0..=> {}` (`..=` glued to `>`), `0..==5`, `(0)..=5`, `0..=(5)`, `0..=1 + 2`, `'a'..='z` (lifetime
  as char).

#### `parse_pat_struct` / `parse_pat_fields` / `parse_pat_field` — pat.rs:1564 / 1660 / 1891 → `PatKind::Struct(qself, path, fields, PatFieldsRest::{Rest, None, Recovered})`
```
parse_pat_struct = '{' parse_pat_fields '}'
parse_pat_fields = ( OuterAttr* parse_pat_field ',' )* ( OuterAttr* parse_pat_field | '..' )?   // '..' last, no ',' after it
parse_pat_field  = (IDENT | INT_NUMBER) ':' parse_pat_allow_top_guard                           // is_shorthand = false
                 | [RECOVERY 'box'] 'mut'? parse_byref IDENT                                    // shorthand
```
**Edge cases**
- `S { a, b: c, ref d, mut e, ref mut g, 0: h, .. }` is fine; `S { 0 }` → error (no numeric shorthand).
- Field patterns allow `|` and guards: `S { a: A | B }`, `S { a: | A | B }`, `S { a: b if b > 0 }` (UNSTABLE).
- `..` placement: `S { .., a }` and `S { a, .., }` → error. DIFF: ra accepts both. verified.
- Shorthand modifier order is `mut` then `ref`: `S { mut ref a }` UNSTABLE(mut_ref) (DIFF: ra rejects);
  `S { ref a: b }` RECOVERY (modifiers belong after `:`); `S { a @ b }` → error; `S { a, ... }` / `S { a, _ }`
  RECOVERY; `S { box a }` RECOVERY → `Deref`. verified.

#### `parse_pat_tuple_struct` — pat.rs:1582 → `PatKind::TupleStruct(qself, path, pats)`
```
parse_pat_tuple_struct = '(' ( parse_pat_allow_top_guard (',' parse_pat_allow_top_guard)* ','? )? ')'
```
**Edge cases**: `S(a, ..)`, `S(A | B)`, `a::b::S(a)`, `S::<T>(a)`; qualified paths UNSTABLE(more_qualified_paths).

#### `parse_pat_box` — pat.rs:1621 (RECOVERY)
`box p` → error "`box` patterns have been removed (feature `box_patterns`)" and `PatKind::Deref(p)` (operand
parsed with `allow_range = false`); `box` directly before `=` `:` `,` `;` `@` `{` `}` `)` → error, binding named
`box`. There is no `PatKind::Box` any more. DIFF: ra still accepts box patterns (`let box a = x;`,
`S { box a }`). tests/ui/parser/removed-syntax/removed-syntax-box-patterns.rs; verified.

---

### 18. Deviations from the Reference grammar

Where the implementation is looser or stricter than the Reference grammar blocks (`reference-grammar.txt`):

- `ExpressionWithBlock` (Reference: Block, ConstBlock, UnsafeBlock, Loop, If, Match) — rustc's block-like set
  (`expr_is_complete`) additionally contains `TryBlock` and *postfix* `match`, and for statements (only) braced
  macro calls; `async`/`gen` blocks are excluded in both. The Reference's `MatchArms` rule therefore matches
  rustc except for `_ => m!{} …` (rustc requires a comma unless `}` follows).
- `ExpressionStatement` vs. `parse_full_stmt`: the Reference does not say which tokens may follow a block-like
  statement; rustc ends the statement before `+ - * & && | || < << == != .. ..=` and RECOVERY-continues before
  `= op= as ^ / >= > <= % >>` (§16). `.`/`?` always continue (`match x {}.foo();`).
- Range/comparison "require parentheses": rustc enforces it with an explicit chained-comparison check and the
  range loop `break`; the latter makes `a = b..c = d` parse as `(a = b..c) = d` instead of being rejected.
- Prefix ranges absorb operators to their right (`a + ..b + c` = `a + (..(b + c))`) — the Reference table
  does not cover operands that start with `..`.
- `LetStatement` uses `PatternNoTopAlt`: rustc parses `Pattern` (incl. a leading `|`) and reports top-level
  alternatives as errors; `let … else`: the "not a LazyBooleanExpression" rule is waived for a single
  token-tree initializer (`(a && b)`).
- `Conditions`/`LetChain` (`ExcludedConditions`: struct, lazy boolean, ranges, assignment) are implemented by
  parsing a general expression with NO_STRUCT_LITERAL|ALLOW_LET and running `CondChecker`; NO_STRUCT_LITERAL
  additionally leaks into closure bodies and macro-call statements (§2), and `break` loses its `{…}` operand.
  Let chains are edition 2024 only in `if`/`while`, all editions in match guards.
- `ClosureExpression` (Reference: `async`? `move`?) — rustc also parses `for<…>`, `const`, `static`, `gen`,
  `async gen`, `use` (unstable), and requires the fixed order `for const static async gen move`.
- `FieldExpression`/`TupleIndexingExpression`: rustc's parser accepts any integer/float spelling as a tuple
  index (`x.0x1`, `x.1_0`, `x.0e1`) and the path keywords `self`/`Self`/`super`/`crate` as field names.
- `RangeFromPattern` "cannot be used as a top-level pattern in slice patterns": parsed by rustc, gated later
  (`half_open_range_patterns_in_slices`). `ObsoleteRangePattern` (`a...b`) is parsed in every edition; the
  edition rule is applied after parsing. `ReferencePattern`'s `PatternWithoutModernRange` is enforced as an
  error after parsing (`&0..=5`), with `&a...b` exempt.
- Patterns rustc parses that the Reference lacks: never `!`, guard `(p if c)`, `k#deref(p)`, `mut ref x`,
  `ref pin mut x`, `&pin mut p`, qualified-path struct/tuple-struct patterns (unstable); `box p` and `const {}`
  patterns are parsed only to be rejected.
- Expressions rustc parses that the Reference lacks: `x.use`, `x.match {}`, `x.yield`, `move(e)`, `do yeet`,
  `become`, `yield`, `try {}`, `try bikeshed T {}`, `gen {}`, `async gen {}`, `&pin mut e`, `k#offset_of(…)`,
  `k#type_ascribe(…)`, `k#wrap_binder(…)`, `k#unwrap_binder(…)`, `super let`, `S { .. }` without base.

---

### 19. DIFF summary (rustc vs rust-analyzer)

All rows verified with both oracles (snippets inside `fn f() { … }`, edition 2024 unless noted).

| input | rustc | rust-analyzer |
|---|---|---|
| `a == b == c;`, `a < b > c;` | error (chained comparison) | ok |
| `a..b = c;`, `a..b..c;` | error | ok: `(a..b) = c`, `(a..b)..c` |
| `a = b..c = d;` | `(a = b..c) = d` | `a = ((b..c) = d)` |
| `..x = y;`, `let y = .. + 1;` | error | ok |
| `x..{} - 1;`, `x..{}(1);` (statement start) | error (STMT_EXPR leak) | ok |
| `a<-b;` | RECOVERY `a < b` + error | `a < -b`, ok |
| `Vec::<u8>==x;`, `x as Vec<u8>>> y;` | error (no re-gluing) | ok |
| `&raw x;` | error | ok |
| `#[a] ..x` | error | ok |
| `x.0e1;`, `x.0.1e1;`, `x.0x1;`, `x.1_0;` | ok (parser) | error |
| `x.foo<T>();`, `Vec<u8>::new();` | error (chained comparison) | ok |
| `x.foo::(u8)();` | ok | error |
| `return.foo();` | ok | error |
| `return become f();` | error | ok |
| `x.use;`, `x.match {};`, `x.yield;`, `move(x);`, `use \|\| 1;`, `async use {}` | ok (UNSTABLE) | error |
| `&pin mut x;`, `let &pin mut a`, `ref pin mut a`, `mut ref a`, `S { mut ref a }` | ok (UNSTABLE) | error |
| `for await x in y {}`, `for x if c in y {}` | ok (UNSTABLE) | error |
| `for <T as Tr>::C in x {}` | ok | error |
| `const async \|\| 1` | error | ok |
| `const \|\| 1;` at statement start | ok | error |
| `static async \|\| 1;` at statement start | error (static item) | ok |
| `if \|\| S { a: 1 } {}`, `match \|\| S { a: 1 } {}` | error | ok |
| `if { m!() + S { a: 1 }.b } {}` | error | ok |
| `if (let x = y) {}` | error | ok |
| `if let A = a && b {}` (edition 2021) | error (let chain) | ok |
| `let x = a && b else { return };` | error | ok |
| `let x else { return };` | error | ok |
| `let A \| B = x;`, `let \| a = x;`, `fn g(A \| B: u8) {}` | error | ok |
| `S { 0 }` (expression) | error | ok |
| `let c = { #![a] 1 };`, `\|\| -> u8 { #![a] 1 }` | ok | error |
| `'fn: loop {}` | error | ok |
| `<T>::m!();`, pattern `<T>::m!()` | error | ok |
| `builtin # offset_of(S, a)` | error (syntax removed) | ok |
| `k#type_ascribe(x, u8)`, `k#wrap_binder(x)` | ok (UNSTABLE) | error |
| `match x { A => async {} B => {} }`, `… A => m!{} B => {} …` | error (comma required) | ok |
| `match x { _ => m!{} (1), }` | ok (`Call`) | error |
| `async {} - 1;` | one `Binary` | two statements |
| `async {} let x = 1;` | error | ok |
| `match x { A => 1, B }`, `match x { ! }`, `let ! = x;` | ok (UNSTABLE never_patterns) | error |
| `match x { (a if a > 0) => {} }`, `let (x if c) = y;` | ok (UNSTABLE guard_patterns) | error |
| `let box a = x;`, `let S { box a } = x;` | RECOVERY error (removed) | ok |
| `&0..=5 =>` | error (ambiguous range) | ok |
| `0..= =>`, `0... =>` | error (no end) | ok |
| `const { 1 } =>`, `0..=const { 5 } =>` | error | ok |
| `(0)..=5 =>`, `0..=(5) =>` | RECOVERY error | ok |
| `S { .., a }`, `S { a, .., }` (patterns) | error | ok |

## Appendix C. Grammar implemented by rust-analyzer

Snapshot: rust-analyzer `37721d14` (2026-11-22), crate `parser` (`crates/parser/src/`). Every comparison with rustc
refers to `bdf712ee8`. One production per parsing function, named like the function; file paths are relative to
`crates/parser/src/grammar/` unless stated otherwise.

**Notation** (the notation of the main part, plus):

- `@kw`: a contextual keyword, i.e. an `IDENT` whose text is `kw`. When the parser accepts it, it re-tags it (`bump_remap`)
  and it appears in the tree as `KW_KW` (e.g. `@union` becomes `UNION_KW`). Otherwise it stays `IDENT`.
- `'>>'`, `'::'`, `'..='`, …: composite punctuation. The lexer never produces these tokens. The parser recognizes joint
  runs of single-character tokens (§R.2.3) and emits one composite token (`SHR`, `COLON2`, `DOT2EQ`, …).
- `&X` / `!X`: positive/negative lookahead (not consumed). `nth(k)` counts *raw* single-character tokens.
- `→ KIND`: the node kind that the production completes. `(no node)`: the production only forwards children to its caller.
- Evidence: `t:name` is an RA inline test (`// test name` in the grammar sources, expected trees in
  `test_data/parser/inline/ok`), and `t!:name` is a `// test_err` test. `ok/NNNN` and `err/NNNN` are standalone tests in
  `test_data/parser/{ok,err}/`. `v:RA` means verified with ra-dump. `v:RA+RC` means verified with ra-dump and rustc-dump.
- Markers: **RECOVERY** (accepted only on an error path, not part of the language), **UNSTABLE** (gated syntax that
  the parser accepts), **DIFF** (RA and rustc disagree, both verified), **VAL** (the RA parser accepts, but
  `crates/syntax/src/validation.rs` reports an error; ra-dump runs `SourceFile::parse`, which reports lexer, parser and
  validation errors together, §R.13.4), **LEX** (the error comes from `LexedStr`).

### Contents

- R.1 Entry points: `source_file`, `TopEntryPoint`, `PrefixEntryPoint` (macro fragments), `Reparser`
- R.2 Token layer: lexer, parser input and jointness, composite punctuation, contextual keywords, `split_float`, builtin
  syntax, editions
- R.3 Shared productions (`grammar.rs`): visibility, names, ABI, return types, `delimited`, `BlockLike`
- R.4 Attributes and meta (`attributes.rs`)
- R.5 Items (`items.rs`, `items/{adt,consts,traits,use_item}.rs`)
- R.6 Paths (`paths.rs`)
- R.7 Generic parameters, bounds, where clauses (`generic_params.rs`)
- R.8 Generic arguments (`generic_args.rs`)
- R.9 Types (`types.rs`)
- R.10 Parameter lists (`params.rs`)
- R.11 Patterns (`patterns.rs`)
- R.12 Statements and expressions (`expressions.rs`, `expressions/atom.rs`)
- R.13 Error recovery and validation
- R.14 Index of RA/rustc differences

---

### R.1 Entry points

#### `source_file`: `grammar.rs` (`entry::top`) → SOURCE_FILE

```
source_file = SHEBANG? FRONTMATTER? mod_contents(stop_on_r_curly = false)
mod_contents = inner_attrs ( item_or_macro )*          // until EOF (or '}' when stop_on_r_curly)
```

**Edge cases**

- `SHEBANG` and `FRONTMATTER` are single opaque tokens produced by `LexedStr` (§R.2.1). The parser only eats them, and only
  at offset 0: a `---` fence later in the file is just a sequence of `-` errors (both parsers) (t:frontmatter; v:RA+RC).
- `#![allow(x)]` and `#!   [allow(x)]` on line 1 are inner attributes, not shebangs (`rustc_lexer::strip_shebang`) (v:RA+RC).
- Inner attributes are accepted only before the first item. `//! doc` after an outer doc comment or an item is an error
  (both) (v:RA+RC).
- A stray `}` at file level becomes `ERROR "unmatched }"` and parsing continues (RECOVERY, err/0007).

#### `TopEntryPoint`: `lib.rs`, `grammar.rs` (`entry::top`)

```
TopEntryPoint::SourceFile = source_file
TopEntryPoint::MacroStmts = ( stmt(Semicolon::Optional) )* EOF        → MACRO_STMTS
TopEntryPoint::MacroItems = mod_contents(false)                       → MACRO_ITEMS
TopEntryPoint::Pattern    = pattern  rest_as_error                    (no node)
TopEntryPoint::Type       = type_    rest_as_error
TopEntryPoint::Expr       = expr     rest_as_error
TopEntryPoint::MetaItem   = meta     rest_as_error
rest_as_error = ε | ANY+  → ERROR      // leftover tokens are bumped into one ERROR node, no message
```

**Edge cases**

- These are the parsers for macro *expansions*. `hir-expand::ExpandTo::from_call_site` picks the entry from the call
  site: a MACRO_EXPR whose parent is EXPR_STMT/STMT_LIST/MACRO_STMTS uses MacroStmts, SOURCE_FILE/ITEM_LIST/MACRO_ITEMS use
  MacroItems, MACRO_PAT uses Pattern, MACRO_TYPE uses Type, any other expression parent uses Expr, and anything else
  falls back to Items.
- In `MacroStmts`, `Semicolon::Optional` makes `;` optional after *every* expression statement (`a b` gives two
  statements). The last expression before EOF becomes a bare tail expression, not an EXPR_STMT (from the code of `stmt`).
- The trailing ERROR in Pattern/Type/Expr/MetaItem carries no error message. Callers detect it from the tree.

#### `PrefixEntryPoint`: `lib.rs`, `grammar.rs` (`entry::prefix`)

```
Vis      = opt_visibility(in_tuple_field = false)     // may consume nothing
Block    = block_expr                                 // must start with '{'
Stmt     = stmt(Semicolon::Forbidden)
Pat      = pattern_single                             // no top-level '|'
PatTop   = pattern                                    // top-level or-pattern, leading '|'
Ty       = type_
Expr     = expr
Path     = type_path                                  // Mode::Type: `Vec<u8>` without turbofish
Item     = item_or_macro(stop_on_r_curly = true, is_in_extern = true)
MetaItem = meta
```

**Edge cases**

- MBE fragments (`mbe/src/expander/matcher.rs`): `vis`→Vis, `block`→Block, `stmt`→Stmt, `pat`→PatTop,
  `pat_param`→Pat, `ty`→Ty, `expr`/`expr_2021`→Expr, `path`→Path, `item`→Item, `meta`→MetaItem. `ident`, `tt`,
  `lifetime` and `literal` are matched without the parser. Before calling Expr, the matcher rejects a leading `let` (and,
  for `expr_2021`, a leading `_` or `const`).
- The API cannot roll back: a prefix parse commits to the fragment kind.
- `Stmt` uses `Semicolon::Forbidden`: `let x = 1` and expression statements end without `;`, and a leading `;` is consumed
  as an empty statement. Items still eat their own `;` (`struct S;`).
- `Item` passes `is_in_extern = true`, so `safe fn f();` is accepted in an `item` fragment.

#### `reparser`: `grammar.rs` (incremental reparsing, `Reparser::for_node`)

```
BLOCK_EXPR→block_expr  RECORD_FIELD_LIST→record_field_list  RECORD_EXPR_FIELD_LIST→record_expr_field_list
VARIANT_LIST→variant_list  MATCH_ARM_LIST→match_arm_list  USE_TREE_LIST→use_tree_list
EXTERN_ITEM_LIST→extern_item_list  TOKEN_TREE (first child '{')→token_tree
ASSOC_ITEM_LIST (parent IMPL|TRAIT)→assoc_item_list  ITEM_LIST→item_list
```

**Edge cases**

- Each of these functions starts at `{` and stops at the matching `}`, with no outer context. Restrictions are reset
  inside braces, and `is_in_extern` is fixed per list kind: `true` for ITEM_LIST and EXTERN_ITEM_LIST, `false` for
  ASSOC_ITEM_LIST.

---

### R.2 Token layer

#### R.2.1 `LexedStr::new`: `lexed_str.rs` (lexer)

```
token = WHITESPACE | COMMENT | OUTER_DOC_COMMENT | INNER_DOC_COMMENT
      | IDENT | UNDERSCORE | <strict keyword> | LIFETIME_IDENT
      | INT_NUMBER | FLOAT_NUMBER | CHAR | BYTE | STRING | BYTE_STRING | C_STRING
      | ';' | ',' | '.' | '(' | ')' | '{' | '}' | '[' | ']' | '@' | '#' | '~' | '?' | ':' | '$'
      | '=' | '!' | '<' | '>' | '-' | '&' | '|' | '+' | '*' | '/' | '^' | '%'
      | ERROR | SHEBANG | FRONTMATTER
```

`rustc_lexer` (as `ra_ap_rustc_lexer`) is restarted for every token so that `GuardedStrPrefix` can be split. The lexer
emits only single-character punctuation. Keywords are classified by `SyntaxKind::from_keyword(text, edition)`:

- strict in all editions: `Self abstract as become box break const continue crate do else enum extern false final fn
  for if impl in let loop macro match mod move mut override priv pub ref return self static struct super trait true
  type typeof unsafe unsized use virtual where while yield`
- strict from 2018: `async await dyn try`. Strict from 2024: `gen`.
- contextual (always lexed as `IDENT`): `asm att_syntax auto bikeshed builtin cfg cfg_attr clobber_abi default deref
  dyn`(2015 only) `format_args global_asm include_bytes inlateout inout is label lateout macro_rules may_unwind naked_asm
  nomem noreturn nostack null offset_of options out pattern_type preserves_flags pure raw readonly safe sym union yeet`

**Edge cases**

- Only `WHITESPACE` and `COMMENT` are trivia. `///`, `/**` (OUTER_DOC_COMMENT) and `//!`, `/*!` (INNER_DOC_COMMENT) are
  real parser tokens that `attr` turns into DOC_COMMENT nodes. A doc comment where no attribute can stand is a parse
  error, e.g. `let x = 1; /// d` at the end of a block (both reject, rustc with E0585) (v:RA+RC). `////` and `/***` are
  plain comments.
- `_` gives UNDERSCORE. `r#ident` gives IDENT for any text: **DIFF** `r#self`, `r#crate` are accepted, while rustc says
  "`self` cannot be a raw identifier" (v:RA+RC).
- Forced keywords `k#x`: before 2021 the token is split into `k` IDENT and the rest is re-lexed (`k` `#` `asm`). From 2021,
  `k#_` gives UNDERSCORE, `k#kw` gives that keyword's kind for *any* keyword (strict, edition-gated or contextual, via
  `from_any_keyword`), and anything else gives `ERROR` with "invalid forced keyword". **DIFF**: rustc lexes every `k#ident`
  as an identifier of ForcedKeyword flavour (`k#foo` is fine inside a macro) (v:RA+RC, `rustc-dump tokens`). UNSTABLE
  `forced_keywords` in rustc.
- Guarded strings (`#"…"#`, `##"…"##`): before 2024 the leading `#` is split off as POUND and the string is lexed
  normally. In 2024 the prefix becomes `ERROR "Invalid string literal (reserved syntax)"` and the rest of the line
  degrades. Both parsers agree (v:RA+RC).
- Unknown literal prefixes (`foo"x"`, `foo#x`) give IDENT plus the LEX error "unknown literal prefix" (the text `builtin` is
  exempt, so `builtin#x` lexes as `builtin` `#` `x`). **DIFF**: the error is raised in every edition, while rustc rejects
  only in 2021+ (v:RA+RC, `m!(foo"bar")` in 2015).
- **DIFF**: C strings `c"…"`/`cr"…"` are C_STRING in every edition. rustc 2015/2018 splits them into `c` + string, so
  `let _ = c"x";` is a rustc error there (v:RA+RC).
- **DIFF**: raw lifetimes `'r#a` are LIFETIME_IDENT in every edition (rustc: 2021+ only) (v:RA+RC). `'1a` gives LEX
  "Lifetime name contains invalid characters".
- **DIFF**: unknown characters give an `ERROR` token *without* a message, so `m!(€ \)` produces no error at all. rustc
  reports "unknown start of token" (v:RA+RC). Invalid identifier characters (`🦀`) give IDENT plus a LEX error (rustc
  defers that diagnostic past parsing) (v:RA+RC).
- Literal suffixes are part of the literal token (`1foo`, `"x"suffix`). Malformed numbers (`1e`, `0x`) and char/string
  escape errors are LEX errors, and the parser still sees INT/FLOAT/CHAR/STRING (v:RA+RC).
- Shebang/frontmatter: if `frontmatter::ScriptSource::parse(text)` succeeds, the lexer emits SHEBANG (the `#!` line)
  and then a single FRONTMATTER token spanning from after the shebang to the content start (blank lines, `---info` fence,
  body, closing fence). Otherwise it falls back to `rustc_lexer::strip_shebang`.

#### R.2.2 Parser input: `LexedStr::to_input` (`shortcuts.rs`), `Input` (`input.rs`)

```
Input = ( kind, contextual_kind, edition, joint_bit )*      // trivia removed
contextual_kind(IDENT) = from_contextual_keyword(text, edition) | IDENT ;  contextual_kind(other) = EOF
```

**Edge cases**

- `joint_bit(i)` means that token i+1 follows token i with no trivia in between. The bit is recorded only when token i+1
  is not an IDENT, and an IDENT may inherit a spurious bit from the token before it. Both quirks are harmless because
  composites consist of punctuation only.
- For FLOAT_NUMBER the bit has another meaning: it is set iff the literal does *not* end in `.` (it has a fractional part
  or an exponent), independently of the next token. `split_float` relies on this (§R.2.5).
- A comment between two punctuation characters breaks jointness: `a >/**/> b` is `a > > b`, an error in both parsers
  (v:RA+RC).
- The edition is stored per token, so mixed-edition token streams from macro expansion are parsed correctly
  (`p.current_edition()` is used for 2015 `dyn`).
- Contextual keywords are matched on the raw token text, so raw identifiers never act as contextual keywords:
  `r#union U {}` and `r#macro_rules! m {}` are not items, and `&r#raw const x` is not a raw borrow (both parsers agree)
  (v:RA+RC).

#### R.2.3 Composite punctuation: `parser.rs` (`nth_at`, `at_composite2`, `at_composite3`, `eat`, `bump`)

```
'-=' '->' '::' '!=' '..' '*=' '/=' '&&' '&=' '%=' '^=' '+=' '<<' '<=' '==' '=>' '>=' '>>' '|=' '||'   = c1 c2, joint(c1)
'...' '..=' '<<=' '>>='                                                                          = c1 c2 c3, joint(c1), joint(c2)
```

`p.at(T![::])` is true iff the current raw token is `:`, the next one is `:` and the first is joint. `eat` then consumes 2
or 3 raw tokens and emits one token of the composite kind. `p.at(T![>])`, `T![<]`, `T![|]`, `T![&]`, `T![.]`, `T![=]`,
`T![:]`, `T![-]` and `T![!]` look only at the current raw token, so a single-character check succeeds on the first
character of a composite. *Every gluing decision is local to the call site*, and the parser never splits a token
because tokens are never glued in the first place.

**Edge cases**

- Generics consume single `<` and `>` (`delimited(…, T![<], T![>], …)`). `Vec<Vec<u8>>` closes two lists, and
  `let x: Vec<u8>= v;` / `let x: Vec<Vec<u8>>= v;` work without any splitting logic. `Vec<<T as Tr>::X>` opens a qualified
  path after the first `<` (v:RA+RC).
- The prefix `&` is always single: `&&x` is two nested REF_EXPR / REF_PAT / REF_TYPE nodes (v:RA+RC).
- Closure parameter lists consume single `|`: `|| x` gives PARAM_LIST(PIPE PIPE), never PIPE2 (t:lambda_expr). Or-patterns
  eat single `|`, so `A || B =>` is an error in both parsers (v:RA+RC).
- Type ascription eats a single `:`. `let ():::X = ();` is `:` + `::X` (ok/0055_dot_dot_dot). **DIFF**: rustc's lexer
  produces `::` `:` and rejects it (v:RA+RC).
- Binary operators need joint composites (`current_op`, §R.12): `a > > b` and `a ! = b` are not `>>`/`!=`. In
  `a ! = b`, `a !` even starts a macro call (both reject) (v:RA+RC). `x!=y` is NEQ, not a macro, because `path_expr`
  checks `!p.at(T![!=])`.
- **DIFF**: `a<-b` is `a < -b` in RA. rustc's lexer has an `<-` (LArrow) token and reports "unexpected token `<-`"
  (v:RA+RC).
- `x as usize < y`: the `<` opens generic arguments of `usize` (both reject). `x as usize <= y` works because
  `opt_path_type_args` refuses `<` followed by `=`. `x as usize << y` is rejected by both (v:RA+RC).
- `a | |b| b` is `a | (closure)`. Only a joint `||` is logical or (v:RA+RC).
- `a...b` in an expression gives `a..` followed by a stray `.`. rustc reports "unexpected token `...`" instead (both reject)
  (v:RA+RC).
- `a.. = b`: the range `a..` ends before a non-joint `=`, which is then stray (both reject) (v:RA+RC).

#### R.2.4 Contextual keywords (complete list with contexts)

API (`parser.rs`): `at_contextual_kw(kw)` / `nth_at_contextual_kw(n, kw)` / `nth_at_contextual_ts` test
`Input.contextual_kind` (derived from the IDENT text), `bump_remap(kw)` consumes the IDENT and emits it with kind `kw`,
`eat_contextual_kw(kw)` = test + `bump_remap`, and `bump_remap_any_ident` does the opposite (emits any keyword token as
IDENT). A contextual keyword is a keyword only where a production asks for it. Everywhere else it is an ordinary IDENT.

| keyword | recognized when (otherwise plain IDENT) | function |
|---|---|---|
| `union` | item position, `@union IDENT` | `opt_item_without_modifiers`→`adt::union` |
| `macro_rules` | item/statement position, `@macro_rules '!' IDENT` | `opt_item_without_modifiers`→`macro_rules` |
| `auto` | in the modifier sequence, immediately before `trait` | `opt_item` |
| `default` | last modifier, when followed by `fn`/`type`/`const`/`impl`, `unsafe (impl\|fn)`, `async fn`, `async unsafe fn` | `opt_item` |
| `safe` | modifier, only when `is_in_extern` (module item lists, extern blocks, MacroItems, Item fragment) | `opt_item` |
| `raw` | after prefix `&` if followed by `const`/`mut`, or by an IDENT (`&raw x`) | `lhs` |
| `dyn` | edition 2015 only: type position / generic argument, followed by IDENT `self super crate Self` LIFETIME `?` `for` `(` | `is_dyn_weak` |
| `yeet` | `do @yeet` | `atom_expr`→`yeet_expr` |
| `bikeshed` | `try @bikeshed Type {…}` | `try_block_expr` |
| `is` | inside `pattern_type(…)` | `pattern_type` |
| `cfg`, `cfg_attr` | first token of a meta when followed by `(` | `meta` |
| `builtin` | `@builtin '#' @kw` with `kw` in the builtin set of the position | `start_builtin_kw` |
| `offset_of format_args asm global_asm naked_asm include_bytes cfg` | expression builtins (after `builtin #`; `global_asm` also as an item) | `builtin_expr` |
| `deref`, `cfg` | pattern builtins | `builtin_pat` |
| `pattern_type` | type builtin | `pattern_type` |
| `clobber_abi options out lateout inout inlateout label sym` | asm operand position | `parse_asm_expr` |
| `pure nomem readonly preserves_flags noreturn nostack may_unwind att_syntax raw` | inside asm `options(…)` | `parse_options` |
| `null` | declared (NULL_KW) but never remapped by the parser | none |

**Edge cases**

- `union`: `union::foo()`, `union!()`, `let union = 1` keep IDENT. `union U {}` also works inside blocks (v:RA+RC).
- `macro_rules! {}`, `macro_rules! ();` and `let x = macro_rules!();` are MACRO_CALLs of a macro named `macro_rules`
  (t:macro_rules_as_macro_name).
- `auto unsafe trait` is rejected (only `unsafe auto trait`), like rustc (v:RA+RC). **DIFF**: `const auto trait T {}` is
  parsed as `const auto` (a CONST item named `auto`) followed by an error, because `const IDENT` is tried before modifiers.
  rustc accepts it (v:RA+RC).
- `safe` is not a modifier inside impl/trait blocks (`item_or_macro(p, true, false)`). **DIFF**: `impl S { safe fn f() {} }`
  is a parse error in RA, while rustc's parser accepts it and rejects it later (v:RA+RC). In fn bodies `safe = true;` is an
  expression (t:safe_outside_of_extern).
- `&raw x` (no `const`/`mut`) re-tags `raw` and parses `x` with no error (RECOVERY without diagnostic). **DIFF**: rustc rejects
  it (v:RA+RC). `&raw;`, `&raw.0` and `&mut raw` keep `raw` as a path (t:ref_expr).
- Any keyword can be used as a name in asm operands and `format_args` named arguments, re-tagged to IDENT by
  `name_any_identifier` (`fn = const 0`, `type = 1`) (t:asm_keyword_name, t:format_args_named_arg_keyword).

#### R.2.5 `split_float`: `parser.rs`, used by `field_expr`

```
field_expr ::= expr '.' FLOAT_NUMBER      // e.g. x.0.1 lexes as  x  .  0.1
```

**Edge cases**

- A float with a fractional part (`0.1`, joint bit set) is reshaped into
  `FIELD_EXPR(FIELD_EXPR(x '.' NAME_REF(INT "0")) '.' NAME_REF(INT "1"))`. The parser emits a `FloatSplitHack` event and
  the tree builder splits the text (`shortcuts.rs` `do_float_split`) (t:field_expr; v:RA+RC).
- A float ending in `.` (`x.0. await`, `x.0. foo()`) gives FIELD_EXPR(x.0), after which parsing continues as if a `.`
  had just been consumed (`postfix_dot_expr::<FLOAT_RECOVERY = true>`): `.await`, method calls and further fields all work
  (t:await_expr, t:method_call_expr; v:RA+RC).
- A float without a `.` (`x.1e0`) gives an `ERROR` node "illegal float literal" (err/0054). **DIFF**: rustc's parser accepts the
  field name `1e0` (v:RA+RC).
- `x.0u8` and `x.0x1` parse as NAME_REF(INT). VAL: "Tuple (struct) field access is only allowed through decimal integers
  …". rustc rejects `x.0u8` while parsing ("suffixes on a tuple index are invalid") but accepts `x.0x1` (v:RA+RC).
- `1..2` is INT `..` INT, and `1.foo()`/`1. .max()` are LITERAL method calls: lexing decides, and both parsers share
  `rustc_lexer` (v:RA+RC).

#### R.2.6 Builtin syntax: `parser.rs` (`start_builtin_kw`, `eat_builtin_kw`, `at_builtin_ts`)

```
builtin_kw(kw) = kw                      // keyword token, produced only by `k#kw` (2021+)
               | @builtin '#' @kw        // legacy form, any edition
```

**Edge cases**

- Builtin sets by position: expressions `offset_of format_args asm global_asm naked_asm include_bytes cfg`
  (`atom::BUILTINS`); items `global_asm`; patterns `deref cfg`; types `pattern_type`.
- These forms are RA-internal (they come out of RA's own builtin-macro expanders). In source code, `asm!(…)`,
  `format_args!(…)` and `offset_of!(…)` are ordinary MACRO_CALLs with a TOKEN_TREE (v:RA+RC).
- **DIFF**: rustc no longer accepts `builtin # x` (v:RA+RC). Its forced-keyword builtins are `k#offset_of`, `k#type_ascribe`,
  `k#wrap_binder`, `k#unwrap_binder` (expressions), `k#field_of`, `k#pattern_type`, `k#view_type` (types) and `k#deref`
  (patterns), all UNSTABLE `internal_syntax`. RA lacks `type_ascribe`, `*_binder`, `field_of` and `view_type`. rustc lacks
  `k#asm`, `k#format_args`, `k#include_bytes` and `k#cfg` ("expected expression, found `k#asm`") (v:RA+RC).

#### R.2.7 Edition summary

| behaviour | 2015 | 2018 | 2021 | 2024 |
|---|---|---|---|---|
| `async await dyn try` | IDENT (`try!(x)` is a macro, t:try_macro_fallback; `async fn` → error) | keywords | keywords | keywords |
| `gen` | IDENT (`gen {…}` is a struct literal) | IDENT | IDENT (t!:gen_fn) | keyword: `gen {}`, `gen move {}`, `async gen …`, `gen fn` (t:gen_blocks) |
| `dyn` | contextual (`is_dyn_weak`, t:dyn_trait_type_weak) | keyword | keyword | keyword |
| `k#kw` | `k` `#` `kw` | `k` `#` `kw` | keyword token | keyword token |
| guarded string prefix `#"` | POUND + string | same | same | ERROR |
| let chains, raw lifetimes, C strings, reserved prefixes | edition-independent in RA (**DIFF**: rustc gates them by edition: `if let a = b && c {}` is a rustc error before 2024) | | | |

**Edge cases**

- In 2018+, `try!(x)` parses as a `try` block with a missing block followed by `!(x)`. rustc rejects it too, with "use of
  deprecated `try` macro" (v:RA+RC).
- **DIFF**: anonymous trait-method parameters (2015 `fn f(u8);`) are not supported. RA always parses a pattern and then
  requires `:`, while rustc accepts them in 2015 (v:RA+RC).

---

### R.3 Shared productions (`grammar.rs`)

#### `opt_visibility(in_tuple_field)` → VISIBILITY

```
opt_visibility(t) = 'pub' opt_visibility_inner(t)?
opt_visibility_inner(t) =                                                     → VISIBILITY_INNER
    '(' vis_path ')'         // &('(' ('crate'|'self'|'super'|IDENT|')') !':'), and not (t && nth(1) ∈ {IDENT, ')'})
  | '(' 'in' vis_path ')'
```

**Edge cases**

- Accepted forms: `pub(crate)`, `pub(self)`, `pub(super)`, `pub(in path)`, `pub(in crate)` (t:crate_visibility,
  t:crate_visibility_in). `vis_path` is a Mode::Vis path (no generic arguments).
- `pub(foo)` parses as VISIBILITY_INNER with path `foo`, and VAL reports "incorrect visibility restriction". rustc reports
  the same message as a parse error with recovery (v:RA+RC).
- `pub(crate::a) struct S;`: the `!':'` lookahead (raw `:` of `::`) rejects the group, so `(` is left over and errors follow
  (both reject) (v:RA+RC). `pub()` is accepted as RECOVERY with a missing path (t!:crate_visibility_empty_recover).
- Tuple fields (`t = true`): `struct S(pub (u8))` and `struct S(pub ())` keep the parenthesis as a type, while
  `pub (crate) u8`, `pub (self) u8` and `pub (in a) u8` are visibilities. `pub (crate::X)` and `pub (super::A,)` are
  types because of `!':'`. rustc's `FollowedByType::Yes` logic agrees on all of these (t:pub_tuple_field,
  t:pub_parens_typepath; v:RA+RC).
- The 2018-era `crate` visibility (`crate struct S;`) is not supported: `crate` starts a path, which gives
  `ERROR "expected an item"` (both reject) (v:RA+RC).
- Callers: `opt_item` (all items, including assoc items), `record_field`, `tuple_field_list`, and the Vis fragment.
  **DIFF**: `variant` does not call it, so `enum E { pub A }` is a RA parse error, while rustc's parser accepts it
  (v:RA+RC).
- `opt_visibility_inner` is reused for `impl(…)` and `mut(…)` restrictions (§R.5, §R.5.1).

#### `opt_rename` → RENAME, `abi` → ABI

```
opt_rename = 'as' (name | '_')
abi        = 'extern' STRING?          // STRING includes raw strings
```

**Edge cases**

- Used by `extern_crate` and `use_tree`: `extern crate foo as _;`, `use Trait as _;` (t:use_tree_alias,
  t:extern_crate_rename).
- `extern r"C" {}` is accepted (raw string ABI). `extern 1 fn f()` and `extern "C" "D" fn f()` are rejected by both
  (v:RA+RC).

#### `opt_ret_type` → RET_TYPE, `opt_no_arrow_ret_type` → RET_TYPE

```
opt_ret_type          = '->' type_no_bounds
opt_no_arrow_ret_type = &(IDENT|'self'|'super'|'crate'|'Self') type_no_bounds      // RECOVERY
```

**Edge cases**

- The return type uses `type_no_bounds`. **DIFF**: `fn f() -> A + B {}` is a RA error, while rustc accepts the bare trait
  object (v:RA+RC). `-> impl A + B` and `-> dyn A + B` are fine because `impl`/`dyn` always consume a full bound list.
- `fn foo() usize {}` and `fn bar() super::Foo {}` produce RET_TYPE without `->` (RECOVERY, "missing thin-arrow")
  (t!:function_ret_type_missing_arrow).

#### Name productions

```
name_r(rec)                = IDENT                                   → NAME
name                       = name_r(∅)
name_any_identifier        = IDENT | <any keyword>                   → NAME   // keyword re-tagged IDENT
name_ref_or_self           = IDENT | 'self'                          → NAME_REF
name_ref_or_upper_self     = IDENT | 'Self'                          → NAME_REF
name_ref_mod_path          = IDENT | 'self' | 'super' | 'crate' | 'Self'   → NAME_REF
name_ref_mod_path_or_index = name_ref_mod_path | INT_NUMBER          → NAME_REF
name_ref_or_index          = IDENT | INT_NUMBER                      → NAME_REF
lifetime                   = LIFETIME_IDENT                          → LIFETIME
```

**Edge cases**

- NAME is never `_` or a keyword. Callers handle `_` themselves (`const _`, variant `_`, rename `_`), and `self` in
  SELF_PARAM is wrapped by `self_as_name`. Contextual keywords and raw identifiers are IDENT, so they are valid names
  (`let union`, `fn default()`, `let r#fn`) (v:RA+RC).
- Strict keywords are not names: `let await = 1;` (2018+) gives "expected pattern" (both reject) (v:RA+RC).
- `name_r` with a recovery set stops before tokens of that set (and before `{`/`}`), so `fn () {}` keeps the parameter list
  (t!:function_missing_name).

#### `delimited(bra, ket, delim, first, item)` (no node)

```
delimited = bra ( delim⟨ERROR⟩ | item ( delim | &first ⟨error "expected delim"⟩ ) )* ket
```

**Edge cases**

- Shared by tuple fields, use-tree lists, argument lists, generic parameter/argument lists, `use<…>`, cfg composites and
  parenthesized argument lists. A trailing delimiter is allowed.
- A doubled delimiter (`(a, , b)`, `T::<0, ,T>`) wraps the extra delimiter in an ERROR node and continues (RECOVERY,
  t!:arg_list_recovery, t!:generic_arg_list_recover).
- A missing delimiter between two items that both start with a `first` token gives an error but the list continues
  (RECOVERY).

#### `BlockLike`, `error_block`, `error_let_stmt`

```
BlockLike::Block  ⇔ the expression is BLOCK_EXPR | IF_EXPR | WHILE_EXPR | FOR_EXPR | LOOP_EXPR | MATCH_EXPR
                    or a macro call with '{…}' (macro_call_after_excl)
error_block    = '{' expr_block_contents '}'      → ERROR    // a '{' where an item/field/variant/arm is expected
error_let_stmt = let_stmt                         → ERROR    // `let` at item level (t!:top_level_let)
```

**Edge cases**

- BLOCK_EXPR covers every block flavour: plain, labeled, `unsafe`, `const`, `async`, `gen`, `async gen`, `try`. All of
  them are block-like for statement purposes (see §R.12.1, where this is a **DIFF** for async/gen blocks).
- `error_block` and `error_let_stmt` are RECOVERY only.

---

### R.4 Attributes and meta (`attributes.rs`)

#### `inner_attrs`, `outer_attrs`, `attr` → ATTR | DOC_COMMENT

```
inner_attrs = ( INNER_DOC_COMMENT → DOC_COMMENT | '#' '!' '[' meta ']' → ATTR )*
outer_attrs = ( OUTER_DOC_COMMENT → DOC_COMMENT | '#' '[' meta ']'     → ATTR )*
```

**Edge cases**

- `inner_attrs` is called by `mod_contents` (source file, `mod {}`, extern blocks, MacroItems), `assoc_item_list`
  (t:assoc_item_list_inner_attrs), `expr_block_contents` (every `{…}` block) and `match_arm_list`
  (t:match_arms_inner_attribute). Anywhere else an inner attribute is a parse error, e.g. `struct S { #![a] x: u8 }` or
  `let x = #![a] 1;` (both reject) (v:RA+RC).
- `outer_attrs` is called before items, statements, expressions (§R.12.6), enum variants, record/tuple fields, generic
  parameters, fn/closure parameters (including `self`, t:self_param_outer_attr), match arms, record expression fields,
  record pattern fields and asm operands (t:asm_piece_attr).
- `#`, `!` and `[` need not be joint: `# ! [a]` is an inner attribute (both accept) (v:RA+RC).
- VAL: inner attributes in a BLOCK_EXPR whose parent is not FN/EXPR_STMT/STMT_LIST/MACRO_STMTS/LOOP/WHILE/FOR/TUPLE/
  ARRAY/ARG_LIST are reported ("A block in this position cannot accept inner attributes"), e.g.
  `let _ = { #![a] 1 };`. **DIFF**: rustc accepts this (v:RA+RC).
- A trailing attribute with nothing to attach to (`fn f() { #[a] }`) is an error (both reject; t!:attr_end_of_stmt_list).

#### `meta` → UNSAFE_META | CFG_ATTR_META | CFG_META | KEY_VALUE_META | TOKEN_TREE_META | PATH_META

```
meta = 'unsafe' '(' meta ')'                                              → UNSAFE_META
     | @cfg_attr '(' cfg_predicate ',' ( meta (',' meta)* ','? )? ')'     → CFG_ATTR_META   // &(@cfg_attr '(')
     | @cfg '(' cfg_predicate ','? ')'                                    → CFG_META        // &(@cfg '(')
     | attr_path '=' expr                                                 → KEY_VALUE_META  // '=' not part of '==' or '=>'
     | attr_path token_tree                                               → TOKEN_TREE_META
     | attr_path                                                          → PATH_META
cfg_predicate = ('true' | 'false')                                        → CFG_ATOM
              | IDENT '=' STRING                                          → CFG_ATOM
              | IDENT '(' ( cfg_predicate (',' cfg_predicate)* ','? )? ')' → CFG_COMPOSITE
              | IDENT                                                     → CFG_ATOM
```

**Edge cases**

- `cfg` and `cfg_attr` get structured parsing only when followed by `(`. `#[cfg = "x"]`, `#[cfg]` and `#[cfg_attr]` are
  plain KEY_VALUE_META/PATH_META (v:RA+RC).
- **DIFF**: because predicates are parsed structurally, `#[cfg(a::b)]`, `#[cfg(feature = 1)]`, `#[cfg()]`, `#[cfg(a, b)]`,
  `#[cfg(crate)]` and `#[cfg_attr(x)]` are RA parse errors. rustc's parser accepts any delimited token tree there and
  checks cfg syntax later (v:RA+RC). `cfg(key = ident)` is RECOVERY ("expected a string literal",
  t!:key_ident_cfg_predicate).
- Valid forms: `cfg(true)`/`cfg(false)` (t:cfg_true_false_pred), `cfg(x,)` (t:cfg_meta), `cfg(key = "v")`
  (t:cfg_key_value_pred), `cfg(any(a, all(b = "c", d)))` (t:cfg_composite_pred),
  `cfg_attr(pred, unsafe(m), cfg_attr(p2, k = "v"))` (t:cfg_attr), and `cfg_attr(pred,)` with no attributes.
- `unsafe(meta)` nests any meta, including `unsafe(cfg(x))` (t:metas; v:RA+RC). `#![unsafe]` and `#![unsafe =]` are
  RECOVERY (t!:meta_recovery).
- KEY_VALUE_META takes a full `expr`: `#[doc = include_str!("x")]`, `#[a = 1 + 2]` and `#[b = -1]` all parse in both
  parsers (rustc restricts the value later) (v:RA+RC). `#[a == b]` is rejected by both (v:RA+RC).
- `attr_path` is a Mode::Attr path (segments IDENT/self/super/crate/Self, `::` prefix, no generic arguments):
  `#[::a]` and `#[crate::a]` are fine, `#[fn]` is rejected by both (v:RA+RC).

---

### R.5 Items (`items.rs`)

#### `item_or_macro(stop_on_r_curly, is_in_extern)` → item | MACRO_CALL | ERROR

```
item_or_macro = outer_attrs ( opt_item ';'⟨ERROR "expected item, found ;"⟩?
                            | use_path macro_call                    // &is_use_path_start, then '!'
                            | use_path ⟨ERROR "expected an item"⟩
                            | error_block | '}'⟨ERROR⟩ | error_let_stmt | ANY⟨ERROR⟩ )
macro_call = macro_call_after_excl ';'?        → MACRO_CALL     // ';' required unless the tree is '{…}'
```

**Edge cases**

- A macro call in item position is MACRO_CALL. The path must start with IDENT/`self`/`super`/`crate`/`::`, so
  `<T>::m!()` and `Self::m!()` are not item macro calls. `foo::bar!();` and `super::baz! {}` are fine (t:mod_contents).
- `m!();` and `m![];` need `;`, `m!{}` does not. `m!{};` leaves a stray `;` and gives "expected an item" (both reject)
  (v:RA+RC). `m!()` without `;` at the end of a file gives "expected SEMICOLON".
- A `;` right after a complete item at module level (`struct S {};`) gives ERROR "expected item, found `;`" (both reject).
  Inside blocks the extra `;` is an empty statement (t:nocontentexpr_after_item).
- A bare path (`foo`) gives ERROR "expected an item" without creating a MACRO_CALL node (t!:path_item_without_excl).
- `m! x {}` (old ident-macro syntax) is not supported (both reject) (v:RA+RC).

#### `opt_item(m, is_in_extern)` → FN | CONST | STATIC | TRAIT | IMPL | TYPE_ALIAS | EXTERN_BLOCK | (via `opt_item_without_modifiers`) | ERROR

```
opt_item = opt_visibility?
           ( opt_item_without_modifiers
           | impl_restriction? 'final'? const_mod? async_mod? gen_mod? unsafe_mod? safe_mod? abi? auto_mod? default_mod?
             ( fn_ | konst | static_ | trait_ | impl_ | type_alias | extern_item_list → EXTERN_BLOCK ) )
impl_restriction = 'impl' opt_visibility_inner        → IMPL_RESTRICTION
                   // &('impl' '(' ('crate'|'super'|'self') ')' | 'impl' '(' 'in')
const_mod   = 'const'     // &!('const' '{')
async_mod   = 'async'     // unless next is '{' | 'gen' | 'move' | '|', except `async gen fn`
gen_mod     = 'gen'       // &('gen' 'fn')
unsafe_mod  = 'unsafe'    // &!('unsafe' '{')
safe_mod    = @safe       // only if is_in_extern
auto_mod    = @auto       // &(@auto 'trait')
default_mod = @default ( &('fn'|'type'|'const'|'impl') | 'unsafe' &('impl'|'fn') | 'async' 'unsafe'? &'fn' )
item-dispatch: 'fn'→fn_; 'const' !'{' →konst; 'static' &(IDENT|'_'|'mut')→static_; 'trait'→trait_; 'impl'→impl_;
               'type' 'const'→konst; 'type'→type_alias; '{' (only after abi) → EXTERN_BLOCK;
               otherwise → ERROR "expected fn, trait or impl" (if modifiers) / "expected an item" (if only vis)
```

**Edge cases**

- `opt_item_without_modifiers` runs right after the visibility. Only if it fails are the modifiers collected, in the fixed
  order above. The modifiers are an unchecked *bag*: whatever modifiers were collected are accepted before any of the
  item keywords listed above. **DIFF** (RA looser): `async trait T {}`, `async impl S {}`, `extern "C" impl S {}`,
  `extern "C" trait T {}`, `unsafe extern "C" impl S {}`, `const extern "C" {}`, `async extern {}`,
  `safe extern "C" {}`, `safe trait T {}`, `unsafe type T = u8;`, `const type T = u8;`, `async const C: u8 = 1;`,
  `extern "C" static X: u8 = 1;`, `const static X: u8 = 1;` and `impl(crate) fn f() {}` all parse without any error
  (rustc rejects each) (v:RA+RC).
- Order matters and is RA-specific. Accepted: `const unsafe fn`, `const async unsafe extern "C" fn`, `async unsafe fn`,
  `const gen fn` (ok/0068_item_modifiers; v:RA+RC). Rejected by both: `unsafe const fn`, `async const fn`,
  `extern "C" unsafe fn`, `unsafe async fn`, `safe unsafe fn` (v:RA+RC). **DIFF**: `async gen unsafe fn` is rejected by
  RA (`async` is only eaten when it is not followed by `gen`, unless that `gen` is followed by `fn`) and accepted by rustc
  (v:RA+RC).
- `default` must be the *last* modifier. **DIFF**: `default const fn`, `default extern "C" fn` and `default const impl`
  are RA errors (in the first case `default` binds to `const`, which is then parsed as a const item) but rustc accepts
  them. **DIFF**: `unsafe default fn` (in impls) and `unsafe default impl` (ok/0068_item_modifiers) are accepted by RA
  only (v:RA+RC). Accepted by both: `default fn`, `default type`, `default const C`, `default impl`,
  `default unsafe impl`, `default unsafe fn`, `default async fn`, `default async unsafe fn`, `pub default fn`
  (t:default_item, t:default_unsafe_item, t:default_async_fn, t:default_async_unsafe_fn; v:RA+RC).
- `impl(crate)`/`impl(in path)` restrictions (UNSTABLE `impl_restriction`): `pub impl(crate) unsafe trait Foo {}`
  (t:impl_restrictions; v:RA+RC). `impl ()` and `impl (i32)` stay impl blocks. **DIFF**: `impl(crate) {}` is a
  restriction followed by an error in RA, while rustc parses an impl of the type `(crate)` (v:RA+RC).
- `final` is a strict keyword used as a modifier: `final fn` (t:final_assoc_fn), `final impl S {}` and `final const fn`
  are accepted by both. **DIFF**: `final trait T {}` parses in RA, while rustc says "a trait cannot be `final`" (v:RA+RC).
- **DIFF**: `impl const Tr for S {}` (t:impl_item_const) is RA syntax that rustc no longer accepts ("expected a trait,
  found type"). rustc now writes `const impl Tr for S {}` (UNSTABLE `const_trait_impl`), which RA also accepts because
  `const` is a generic modifier. `const unsafe impl` and `const trait` are accepted by both (v:RA+RC).
- `const` followed by `{` is not a modifier: **DIFF** module-level `const { … }` blocks give "expected an item" in RA but
  are accepted by rustc (v:RA+RC). In statements, `const {}` is a block expression (§R.12 `atom_expr`).
- **DIFF**: `unsafe mod m {}` gives "expected fn, trait or impl" in RA, while rustc's parser accepts it (v:RA+RC).
- `safe fn`/`safe static` parse at module level too (`mod_contents` passes `is_in_extern = true`). rustc's parser accepts
  them as well (v:RA+RC; ok/0073_safe_declarations_in_extern_blocks).
- In statement position (`stmt` calls `opt_item(…, false)`), `const` followed by `|`/`move`/`async` is taken as a modifier,
  so `const || 1;` at statement start gives "expected fn, trait or impl". As an expression (`let _ = const || 1;`) it is
  a const closure (t:const_closure; v:RA+RC).
- `pub 92;` in a block gives ERROR(VISIBILITY) "expected an item" (t!:pub_expr).

#### `opt_item_without_modifiers` → EXTERN_CRATE | USE | MODULE | CONST | TYPE_ALIAS | STRUCT | ENUM | UNION | MACRO_DEF | MACRO_RULES | STATIC | ASM_EXPR

```
opt_item_without_modifiers =
    'extern' &'crate' extern_crate | 'use' use_ | 'mod' mod_item
  | 'type' &'const' konst | 'type' type_alias | 'struct' strukt | 'enum' enum_
  | @union &IDENT union | 'macro' macro_def | @macro_rules &('!' IDENT) macro_rules
  | 'const' &(IDENT|'_'|'mut') konst | 'static' &(IDENT|'_'|'mut') static_
  | builtin_kw(global_asm) parse_asm_expr                      // → ASM_EXPR as an item (t:global_asm)
```

**Edge cases**

- `type const FOO: i32 = 2;` (t:type_const) gives a CONST with a leading `type` token. **DIFF**: rustc rejects it (v:RA+RC).
- `const mut X: u8 = 1;` parses (CONST containing `mut`). VAL reports "const globals cannot be mutable", which rustc
  reports while parsing (v:RA+RC).
- `const` followed by IDENT is always an item, which is why `const default fn` and `const auto trait` misparse (above).
- `k#global_asm("…")` at item level takes no `;`, and a following `;` is a stray-semicolon error. In source code
  `global_asm!(…);` is a MACRO_CALL (v:RA+RC).

#### `extern_crate` → EXTERN_CRATE, `mod_item` → MODULE, `item_list` → ITEM_LIST, `extern_item_list` → EXTERN_ITEM_LIST

```
extern_crate     = 'extern' 'crate' name_ref_or_self opt_rename? ';'
mod_item         = 'mod' name ( item_list | ';' )
item_list        = '{' mod_contents(stop_on_r_curly = true) '}'
extern_item_list = '{' mod_contents(stop_on_r_curly = true) '}'          // is_in_extern = true
```

**Edge cases**

- `extern crate self;` and `extern crate self as bar;` are accepted, `extern crate crate;` is rejected (both)
  (t:extern_crate; v:RA+RC).
- `extern "C" crate foo;` is rejected (both) (v:RA+RC).
- Extern blocks accept *any* item through `item_or_macro`: `fn f();`, `static X: u8;`, `static mut`, `type T;`,
  `pub safe fn`, `pub unsafe static`, macro calls and fns with bodies are accepted by both (rustc rejects the bodies
  later). **DIFF**: `extern "C" { struct S; }` is accepted by RA, while rustc rejects it while parsing ("struct is not
  supported in `extern` blocks") (v:RA+RC).
- EXTERN_BLOCK requires the ABI right before `{`, possibly after other modifiers: `unsafe extern "C" {}`, `extern {}`
  (t:extern_block).

#### `type_alias` → TYPE_ALIAS

```
type_alias = 'type' name generic_param_list? bounds? where_clause? ( '=' type_ )? where_clause? ';'
```

**Edge cases**

- Both where-clause positions are accepted, together as well: `type A where T: B = C where T: D;` (both accept;
  t:type_item_where_clause_deprecated, t:type_item_where_clause; v:RA+RC).
- `type I<T>: J;` and `type K;` (no value, as in traits and extern blocks) are accepted at any level (v:RA+RC).

#### `macro_rules` → MACRO_RULES, `macro_def` → MACRO_DEF

```
macro_rules = @macro_rules '!' name ( token_tree⟨'{'⟩ | token_tree⟨'('|'['⟩ ';' )
macro_def   = 'macro' name_r(ITEM_RECOVERY_SET) ( token_tree⟨'{'⟩ | token_tree⟨'('⟩ token_tree⟨'{'|'('|'['⟩ )
```

**Edge cases**

- `macro_rules! m ( … );` and `macro_rules! m [ … ];` need `;` (t:macro_rules_non_brace). Without it, RA gives
  "expected SEMICOLON" and rustc "macros that expand to items must be delimited with braces or followed by a semicolon"
  (v:RA+RC). `macro_rules! m {};` leaves a stray `;` (both reject) (v:RA+RC).
- `pub macro_rules! m {}` parses (VAL "visibilities are not allowed on `macro_rules!` items"). rustc rejects it while
  parsing (v:RA+RC).
- `macro_rules! try { () => {} }` in 2015 works (t:try_macro_rules). In 2018+ `try` is a keyword, so `name` fails.
- **DIFF**: `macro m() []` and `macro m() ()` (macro 2.0 body not in braces) are accepted by RA, while rustc requires `{`
  (v:RA+RC). `macro m;` is rejected by both. Accepted by both: `macro m($i:ident) {}` and `macro m { … }`
  (t:macro_def, t:macro_def_curly).

#### `fn_` → FN

```
fn_ = 'fn' name_r(ITEM_RECOVERY_SET ∪ {'('}) generic_param_list? param_list_fn_def
      ( opt_ret_type | opt_no_arrow_ret_type ) (')'|']'|'>')⟨ERROR⟩* where_clause? ( ';' | block_expr )
```

**Edge cases**

- A body is optional everywhere (`fn f();` at module level parses; t:fn_decl). `fn f<T>() where T: Copy;` parses
  (v:RA+RC).
- Stray `)`, `]` or `>` after the return type are skipped with "expected a curly brace" (RECOVERY, t!:fn_ret_recovery).
- `fn f()` at EOF gives "expected a block".

#### `macro_call_after_excl` (no node; returns BlockLike), `token_tree` → TOKEN_TREE

```
macro_call_after_excl = '!' token_tree          // Block iff the tree is '{…}'
token_tree = '(' tt* ')' | '[' tt* ']' | '{' tt* '}'
tt         = token_tree | <any token except delimiters>
```

**Edge cases**

- Inside a token tree every token is opaque, including keywords, doc comments, ERROR tokens and LIFETIME_IDENT.
  Composite punctuation is never glued inside token trees (the tree keeps raw single-char tokens).
- Mismatched delimiters: a stray `)`/`]` becomes `ERROR "unmatched brace"` and parsing continues. A `}` inside `(…)`/`[…]`
  ends the inner tree early with "unmatched `}`" (RECOVERY). rustc reports these in its lexer (both reject) (v:RA+RC).
- `macro_call_after_excl` is shared by item macro calls, MACRO_EXPR, MACRO_TYPE and MACRO_PAT. A missing delimiter gives
  "expected `{`, `[`, `(`".

#### R.5.1 `adt.rs`

##### `strukt` → STRUCT, `union` → UNION, `struct_or_union`

```
strukt          = 'struct' struct_or_union(is_struct)
union           = @union struct_or_union(!is_struct)
struct_or_union = name_r(ITEM_RECOVERY_SET) generic_param_list?
                  ( where_clause ( ';' | record_field_list )
                  | record_field_list
                  | ';'                                        // struct only
                  | tuple_field_list where_clause? ';' )       // struct only
```

**Edge cases**

- `struct S where T: X;`, `struct V where T: X { a: u8 }` and `struct T<U>(U) where U: X;` are accepted. In the tuple
  form, `where` comes after the fields (t:tuple_struct_where; v:RA+RC).
- `union U;` and `union U(u8);` give "expected `{`" (both reject) (v:RA+RC).
- `struct S where T: X (u8);` is accepted by both parsers: the bound `X` takes `(u8)` as parenthesized-args sugar
  (`X(u8)`), so this is a unit struct, not a tuple struct (v:RA+RC).

##### `enum_` → ENUM, `variant_list` → VARIANT_LIST

```
enum_        = 'enum' name_r(ITEM_RECOVERY_SET) generic_param_list? where_clause? variant_list
variant_list = '{' ( variant ( ',' | &'}' ) )* '}'
variant      = outer_attrs ( name | '_' ) ( record_field_list | tuple_field_list )? ( '=' expr→CONST_ARG )?   → VARIANT
```

**Edge cases**

- `_` is accepted as a variant name (no NAME node). rustc's parser accepts it too (v:RA+RC).
- Discriminants are allowed on any variant shape: `B(u8) = 2`, `C { x: u8 } = 3` (t:variant_discriminant; v:RA+RC).
- No visibility on variants (**DIFF**, §R.3). `enum E {#[attr]}` is an error (t!:enum_variant_attrs_without_variant).

##### `record_field_list` → RECORD_FIELD_LIST

```
record_field_list = '{' ( record_field ( ',' | &'}' ) )* '}'
record_field      = outer_attrs opt_visibility? mut_restriction? 'unsafe'? mut_restriction?
                    name ':' type_ ( '=' expr→CONST_ARG )?                                       → RECORD_FIELD
mut_restriction   = 'mut' opt_visibility_inner     // &('mut' '(')                               → MUT_RESTRICTION
```

**Edge cases**

- Unsafe fields: `unsafe c: u8` (t:record_field_list). Default values: `f: f32 = 0.0` (t:record_field_default_values),
  accepted by both (v:RA+RC).
- `mut(…)` restrictions (UNSTABLE `mut_restriction`): RA accepts them before *or* after `unsafe`
  (t:record_mut_restrictions_before, t:record_mut_restrictions_after). **DIFF**: rustc only accepts them before `unsafe`
  (`unsafe mut(crate) j: u8` is a rustc error) (v:RA+RC).
- A missing comma (`a: u8 b: u8`) is rejected by both (v:RA+RC).

##### `tuple_field_list` → TUPLE_FIELD_LIST

```
tuple_field_list = delimited('(' , ')', ',', TYPE_FIRST ∪ {'#', OUTER_DOC_COMMENT, 'pub'},
                             outer_attrs opt_visibility(true)? mut_restriction? type_ → TUPLE_FIELD)
```

**Edge cases**

- `struct B(pub(crate) mut(super) i32);` (t:tuple_mut_restrictions; accepted by both). There are no unsafe tuple fields,
  which avoids the `unsafe fn()` type ambiguity (rustc comment, same in RA since `unsafe` starts a fn-pointer type).
- `struct S(A,,B);` wraps the extra comma in ERROR (t!:tuple_field_list_recovery).

#### R.5.2 `consts.rs`: `konst` → CONST, `static_` → STATIC, `const_or_static`

```
konst           = 'type'? 'const' const_or_static(is_const)
static_         = 'static' const_or_static(!is_const)
const_or_static = 'mut'? ( '_'  /* const only */ | name ) generic_param_list?
                  ( ':' type_ )?  ( '=' expr )?  where_clause? /* const only */ ';'
```

**Edge cases**

- `const _: u32 = 0;` (t:anonymous_const). `static _` gives "expected a name" (both reject; t!:anonymous_static).
- Generic and where-clause consts (UNSTABLE `generic_const_items`): `const C<T>: u8 = 1 where T: Copy;` and
  `const C: i32 where i32: Copy;` (t:generic_const, t:const_where_clause; v:RA+RC). `static C<T>` errors in both
  (t!:generic_static), and a `where` on a static gives "expected SEMICOLON" (t!:static_where_clause).
- A missing type gives "missing type for `const`/`static`" but parsing continues (t!:missing_const_type). `const X: = 1`
  is RECOVERY through `ascription`.
- The initializer is optional in the parser (`const Y: u8;`, `static X: u8;` at module level), which both accept
  (v:RA+RC).

#### R.5.3 `traits.rs`

##### `trait_` → TRAIT

```
trait_ = 'trait' name_r(ITEM_RECOVERY_SET) generic_param_list?
         ( '=' bounds_without_colon where_clause? ';'                 // trait alias
         | bounds? where_clause? assoc_item_list )
```

**Edge cases**

- Trait aliases (UNSTABLE `trait_alias`): `trait A = B + C where Self: D;` and `trait E<T> = where T: F;`, and the empty
  `trait G = ;` (an empty TYPE_BOUND_LIST) is accepted by both (t:trait_alias, t:trait_alias_where_clause; v:RA+RC).
- Supertraits with HRTB: `trait U<T>: for<'a> A<'a> {}` (v:RA+RC).

##### `impl_` → IMPL

```
impl_ = 'impl' generic_param_list?                // only if &'<' and not_a_qualified_path
        'const'? ( '!' !'{' )? impl_type ( 'for' impl_type )? where_clause? assoc_item_list
impl_type = !'impl' type_                         // 'impl' → error "expected trait or type"
not_a_qualified_path = nth(1) ∈ {'#', '>', 'const'}
                     | nth(1) ∈ {LIFETIME_IDENT, IDENT} && nth(2) ∈ {'>', ',', ':', '='}
```

**Edge cases**

- `impl<T> ::a::B<T> {}` and `impl <T>::X {}` both read `<T>` as generics (the documented ambiguity is resolved in favour
  of generics). `impl <T as Tr>::A {}` is a qualified self type. rustc agrees on all three (t:impl_type_params; v:RA+RC).
- `impl ! {}` gives a NEVER_TYPE self type (t:impl_item_never_type). `impl !Send for S {}` (t:impl_item_neg).
  **DIFF**: `impl !Send {}` (negative inherent impl) parses in RA, while rustc rejects it while parsing (v:RA+RC).
- **DIFF**: `impl impl Tr {}` and `impl Tr for impl X {}` are RA errors (`impl_type`) but pass rustc's parser
  (t!:impl_type; v:RA+RC).
- **DIFF**: `impl for<'a> Fn(&'a u8) for S {}` parses in RA (FOR_TYPE as the trait), while rustc rejects it (v:RA+RC).
  `impl const !Tr for S {}` parses in RA, while rustc rejects `const` with `!`. `impl !const Tr` is rejected by both
  (v:RA+RC).
- **DIFF**: the obsolete `impl Tr for .. {}` is a RA error, while rustc parses it (and errors later) (v:RA+RC).
- The `for` keyword is always optional, so an inherent impl is just `impl Type`.

##### `assoc_item_list` → ASSOC_ITEM_LIST

```
assoc_item_list = '{' inner_attrs ( error_block | item_or_macro(stop_on_r_curly = true, is_in_extern = false) )* '}'
```

**Edge cases**

- Any item kind parses here. **DIFF**: `impl S { struct X; }` and `impl S { static X: u8 = 1; }` are accepted by RA,
  while rustc's parser rejects them ("struct is not supported in `trait`s or `impl`s", "associated `static` items are not
  allowed") (v:RA+RC).
- Macro calls are MACRO_CALL items (`m!();`, `m!{}`) (v:RA+RC).

#### R.5.4 `use_item.rs`

##### `use_` → USE, `use_tree` → USE_TREE, `use_tree_list` → USE_TREE_LIST

```
use_          = 'use' use_tree ';'
use_tree      = '*' | '::' '*' | use_tree_list | '::' use_tree_list
              | use_path ( opt_rename | '::' ( '*' | use_tree_list ) )?
use_tree_list = delimited('{', '}', ',', {'{', IDENT}, use_tree)
use_path      = path in Mode::Use      // stops before `::*` / `::{`; no generic args
```

**Edge cases**

- Accepted: `use *;`, `use ::*;`, `use {a, b};`, `use ::{a};`, `use a::{self, self as f, {g, h}, ::i, super::j};`,
  `use a::b::{};`, `use a::{::*};`, `use a::super::b;` (t:use_tree_star, t:use_tree_abs_star, t:use_tree_list,
  t:use_tree_path; v:RA+RC).
- Rejected by both: `use a::<T>;`, `use a::b as c::d;`, `use {a, b}::c;`, `use a::*::b;` (v:RA+RC).
- **DIFF**: `use Self::X;` is a RA error (`is_use_path_start` excludes `Self`), while rustc's parser accepts it (v:RA+RC).
- `use crate::crate;` and `a::self::b` are accepted by the parser. VAL reports "The `crate` keyword is only allowed as the
  first segment" and "`self` only at the start or end" (rustc defers both checks to name resolution) (v:RA+RC).
- `use {a;` recovers at item-start tokens (t!:use_tree_list_err_recovery).

---

### R.6 Paths (`paths.rs`)

#### `is_path_start`, `is_use_path_start` (predicates)

```
is_use_path_start = &(IDENT | 'self' | 'super' | 'crate' | '::')
is_path_start     = is_use_path_start | &'<' | &'Self'
PATH_FIRST        = { IDENT, 'self', 'super', 'crate', 'Self', ':', '<' }
```

**Edge cases**

- `Self` and `<` start expression, pattern and type paths, but not use paths, item macro calls, trait bounds
  (`path_type_bound`), qualified-path trait positions or `for<…>` legacy trait objects. **DIFF**: `use Self::X;`,
  `<T as Self>::X` and the bound `T: Self` are RA errors that rustc's parser accepts (v:RA+RC).

#### `path(mode)` → PATH, `path_for_qualifier` → PATH

```
path(mode)          = path_segment(mode, first = true) path_for_qualifier(mode)
path_for_qualifier  = ( '::' path_segment(mode, first = false) )*     // each step wraps the qualifier: PATH(PATH '::' SEG)
                      // Mode::Use: stop before '::' '*' and '::' '{'
use_path = path(Use)   vis_path = path(Vis)   attr_path = path(Attr)   type_path = path(Type)   expr_path = path(Expr)
```

**Edge cases**

- Paths are left-nested: `a::b::c` is `PATH(PATH(PATH(SEG a) :: SEG b) :: SEG c)`.
- Keyword segments (`self`, `super`, `crate`, `Self`) are accepted in any position by the parser (`a::Self::b`,
  `a::super::b`). VAL restricts `self` (start or end only) and `crate` (first only). rustc's parser accepts all of them
  (v:RA+RC).

#### `path_segment(mode, first)` → PATH_SEGMENT

```
path_segment = '<' type_ ( 'as' path_type_bounds(allow_bounds = true) )? '>' → TYPE_ANCHOR    // first segment only
             | ( '::' )? name_ref_mod_path opt_path_args(mode)                              // '::' only on the first segment
opt_path_args(Type) = opt_path_type_args
opt_path_args(Expr) = opt_generic_arg_list_expr
opt_path_args(Use | Attr | Vis) = ε
```

**Edge cases**

- A TYPE_ANCHOR must be followed by `::`: `type X = <()>;` and `type Y = <A as B>;` give "expected `::`" (both reject)
  (t!:angled_path_without_qual; v:RA+RC).
- **DIFF**: the trait in `<T as Trait>` is parsed with bounds allowed, so `<T as A + B>::X` is accepted by RA, while rustc
  rejects it (v:RA+RC). `<T as dyn A>` and `<T as (A)>` are rejected by both (v:RA+RC).
- A missing segment after `::` (`use crate::;`) recovers per mode with different recovery sets (t!:empty_segment).

#### `opt_path_type_args` → GENERIC_ARG_LIST | RETURN_TYPE_SYNTAX | PARENTHESIZED_ARG_LIST

```
opt_path_type_args = '::'? '<' (generic_arg (',' generic_arg)* ','?)? '>'                 → GENERIC_ARG_LIST
                     // '<' only if not followed by '='; with '::' only if nth(2) ∈ {'<','('}
                   | '::'? '(' '..' ')'                                                   → RETURN_TYPE_SYNTAX
                   | '::'? '(' (type_arg (',' type_arg)* ','?)? ')' opt_ret_type?         → PARENTHESIZED_ARG_LIST
```

**Edge cases**

- In types, generic arguments need no turbofish, but `Vec::<u8>` is allowed (v:RA+RC). Parenthesized sugar works on any
  segment and with `::`: `Fn(i32) -> ()`, `Fn::(i32) -> ()`, `Start::(Middle) -> (Middle)::End`
  (t:path_fn_trait_args, t:typepathfn_with_coloncolon; v:RA+RC).
- Return-type notation (UNSTABLE `return_type_notation`): `T::method(..): Send`, `method(..): Send`, `method::(..): Send`
  (t:return_type_syntax_in_path; v:RA+RC).
- The return type of parenthesized sugar is `type_no_bounds`: `dyn Fn() -> T + Send` means `dyn (Fn() -> T) + Send`
  (v:RA+RC).
- `<` followed by `=` is not an argument list, which keeps `x as usize <= y` working (§R.2.3).

---

### R.7 Generic parameters, bounds, where clauses (`generic_params.rs`)

#### `opt_generic_param_list`, `generic_param_list` → GENERIC_PARAM_LIST, `generic_param`

```
generic_param_list = delimited('<', '>', ',', {IDENT, LIFETIME_IDENT, 'const', '#', OUTER_DOC_COMMENT},
                               outer_attrs generic_param)
generic_param = lifetime_param | type_param | const_param
lifetime_param = lifetime ( ':' lifetime_bounds )?                              → LIFETIME_PARAM
type_param     = name bounds? ( '=' type_ )?                                    → TYPE_PARAM
const_param    = 'const' name ( ':' type_ )? ( '=' const_arg )?                 → CONST_PARAM
lifetime_bounds = ( type_bound ( '+' type_bound )* )?                           → TYPE_BOUND_LIST
```

**Edge cases**

- Attributes on parameters: `fn foo<#[lt_attr] 'a, #[t_attr] T>()` (t:generic_param_attribute).
- Parameter order is unrestricted: `struct S<T = u8, const N: usize = 1, 'a>;` parses in both (v:RA+RC).
- Empty bounds `'a:` and `T:` give an empty TYPE_BOUND_LIST (both accept) (v:RA+RC).
- `const N` without a type gives "missing type for const parameter" (both reject) (v:RA+RC).
- Const parameter defaults: `-1`, `{ 1 }`, `true`, `'x'` and a single identifier `M` are accepted by both.
  **DIFF**: a multi-segment path `i32::MAX` is accepted by RA (t:const_param_default_path), while rustc requires braces
  ("expressions must be enclosed in braces to be used as const generic arguments") (v:RA+RC).
- `lifetime_bounds` complains "expected lifetime" when a bound does not start with a lifetime, but still parses it as a
  type bound (RECOVERY).

#### `bounds` → TYPE_BOUND_LIST, `bounds_without_colon(_m)` → TYPE_BOUND_LIST, `type_bound` → TYPE_BOUND, `path_type_bound`

```
bounds               = ':' bounds_without_colon
bounds_without_colon = ( type_bound ( '+' type_bound )* '+'? )?
type_bound = '('? ( lifetime
                  | for_binder path_type_bound
                  | 'use' '<' ( (LIFETIME_IDENT | IDENT | 'Self') (',' …)* ','? )? '>'  → USE_BOUND_GENERIC_ARGS
                  | path_type_bound ) ')'?
path_type_bound = ( '~' 'const' | '[' 'const' ']' | 'const' )? 'async'? '?'? path_type_bounds(allow_bounds = false)
                  // the path must satisfy is_use_path_start; a trailing '!' → ERROR (macro calls not allowed)
```

**Edge cases**

- Modifier order is fixed: `for<…>`, then constness (`~const` / `[const]` / `const`), then `async`, then `?`
  (t:for_binder_bound `T: for<'a> [const] async Trait`, t:question_for_type_trait_bound, t:const_trait_bound,
  t:maybe_const_trait_bound, t:async_trait_bound). `const for<'a> A` and `?for<'a> A` are rejected by both
  (t!:invalid_question_for_type_trait_bound; v:RA+RC).
- RA does not check modifier compatibility. **DIFF**: `for<'a> ?A` (t:question_for_type_trait_bound), `~const ?A`,
  `const async ?A` and `async ?A` are accepted by RA, while rustc rejects them while parsing (v:RA+RC).
- Parentheses: `(Copy)` and `(?Sized)` are accepted by both. **DIFF**: `('a)` and `(use<'a>)` are accepted by RA, while
  rustc rejects parenthesized lifetimes and precise-capturing lists. `?(Sized)` is rejected by both (v:RA+RC).
- **DIFF**: negative bounds `T: !A` (UNSTABLE `negative_bounds`) are parsed by rustc but not by RA (v:RA+RC).
- `use<'a, T, Self>` precise capturing, anywhere in a bound list (`impl use<> + Sized`) (t:precise_capturing; v:RA+RC).
  `use<self, 1>` is RECOVERY (t!:precise_capturing_invalid).
- A trailing `+` is allowed (`T: A +`). `T: T![]` gives an ERROR node (t!:type_bounds_macro_call_recovery).

#### `opt_where_clause` → WHERE_CLAUSE, `where_predicate` → WHERE_PRED

```
where_clause    = 'where' ( where_predicate ( ',' | &('{' | ';' | '=') ) )*      // loop while is_where_predicate
is_where_predicate = &LIFETIME_IDENT | &(TYPE_FIRST \ {'impl'})
where_predicate = lifetime ( ':' bounds_tail )?
                | for_binder? type_ ( ':' bounds_tail )?          // missing ':' → error "expected colon"
```

**Edge cases**

- `where` with no predicates (`fn f() where {}`) and a trailing comma are accepted by both (v:RA+RC).
- Predicate subjects may be any type: `[T; N]: A`, `(T, U): B`, `&'a T: C`, `fn(): D`, `dyn A: E`, `!: F`, `_: G`,
  `<T as Tr>::X: Y` (t:where_clause; v:RA+RC).
- **DIFF**: `where impl A: B` is excluded from `is_where_predicate`, so it is a RA error, while rustc's parser accepts it
  (v:RA+RC).
- The loop stops after a predicate followed by `{`, `;` or `=`, so `trait Z<U> = where Self: T<U>;` and
  `type Foo where Foo: Copy = ();` work (t:trait_alias_where_clause, t:type_item_where_clause_deprecated).

---

### R.8 Generic arguments (`generic_args.rs`)

#### `opt_generic_arg_list_expr` → GENERIC_ARG_LIST

```
opt_generic_arg_list_expr = '::' '<' ( generic_arg (',' generic_arg)* ','? )? '>'       // only when nth(2) == '<'
```

**Edge cases**

- In expressions and patterns, generic arguments always need the turbofish: `a::<T>()`, `Vec::<u8>::new()`, `S::<>`,
  `x.f::<T>()` (t:path_expr, t:method_call_expr; v:RA+RC). `a<T>()` parses as comparisons. **DIFF**: RA accepts this
  silently, while rustc rejects it ("comparison operators cannot be chained", recovered) (v:RA+RC).
- `foo.bar::<>` without an argument list gives "expected argument list" (t!:method_call_missing_argument_list).

#### `generic_arg` → LIFETIME_ARG | CONST_ARG | TYPE_ARG | ASSOC_TYPE_ARG

```
generic_arg = LIFETIME_IDENT !'+'                                     → LIFETIME_ARG
            | const_arg                                               // &('{' | 'true' | 'false' | '-' | literal)
            | dyn_weak_type                                           // 2015: &@dyn (is_dyn_weak) → TYPE_ARG
            | name_ref_mod_path opt_path_type_args
                ( '=' ( type_ | const_arg )                           → ASSOC_TYPE_ARG   // type_ if TYPE_FIRST
                | ':' bounds_without_colon                            → ASSOC_TYPE_ARG   // ':' not '::'
                | path_tail macro_or_path opt_dyn_bounds              → TYPE_ARG )      // re-interpreted as a type
            | type_arg                                                // any other TYPE_FIRST
const_arg     = const_arg_expr                                        → CONST_ARG
const_arg_expr = block_expr | literal | '-' literal → PREFIX_EXPR | expr_path → PATH_EXPR   // path: const-param defaults only
type_arg      = type_                                                 → TYPE_ARG
```

**Edge cases**

- The name is parsed first and reinterpreted afterwards. `Item = u8`, `Item: Clone`, `Item<'a> = &'a T`,
  `Item<T>: Copy`, `Item(T): Clone` and `Item(..) = X` are ASSOC_TYPE_ARG. Anything else becomes
  `TYPE_ARG(PATH_TYPE(PATH(PATH_SEGMENT…)))`, continued with `::` segments and an optional `!` macro (MACRO_TYPE) and `+`
  bounds (t:generic_arg_bounds, t:assoc_type_eq, t:assoc_type_bound; v:RA+RC).
- Const arguments must be literals, `-literal`, `true`/`false` or blocks. A bare identifier (`N`) is a TYPE_ARG
  (ambiguity resolved syntactically as a type). `S<-x>` is rejected by both (v:RA+RC). Char, byte, float and C-string
  literals are accepted (v:RA+RC).
- Associated constant equality: after `=`, a TYPE_FIRST token parses as a type (`N = M` gives PATH_TYPE), otherwise a
  const argument (`N = 3`, `N = {M}`, `N = -1`) (t:assoc_const_eq). `Item = ,` is RECOVERY "missing associated item
  binding" (t!:recover_from_missing_assoc_item_binding).
- `S<'a + Tr>` is a TYPE_ARG with a bare DYN_TRAIT_TYPE (t:bare_dyn_types_with_leading_lifetime).
- Macro calls are allowed as type arguments: `Foo<syn::Token![_]>` (t:macro_inside_generic_arg; v:RA+RC).
- In 2015, `Foo<dyn T>` gives TYPE_ARG(DYN_TRAIT_TYPE) through the weak-`dyn` check
  (t:edition_2015_dyn_prefix_inside_generic_arg).

---

### R.9 Types (`types.rs`)

#### `type_`, `type_no_bounds`, `type_with_bounds_cond(allow_bounds)` (dispatch, no own node)

```
type_          = type_with_bounds_cond(true)
type_no_bounds = type_with_bounds_cond(false)
type_with_bounds_cond(b) =
    pattern_type                                           // builtin_kw(pattern_type) first
  | paren_or_tuple_type | never_type | ptr_type | array_or_slice_type | ref_type | infer_type
  | fn_ptr_type                                            // &('fn' | 'unsafe' | 'extern')
  | for_type(b) | impl_trait_type | dyn_trait_type
  | path_type_bounds(b)                                    // &'<'  (qualified path; no macro form)
  | dyn_trait_type_weak                                    // 2015 && is_dyn_weak
  | path_or_macro_type(b)                                  // is_path_start
  | bare_dyn_trait_type                                    // &(LIFETIME_IDENT '+')
TYPE_FIRST = PATH_FIRST ∪ { '(' '[' '<' '!' '*' '&' '_' 'fn' 'unsafe' 'extern' 'for' 'impl' 'dyn' 'Self' LIFETIME_IDENT }
```

**Edge cases**

- `allow_bounds = false` (the operand of `&T` and `*const T`, return types `-> T` including parenthesized sugar, `as T`,
  the body of `for<…>`) only stops *path* types and `for<>` types from absorbing `+ Bound`. Arrays, slices, tuples and
  generic arguments allow bounds (`[dyn A + B]` is accepted by both, v:RA+RC). `impl` and `dyn` always parse a full bound
  list. So `&dyn A + B`, `&impl A + B`, `*const dyn A + B` and `fn() -> impl A + B` parse as one type, and VAL reports
  "ambiguous `+` in a type" unless `dyn`/`impl` is preceded by `(`, `<` or `=`. rustc rejects them while parsing
  (both reject) (v:RA+RC). **DIFF**: `x as dyn A + B` is not validated, so RA accepts it while rustc rejects it (v:RA+RC).
- `&A + B` and `fn() -> T + Send` stop before `+` (both reject) (v:RA+RC).
- **DIFF**: `type A = ?Sized;` is a RA error (`?` is not in TYPE_FIRST), while rustc's parser accepts the bare
  `?Trait` object (v:RA+RC).
- **DIFF**: unsafe binder types `unsafe<'a> &'a u8` (UNSTABLE `unsafe_binders`) are parsed by rustc but not by RA
  (v:RA+RC). `typeof(…)` is rejected by both (v:RA+RC).
- `<T>::m!()` is not a macro type (a `<` dispatches to `path_type_bounds`). rustc rejects it as well ("macros cannot use
  qualified paths") (v:RA+RC).

#### `paren_or_tuple_type` → PAREN_TYPE | TUPLE_TYPE, `never_type` → NEVER_TYPE, `infer_type` → INFER_TYPE

```
paren_or_tuple_type = '(' ( type_ ( ',' type_ )* ','? )? ')'    // PAREN_TYPE iff exactly one type and no trailing comma
never_type = '!'
infer_type = '_'
```

**Edge cases**

- `(A + B)` is PAREN_TYPE(DYN_TRAIT_TYPE), and `(A + B,)` is a 1-tuple of a bare trait object (v:RA+RC; t:paren_type,
  t:singleton_tuple_type, t:unit_type).
- `!` works in any type position: `-> !`, `S<!>`, `x as !`, and `impl ! {}` (§R.5.3) (v:RA+RC).

#### `ptr_type` → PTR_TYPE, `ref_type` → REF_TYPE, `array_or_slice_type` → ARRAY_TYPE | SLICE_TYPE

```
ptr_type  = '*' ( 'mut' | 'const' ) type_no_bounds
ref_type  = '&' lifetime? 'mut'? type_no_bounds
array_or_slice_type = '[' type_ ( ']' → SLICE_TYPE | ';' expr→CONST_ARG ']' → ARRAY_TYPE )
```

**Edge cases**

- `*u8` gives "expected mut or const in raw pointer type" (both reject; t!:pointer_type_no_mutability; v:RA+RC).
- The array length is an arbitrary expression (`[u8; N + 1]`, `[u8; { N }]`) (t:array_type; v:RA+RC). `[() 92]` is
  RECOVERY and gives SLICE_TYPE (t!:array_type_missing_semi).
- `&&T` gives two nested REF_TYPE nodes (single `&` bumps, §R.2.3).

#### `fn_ptr_type` → FN_PTR_TYPE

```
fn_ptr_type = 'unsafe'? abi? 'fn' param_list_fn_ptr opt_ret_type?
```

**Edge cases**

- `unsafe extern "C" fn(u8, ...) -> u8`, `extern fn()`, named parameters `fn(x: u8, _: u8)`, `fn(Bar::Baz)` (an IDENT
  followed by `::` is a type) and variadics `fn(...)`, `fn(a: ...)` (t:fn_pointer_type, t:fn_pointer_param_ident_path,
  t:fn_pointer_unnamed_arg; v:RA+RC).
- `const fn()` / `async fn()` are not types in RA ("expected type"). rustc rejects them too, with a better message. The
  ungrammar's `FnPtrType` lists `'const'? 'async'?` but the parser never produces them (v:RA+RC).
- `unsafe ()` gives "expected `fn`" (t!:fn_pointer_type_missing_fn).

#### `for_binder` → FOR_BINDER, `for_type` → FOR_TYPE

```
for_binder = 'for' generic_param_list               // any generic params, also types/consts
for_type(b) = for_binder ( &('fn'|'unsafe'|'extern') | &is_use_path_start )? type_no_bounds opt_dyn_bounds(b)
```

**Edge cases**

- `for<'a> fn(&'a ())`, `for<'a> unsafe extern "C" fn(…)`, `for<'a> PartialEq<&'a i32>` (t:for_type).
  `for<'a> Tr<'a> + Send` becomes `DYN_TRAIT_TYPE(TYPE_BOUND(FOR_TYPE …) + TYPE_BOUND(Send))`: the FOR_TYPE sits *inside*
  the TYPE_BOUND (t:no_dyn_trait_leading_for; v:RA).
- `for<'a> &'a u8` gives "expected a function pointer or path" but still parses the type (RECOVERY). rustc rejects it
  (v:RA+RC).

#### `impl_trait_type` → IMPL_TRAIT_TYPE, `dyn_trait_type` → DYN_TRAIT_TYPE, `dyn_trait_type_weak` → DYN_TRAIT_TYPE, `bare_dyn_trait_type` → DYN_TRAIT_TYPE

```
impl_trait_type     = 'impl' bounds_without_colon
dyn_trait_type      = 'dyn' bounds_without_colon
dyn_trait_type_weak = @dyn bounds_without_colon                  // 2015 only
bare_dyn_trait_type = bounds_without_colon                       // &(LIFETIME_IDENT '+')
```

**Edge cases**

- `dyn ?Sized + A`, `dyn (A) + (B)`, `dyn for<'a> Fn(&'a u8) + Send`, `impl use<> + A` (v:RA+RC).
- VAL "At least one trait is required for an object type" applies to `dyn`/`impl` lists without a trait bound.
- In 2015, `dyn Path`, `&dyn Path`, `dyn 'a + Path`, `dyn ?Path`, `dyn for<'a> Path` and `dyn(Path)` are trait objects,
  while `dyn::Path` and `dyn<Path>` are paths. rustc agrees on all of them (t:dyn_trait_type_weak; v:RA+RC). In 2018,
  `dyn<Path>` is an error.

#### `path_or_macro_type` → PATH_TYPE | MACRO_TYPE, `path_type_bounds` → PATH_TYPE, `opt_type_bounds_as_dyn_trait_type` → DYN_TRAIT_TYPE

```
path_or_macro_type(b) = type_path ( macro_call_after_excl → MACRO_CALL → MACRO_TYPE | ε → PATH_TYPE ) opt_dyn_bounds(b)
path_type_bounds(b)   = type_path → PATH_TYPE opt_dyn_bounds(b)
opt_dyn_bounds(b)     = ε | '+' bounds_without_colon        // only if b; wraps: DYN_TRAIT_TYPE(TYPE_BOUND_LIST(TYPE_BOUND(<prev>) '+' …))
```

**Edge cases**

- Bare trait objects: `Trait + 'static`, `Box<T + 'f>`, `S<T::X + Send>` become DYN_TRAIT_TYPE without `dyn`
  (t:path_type_with_bounds; v:RA+RC). The 2021+ hard error for bare trait objects is not a parse error in either parser.
- `foo!() + bar!()` refuses to continue after a MACRO_TYPE and leaves `+` for the caller (t!:macro_as_type_bound). rustc
  rejects it as well (v:RA+RC).
- `x!=` in a type is not a macro call (`!p.at(T![!=])`).

#### `pattern_type` → PATTERN_TYPE, `ascription` (no node)

```
pattern_type = builtin_kw(pattern_type) '(' type_ @is pattern ')'     // pattern = top-level or-pattern
ascription   = ':' type_                                             // ':' followed by '=' → error "missing type", no type
```

**Edge cases**

- `k#pattern_type(u8 is 0..10)` and `builtin#pattern_type(u8 is 0..10)` (t:pattern_type) (UNSTABLE `pattern_types`).
  rustc parses `k#pattern_type` with a special `!null` form. RA has no special case: `!null` is NOT_NULL(IDENT_PAT null),
  see §R.11.
- `let x: = 1;` and `const X: = 1;` are RECOVERY ("missing type") (v:RA+RC).

---

### R.10 Parameter lists (`params.rs`)

#### `param_list_fn_def` / `param_list_fn_ptr` / `param_list_closure` → PARAM_LIST, `list_`

```
param_list_fn_def  = '(' ( outer_attrs opt_self_param ( ',' | &')' ) )? ( outer_attrs param(FnDef) ( ',' param )* ','? )? ')'
param_list_fn_ptr  = '(' ( outer_attrs param(FnPointer) ( ',' … )* ','? )? ')'
param_list_closure = '|' ( outer_attrs param(Closure) ( ',' … )* ','? )? '|'
PARAM_FIRST = PATTERN_FIRST ∪ TYPE_FIRST
```

**Edge cases**

- Only FnDef lists try a self parameter, and only in the first position. `fn f(x: u8, self)` parses `self` as a pattern
  and then complains about the missing type (both reject) (v:RA+RC).
- The closure list consumes single `|` tokens, so `||` is an empty list (§R.2.3). A missing `,` between parameters gives
  an error and the list continues (RECOVERY, t!:empty_param_slot).

#### `param(flavor)` → PARAM, `variadic_param`

```
param(FnDef | FnPointer) = '...'                                       // anywhere in the list
param(FnDef)     = pattern ( ':' '...' | ':' type_ )                   // missing type → error, PARAM still built
param(FnPointer) = pattern_single ( ':' '...' | ':' type_ )            // only if &((IDENT|'_') ':' !'::')
                 | type_
param(Closure)   = pattern_single ( ':' type_ )?                        // ':' not part of '::'
```

**Edge cases**

- FnDef parameters use the top-level `pattern`. **DIFF**: `fn f(A | B: T) {}` is accepted by RA, while rustc requires
  parentheses ("function parameters require top-level or-patterns in parentheses"). A leading `|` (`fn f(| A: T)`) fails
  in RA because `|` is not in PARAM_FIRST (v:RA+RC).
- **DIFF**: anonymous parameters (`trait T { fn f(u8); }`, legal in 2015) are not supported. RA parses `u8` as a pattern
  and reports a missing type in every edition, while rustc 2015 accepts them (v:RA+RC).
- `...` may appear as a whole parameter, even first: `fn foo(..., (x, y): (i32, i32))` (t:fn_def_param,
  t:param_list_vararg; v:RA+RC).
- FnPointer named-parameter detection is a two-token lookahead (`IDENT :` or `_ :`). **DIFF**: `fn(mut y: u8)` and
  `fn(&x: &u8)` are RA errors (the pattern is parsed as a type), while rustc's parser accepts them. `fn((a, b): (u8, u8))`
  is rejected by both (v:RA+RC).
- Closure parameters are single patterns, so `|A | B| x` is `|A| (B | x)` in both parsers (v:RA+RC).

#### `opt_self_param` → SELF_PARAM, `self_as_name` → NAME

```
opt_self_param = 'mut'? 'self' !'::' ( ':' type_ )?
               | '&' lifetime? 'mut'? 'self' !'::'
               // followed by ',' unless at ')'
```

**Edge cases**

- `self`, `mut self`, `&self`, `&'a self`, `&'a mut self`, `self: Box<Self>`, `mut self: &Self`, `#[a] self`
  (t:self_param, t:arb_self_types, t:self_param_outer_attr; v:RA+RC).
- `&mut self: &mut Self` is rejected by both (the reference form takes no type) (v:RA+RC).
- `self::S: S`, `&self::S: &S` and `&mut self::S: &mut S` are ordinary pattern parameters because of `!'::'`
  (t:non_isolated_self). `mut self::S: S` and `&'l self::S` are errors (t!:non_isolated_self_err).

---

### R.11 Patterns (`patterns.rs`)

```
PATTERN_FIRST       = LITERAL_FIRST ∪ PATH_FIRST ∪ { 'box' 'ref' 'mut' 'const' '(' '[' '&' '_' '-' '.' '!' }
PAT_TOP_FIRST       = PATTERN_FIRST ∪ { '|' }
RANGE_PAT_END_FIRST = LITERAL_FIRST ∪ PATH_FIRST ∪ { '-' 'const' }
PAT_RECOVERY_SET    = { 'let' 'if' 'while' 'loop' 'match' ')' ']' '}' ',' '=' '&' }
```

#### `pattern`, `pattern_top_r(recovery)`, `pattern_r` → OR_PAT | single

```
pattern       = pattern_r(PAT_RECOVERY_SET)
pattern_top_r = pattern_r(recovery)            // match arms: recovery = {'=', 'if'}
pattern_r     = '|'? pattern_single_r ( '|' pattern_single_r )*      // OR_PAT iff a '|' occurred (leading one included)
```

**Edge cases**

- Top-level or-patterns are accepted wherever `pattern` is used: match arms, `let` statements, `if let`/`while let`/`let`
  expressions, `for` patterns, FnDef parameters, slice/tuple/tuple-struct elements, record field sub-patterns
  (`R { a: | 1 | 2 }`, t:record_field_pat_leading_or) and `pattern_type`. A leading `|` is accepted in all of them
  except FnDef parameters, where `|` is not in PARAM_FIRST.
- `| A =>` gives OR_PAT with a single alternative (t:match_arm; v:RA).
- **DIFF**: `let A | B = x;`, `let | A = x;`, `let A | B: u8 = x;` and `let A | B = x else { return };` are accepted by RA,
  while rustc requires parentheses ("`let` bindings require top-level or-patterns in parentheses"). Both accept
  `if let | A | B = x`, `while let A | B`, `for | A in x` and `let (A | B) = x` (v:RA+RC). FnDef parameters: same DIFF,
  see §R.10.
- `A || B` (joint) gives `|` followed by a stray `|` error (both reject, rustc says "unexpected token `||` in pattern")
  (v:RA+RC).

#### `pattern_single`, `pattern_single_r(recovery)` → RANGE_PAT | REST_PAT | atom

```
pattern_single   = pattern_single_r(PAT_RECOVERY_SET)
pattern_single_r = '..=' atom_pat                                                → RANGE_PAT
                 | '..' ( atom_pat → RANGE_PAT | ε → REST_PAT )                   // atom iff &RANGE_PAT_END_FIRST
                 | atom_pat ( ( '...' | '..=' | '..' ) range_end? → RANGE_PAT )?
range_end        = atom_pat      // omitted iff next ∈ { '=' ',' ':' ')' '}' ']' 'if' '|' EOF }
```

**Edge cases**

- Accepted range forms: `0...100`, `101..=200`, `200..301`, `302..`, `..=303`, `..1`, `(..2 | 4)`, `1..` in tuples, slices,
  record fields and tuple-struct fields (t:range_pat, t:exclusive_range_pat, t:half_open_range_pat; v:RA+RC).
- Half-open ends are decided by the next token: `0 .. if true =>`, `let 0..: u8 = 1;`, `let 0 .. = 1u32;`,
  `&(0.. | _)`, `[0..]` (t:half_open_range_pat). Whitespace matters through gluing: `let 0..=5;` is an inclusive range with
  no initializer, while `let 0.. = 5;` is a half-open range with an initializer (v:RA+RC).
- **DIFF**: inclusive ranges with no end are accepted silently (`0..= =>`, `0... =>`). The `=` of `=>` is in the stop set,
  and patterns have no validation. rustc reports "inclusive range with no end" (v:RA+RC).
- `...5` is `..` (REST_PAT) followed by a stray `.` (both reject; rustc says "range-to patterns with `...` are not
  allowed") (v:RA+RC).
- Range bounds are atoms, so paths and identifiers are allowed: `A..=B` gives RANGE_PAT(IDENT_PAT A, IDENT_PAT B), with
  the bounds kept as IDENT_PAT (no PATH_PAT), and `a::B..c` gives RANGE_PAT(PATH_PAT, IDENT_PAT) (v:RA+RC). Other
  accepted bounds: `1..=-1`, `'a'..='z'`, `const { 0 } .. const { 1 }` (t:const_block_pat).
- **DIFF**: a macro call as a range end (`0..=m!()`) gives MACRO_PAT and is accepted by RA, while rustc rejects it
  (v:RA+RC).
- `[..x]` gives a range-to pattern RANGE_PAT(.. IDENT_PAT x), not a rest pattern (both accept) (v:RA+RC). `x @ ..` gives a
  rest pattern (t:dot_dot_pat).
- **DIFF**: `&0..=5` gives REF_PAT(RANGE_PAT) because `ref_pat` takes `pattern_single`. rustc rejects it ("the range
  pattern here has ambiguous interpretation") (v:RA+RC).

#### `atom_pat(recovery)` (dispatch)

```
atom_pat = builtin_pat | box_pat | ident_pat(with_at)                 // 'ref' | 'mut'
         | const_block_pat
         | path_or_macro_pat      // IDENT &('(' | '{' | '!' | '::'), or any other is_path_start ('self' 'super' 'crate' 'Self' '::' '<')
         | ident_pat(with_at)     // IDENT otherwise
         | literal_pat            // literal, or '-' &(INT_NUMBER|FLOAT_NUMBER)
         | wildcard_pat | ref_pat | tuple_pat | slice_pat | not_null_pat
```

**Edge cases**

- Binding versus path is decided syntactically by the token after the identifier: `None`, `A` and `x` are IDENT_PAT
  (never PATH_PAT), while `self`, `Self`, `crate::A`, `<T>::A` and `A::<T>::B` are PATH_PAT (t:path_part,
  t:type_path_in_pattern; v:RA+RC).
- `IDENT <` (e.g. `a<T>`) is a binding followed by an error.
- `-x`, `-'a'` and `--1` are not literals ("expected pattern", both reject) (v:RA+RC).

#### `literal_pat` → LITERAL_PAT, `wildcard_pat` → WILDCARD_PAT

```
literal_pat  = '-'? literal          // LITERAL_PAT(LITERAL)
wildcard_pat = '_'
```

**Edge cases**

- `-1`, `- 1` (whitespace allowed), `-1.5`, `b'a'`, `c"x"`, `true`, `"hello"` (t:literal_pattern; v:RA+RC).

#### `path_or_macro_pat` → TUPLE_STRUCT_PAT | RECORD_PAT | MACRO_PAT | PATH_PAT

```
path_or_macro_pat = expr_path ( tuple_pat_fields → TUPLE_STRUCT_PAT
                              | record_pat_field_list → RECORD_PAT
                              | macro_call_after_excl → MACRO_CALL → MACRO_PAT
                              | ε → PATH_PAT )
tuple_pat_fields  = '(' pat_list(')') ')'
pat_list(ket)     = ( pattern ( ',' | &ket ) )*      // missing ',' before another pattern → error, continue
```

**Edge cases**

- The path is a Mode::Expr path, so generic arguments need `::<…>`.
- `S()`, `S(_,)`, `S(_, .. , x)`, `S(| a)` (t:tuple_pat_fields). Macro patterns `m!(x)`, `a::m![x]`, `m!{x}` give
  MACRO_PAT(MACRO_CALL) (t:marco_pat; v:RA+RC).

#### `record_pat_field_list` → RECORD_PAT_FIELD_LIST, `record_pat_field` (within RECORD_PAT_FIELD)

```
record_pat_field_list = '{' ( outer_attrs ( '..' → REST_PAT | record_pat_field → RECORD_PAT_FIELD ) ( ',' | &'}' ) )* '}'
record_pat_field = (IDENT | INT_NUMBER)→NAME_REF ':' pattern
                 | box_pat
                 | ident_pat(with_at = false)          // 'ref'? 'mut'? IDENT shorthand
```

**Edge cases**

- `S { 0: 1 }`, `S { x: 1 }`, `S { #[cfg(any())] x: 1 }`, `S { f, ref mut g }`, `S { box c }`, `S { #[cfg(x)] .. }`
  (t:record_pat_field, t:record_pat_field_list; v:RA).
- **DIFF**: `..` is accepted anywhere and may be followed by a comma: `S { .., }` and `S { .., a }` are accepted by RA,
  while rustc requires `..` to be last with no trailing comma (v:RA+RC).
- The shorthand form cannot take `@`: `S { x @ 1 }` is rejected by both (v:RA+RC). `S { field = foo }` is RECOVERY
  (t!:record_pat_field_eq_recovery).

#### `tuple_pat` → TUPLE_PAT | PAREN_PAT, `slice_pat` → SLICE_PAT

```
tuple_pat = '(' ( pattern ( ',' | &')' ) )* ')'     // PAREN_PAT iff exactly one pattern, no ',', and it is not a rest '..'
slice_pat = '[' pat_list(']') ']'
```

**Edge cases**

- `(a)` gives PAREN_PAT and `(a,)` gives TUPLE_PAT. `(..)` is TUPLE_PAT(REST_PAT), while `(..=5)` and `(..5)` are
  PAREN_PAT(RANGE_PAT), because the rest check looks for `..` not followed by a RANGE_PAT_END_FIRST token.
  `(a | b)` gives PAREN_PAT(OR_PAT) (t:tuple_pat; v:RA+RC).
- `(,)` is RECOVERY (t!:tuple_pat_leading_comma). `[a, .., b]`, `[a, rest @ ..]`, `[| a, ..]` (t:slice_pat,
  t:dot_dot_pat).

#### `ident_pat(with_at)` → IDENT_PAT

```
ident_pat = 'ref'? 'mut'? name ( '@' pattern_single )?       // '@' only if with_at
```

**Edge cases**

- `ref mut f @ g @ _` nests right (t:bind_pat). `x @ A | B` is `(x @ A) | B`, since `@` takes `pattern_single`. The two
  parsers agree in match arms, while in `let` rustc additionally demands parentheses around the or-pattern (v:RA+RC).
- `mut ref c` is rejected by both (rustc suggests swapping the keywords) (v:RA+RC).

#### `ref_pat` → REF_PAT, `box_pat` → BOX_PAT, `not_null_pat` → NOT_NULL, `const_block_pat` → CONST_BLOCK_PAT

```
ref_pat         = '&' 'mut'? pattern_single
box_pat         = 'box' pattern_single
not_null_pat    = '!' pattern_single
const_block_pat = 'const' block_expr
```

**Edge cases**

- `&&x` gives two REF_PATs (single `&` bumps). `&mut b` (t:ref_pat).
- **DIFF**: box patterns (`box i`, `box ref mut x`, `S { box c }`, t:box_pat) are still accepted by RA. rustc has removed
  them: it parses them only to report "`box` patterns have been removed" and suggests `deref!` (v:RA+RC).
- **DIFF**: const-block patterns (`let const { 15 } = ();`, t:const_block_pat) are accepted by RA. rustc rejects them
  ("const blocks cannot be used as patterns") (v:RA+RC).
- **DIFF**: `!pat` gives NOT_NULL with *any* sub-pattern (`let (!a | !&0) = ();`, t:not_null_pat). rustc only knows
  `!null` inside `k#pattern_type`. rustc's never pattern `!` (UNSTABLE `never_patterns`, `match x { ! }`, `Some(!)`) is a
  RA error because NOT_NULL requires a sub-pattern and match arms require `=>` (v:RA+RC). The ungrammar's
  `NotNull = '!' 'null'` does not match the parser.
- **DIFF**: rustc's guard patterns `(y if y > 0)` (UNSTABLE `guard_patterns`) are not supported by RA (v:RA+RC).

#### `builtin_pat` → DEREF_PAT | CFG_PRED_PAT

```
builtin_pat = builtin_kw(deref) '(' pattern ')'                     → DEREF_PAT
            | builtin_kw(cfg) '(' cfg_predicate ','? ')'            → CFG_PRED_PAT
```

**Edge cases**

- `let k#deref(_) = 1;` and `let builtin # deref(_) = 1;` (t:deref_pat). rustc accepts `k#deref(x)` (`deref!` expands to
  it) but rejects `builtin # deref` and `k#cfg` in patterns (v:RA+RC). `k#cfg(any(true, x = "y"))` (t:cfg_pred_pat) is
  RA-internal.

---

### R.12 Statements and expressions (`expressions.rs`, `expressions/atom.rs`)

#### R.12.0 Restrictions and expression entry points

```
Restrictions = { forbid_structs: bool, prefer_stmt: bool }
expr           = expr_bp(None, {forbid_structs: false, prefer_stmt: false}, 1)
expr_stmt(m)   = expr_bp(m,    {forbid_structs: false, prefer_stmt: true }, 1)   // statements, match-arm bodies
expr_no_struct = expr_bp(None, {forbid_structs: true,  prefer_stmt: false}, 1)   // if/while cond, match scrutinee, for iterable
expr_let(r)    = expr_bp(None, r, 5)                                            // RHS of a `let` expression
EXPR_FIRST = LHS_FIRST = ATOM_EXPR_FIRST ∪ { '&' '*' '!' '.' '-' '_' '#' }
ATOM_EXPR_FIRST = LITERAL_FIRST ∪ PATH_FIRST ∪ BUILTINS ∪ { '(' '{' '[' '|' 'async' 'break' 'const' 'continue' 'do' 'gen'
                  'for' 'if' 'let' 'loop' 'match' 'move' 'return' 'become' 'static' 'try' 'unsafe' 'while' 'yield' LIFETIME_IDENT }
```

**Edge cases**

- `forbid_structs` is *propagated* to binary and range RHS, prefix-operator operands, the prefix-range operand, the `let`
  scrutinee (`expr_let(p, r)`) and the record-literal decision in `path_expr`. It also suppresses the RHS of `..` and the
  value of `break` when the next token is `{`.
- It is *reset* (a fresh `expr()`) inside parentheses, tuples, arrays, call and method arguments, index brackets, blocks,
  record field values, match guards, closure bodies, and the operands of `return`, `yield`, `become`, `do yeet` and of a
  `break` whose value has started. For example, `if return S {} {}` is `if (return S{}) {}` and `match break S {} {}`
  breaks with a struct literal, in both parsers (t:break_ambiguity; v:RA+RC).
- **DIFF**: closure bodies reset `forbid_structs` in RA but not in rustc. `match || S {} { _ => {} }` gives a closure
  returning `S {}` in RA, while rustc parses `|| S` and then fails (v:RA+RC).
- `prefer_stmt` is set only by `expr_stmt` and is cleared for the RHS of every binary operator
  (t:binop_resets_statementness: `v = {1}&2;` is one assignment).
- `.` is in EXPR_FIRST only because of `..`/`..=` (prefix ranges). `_` is UNDERSCORE_EXPR (t:destructuring_assignment_wildcard_pat).
  `#` covers outer attributes on expressions.

#### `stmt(semicolon)`: statement (LET_STMT | item | EXPR_STMT | tail expression)

```
stmt(semi) = ';'                                                   // empty statement, no node
           | outer_attrs ( let_stmt(semi)                → LET_STMT   // &'let' | &('super' 'let')
                         | opt_item(is_in_extern = false)              // items, incl. macro_rules!, union, auto trait
                         | expr_stmt ';'?                → EXPR_STMT  // see rules below
                         | ⟨ERROR "expected expression, item or let statement"⟩ )
expr_block_contents = inner_attrs stmt(Required)*                  // until '}' or EOF
```

**Edge cases**

- Statement-level ambiguities are resolved by the first token(s): `union U {}` is an item and `union::f()` an expression;
  `macro_rules! m {}` is an item and `macro_rules!()` an expression; `default fn` is an item and `default.x` an expression;
  `static X: u8` is an item and `static || 1` a closure; `const X: u8` is an item, `const {}` a block and `const ||` an
  error (§R.5 `opt_item`); `async fn` is an item and `async {}`, `async move ||` are expressions; `unsafe fn` is an item and
  `unsafe {}` a block; `super let` is a statement and `super::x` a path (t:let_stmt; v:RA+RC).
- Macro calls in statement position are never items: they become `EXPR_STMT(MACRO_EXPR(MACRO_CALL))`, or a bare
  MACRO_EXPR tail when followed by `}` (v:RA). `ExpandTo` treats a MACRO_EXPR under EXPR_STMT/STMT_LIST as statements.
- Semicolon rules (`Semicolon::Required`): an expression followed by `}` is the tail expression and gets no EXPR_STMT node,
  even when block-like (`fn f() { if x {} }`). Otherwise the statement is wrapped in EXPR_STMT and `;` is optional when
  the expression is `BlockLike::Block` and required otherwise (t:no_semi_after_block, t:nocontentexpr). Items need no
  `;`, and `fn f() {};` adds an empty statement (t:nocontentexpr_after_item).
- `let x = 1 }` gives "expected SEMICOLON" (both reject) (v:RA+RC).
- Outer attributes are parsed before deciding. They attach to LET_STMT, to the item, or to the *leftmost operand* of the
  expression (§R.12.6). `fn f() { #[a] }` is an error (t!:attr_end_of_stmt_list).

#### `let_stmt(semicolon)` (inside LET_STMT), LET_ELSE

```
let_stmt = 'super'? 'let' pattern ( ascription )? ( '=' expr )? ( 'else' block_expr → LET_ELSE )? ';'
```

**Edge cases**

- `super let x = 1;` (UNSTABLE `super_let`, t:let_stmt; v:RA+RC). `let x;`, `let x: T;` and `let _ = 1;` are fine.
- The pattern is a top-level `pattern`, so `let A | B = x;` is accepted (**DIFF**, §R.11).
- let-else: if the initializer's last token is `}` (`loop {}`, `S { a }`, `|| {}`, `1 + {2}`, `m!{}`), RA reports
  "right curly brace `}` before `else` in a `let...else` statement not allowed" and still builds LET_ELSE. Wrapping in
  parentheses, `f({1})` or `x[{1}]` is fine. Both parsers agree on every case tried (t!:let_else_right_curly_brace,
  err/0049–0064; v:RA+RC).
- `let x = 1 else {};` (non-diverging else) is accepted by both parsers (v:RA+RC).

#### `current_op` (binding-power table)

| bp | operators (composites need joint chars, §R.2.3) | assoc. | node |
|---|---|---|---|
| 1 | `=` (not `=>`/`==`), `+=` `-=` `*=` `/=` `%=` `&=` `\|=` `^=` `<<=` `>>=` | right | BIN_EXPR |
| 2 | `..`, `..=` | left (RHS optional) | RANGE_EXPR |
| 3 | `\|\|` | left | BIN_EXPR |
| 4 | `&&` | left | BIN_EXPR |
| 5 | `==` `!=` `<` `<=` `>` `>=` | left (no chaining check) | BIN_EXPR |
| 6 | `\|` | left | BIN_EXPR |
| 7 | `^` | left | BIN_EXPR |
| 8 | `&` | left | BIN_EXPR |
| 9 | `<<` `>>` | left | BIN_EXPR |
| 10 | `+` `-` | left | BIN_EXPR |
| 11 | `*` `/` `%` | left | BIN_EXPR |
| 12 | `as` | (postfix type, loops) | CAST_EXPR |
| — | prefix `&` `&mut` `&raw (const\|mut)` `*` `!` `-`: operand parsed at bp 255 (postfix only) | | REF_EXPR / PREFIX_EXPR |
| — | `let` scrutinee parsed at bp 5 (binds tighter than `&&`/`\|\|`) | | LET_EXPR |

**Edge cases**

- Checking order inside a character class matters: `||` before `|=` before `|`, and `>>=` before `>>` before `>=`
  before `>` (and likewise for `<`).
- **DIFF**: comparison chains `a == b == c` and `a < b > c` parse as left-associative BIN_EXPRs without error, while rustc
  reports "comparison operators cannot be chained" (recovered) (v:RA+RC).
- **DIFF**: range chains `a..b..c` and `..a..b` parse (RANGE_EXPR nested left, or prefix range containing a range), while
  rustc rejects both (v:RA+RC).
- `a = b = c` and `a += b += c` nest to the right (ok/0028; v:RA+RC). `a + b = c += d * e = f` gives
  `(a + b) = (c += ((d * e) = f))` (ok/0028).
- Ranges: `x = a..b == c` is `x = (a..(b == c))`, `a || b..c` is `(a || b)..c`, and `..a + b` is `..(a + b)`
  (ok/0029; v:RA+RC).
- `as` binds tighter than every binary operator and looser than prefix operators: `-1 as u8` is `(-1) as u8`,
  `&x as *const T` is `(&x) as …` (t:as_precedence), and `a + b as u8` is `a + (b as u8)` (v:RA+RC).
  `0 as usize ..` is a RANGE_EXPR (ok/0060).

#### `expr_bp(m, r, bp)` → BIN_EXPR | RANGE_EXPR | CAST_EXPR | operand

```
expr_bp(r, bp) = outer_attrs lhs(r) ( op_with_bp≥bp rhs )*
rhs for '=' and compound assignment = expr_bp(r', bp)     // right assoc
rhs for other binary operators      = expr_bp(r', bp+1)   // left assoc;  r' = r with prefer_stmt = false
'as'                                = type_no_bounds       // CAST_EXPR, then continue the loop
'..' / '..='                        = expr_bp(r', 3)?      // RHS omitted iff !EXPR_FIRST, or '.' IDENT follows,
                                                           // or forbid_structs && '{' follows; the loop then stops
```

**Edge cases**

- When `prefer_stmt` holds and `lhs` returned a block-like expression *without postfix operators*, `expr_bp` returns
  immediately: `{1} & 2;` is a block statement followed by `&2` (t:stmt_bin_expr_ambiguity; §R.12.1).
- A half-open range ends the whole operator loop at that level, so the enclosing level continues: `w = a.. + b` parses as
  `(w = (a..)) + b`, and rustc builds exactly the same tree (v:RA+RC). `|| 1.. .method()` is a method call on the
  *closure*, `||(1..)` (t:closure_postfix_range_method_call; v:RA+RC).
- `for x in 0.. {}` and `while x.. {}` take `{` as the body (t:for_range_from; v:RA+RC). `x..=` without an end parses, and
  VAL reports "An inclusive range must have an end expression" (rustc rejects it while parsing) (v:RA+RC).
- **DIFF**: `#[x] ..b` (attribute on a prefix range) is accepted by RA, while rustc rejects it (v:RA+RC).

#### `lhs(r)` → REF_EXPR | PREFIX_EXPR | RANGE_EXPR | (postfix chain)

```
lhs = '&' ( @raw ('const' | 'mut') | @raw &IDENT | 'mut' )? expr_bp(r, 255)   → REF_EXPR
    | ( '*' | '!' | '-' ) expr_bp(r, 255)                                     → PREFIX_EXPR
    | ( '..=' | '..' ) expr_bp(r, 2)?                                          → RANGE_EXPR   // same omission rules as above
    | atom_expr postfix_expr
```

**Edge cases**

- `&raw const x`, `&raw mut x`; `&raw x` (raw re-tagged, no error: RECOVERY, **DIFF**); `&raw`, `&raw.0`, `&mut raw` keep
  the path `raw` (t:ref_expr; v:RA+RC).
- Prefix operators take postfix operators but not `as` or binary operators: `-x.foo()?` is `-((x.foo())?)` and `!x as u8` is
  `(!x) as u8`. `**&1`, `!!true`, `--1` and `&&x` nest (t:unary_expr; v:RA+RC).
- `..` alone is RangeFull (`xs[..]`, t:full_range_expr). `|| .. .method()` is a method call on the closure
  (t:closure_range_method_call).

#### `postfix_expr(lhs, blocklike, allow_calls)` (no own node), `postfix_dot_expr`

```
postfix_expr = ( call_expr     // '(' only if allow_calls
               | index_expr    // '[' only if allow_calls
               | postfix_dot_expr
               | try_expr )*
postfix_dot_expr = '.' name_ref_mod_path ( '(' | '::' ) … → method_call_expr
                 | '.' '(' …                              → method_call_expr  // RECOVERY: no name, error
                 | '.' 'await'                            → AWAIT_EXPR
                 | &('..' | '..=')                        → stop
                 | field_expr
```

**Edge cases**

- `allow_calls` is false only for the first postfix step after a block-like atom in statement position, so
  `while true {break}();` gives a WHILE statement plus `()`, and `loop {} [1]` gives a loop plus an array (both agree)
  (t:stmt_postfix_expr_ambiguity; v:RA+RC). `.`, `.await` and `?` are always allowed: `match x {}.foo();`, `{p}.x = 10;`,
  `{x}?;` and `if a {} else {}.foo()` continue the expression in both parsers (t:expression_after_block; v:RA+RC).
- `.await` requires the 2018+ keyword. In 2015 `x.await` is a field (v:RA+RC). **DIFF**: `x.await()` parses as a call of an
  AWAIT_EXPR, while rustc reports "incorrect use of `await`" (v:RA+RC). `await x` is an error in both.
- `x.self`, `x.Self`, `x.crate`, `x.super`, `x.self()`, `x.r#fn` are accepted by both; `x.async` by neither (v:RA+RC).
  **DIFF**: rustc's postfix `x.use` (UNSTABLE `ergonomic_clones`) is not supported (v:RA+RC).
- `x.0()` is a field access followed by a call (INT is not a method name) (t:method_call_expr).

#### `call_expr` → CALL_EXPR, `index_expr` → INDEX_EXPR, `try_expr` → TRY_EXPR, `arg_list` → ARG_LIST

```
call_expr  = lhs arg_list
arg_list   = delimited('(', ')', ',', EXPR_FIRST, expr)
index_expr = lhs '[' expr ']'
try_expr   = lhs '?'
```

**Edge cases**

- `f()(1)(1, 2,)`, `x[1][2]`, `x?.y?`, `x.await?` chain freely (t:call_expr, t:index_expr, t:try_expr; v:RA+RC).
  Arguments may carry attributes: `foo(#[attr] 92)` (t:arg_with_attr).
- `foo(a, , b)` wraps the extra comma in ERROR (t!:arg_list_recovery).

#### `method_call_expr` → METHOD_CALL_EXPR, `field_expr` → FIELD_EXPR

```
method_call_expr = lhs '.' name_ref_mod_path opt_generic_arg_list_expr? arg_list
field_expr       = lhs '.' ( name_ref_mod_path_or_index | FLOAT_NUMBER⟨split_float⟩ )
```

**Edge cases**

- A turbofish without an argument list (`x.f::<T>;`, `x.f::();`) gives "expected argument list" (both reject)
  (t!:method_call_missing_argument_list; v:RA+RC).
- `x.0::<T>()` is rejected by both (v:RA+RC). Float splitting is described in §R.2.5.

#### `cast_expr` → CAST_EXPR

```
cast_expr = lhs 'as' type_no_bounds
```

**Edge cases**

- `x as u8 as u16`, `x as fn() -> u8`, `x as _`, `x as !`, `x as impl A` (v:RA+RC). Postfix operators after a cast are
  not continued: `x as u8?`, `x as u8.f()` and `x as u8[0]` leave the postfix as a new, broken statement (both reject,
  rustc with "cast cannot be followed by …") (v:RA+RC).
- `x as usize < y` and `x as usize << y` are rejected by both, while `x as usize <= y` works (§R.2.3).

#### `path_expr(r)` → PATH_EXPR | RECORD_EXPR | MACRO_EXPR

```
path_expr = expr_path ( record_expr_field_list → RECORD_EXPR        // '{' only if !forbid_structs
                      | macro_call_after_excl → MACRO_CALL → MACRO_EXPR   // '!' but not '!='
                      | ε → PATH_EXPR )
```

**Edge cases**

- Struct literals are allowed after any path, including `<S>::T { x }`, `S::<u8> { x }` and `Self { x }` (t:record_lit;
  v:RA+RC).
- MACRO_EXPR returns the macro's BlockLike (`{…}` counts as Block). See §R.12.1 for the consequences.
- **DIFF**: `<T>::m!()` is accepted by RA, while rustc reports "macros cannot use qualified paths" (v:RA+RC).

#### `record_expr_field_list` → RECORD_EXPR_FIELD_LIST, RECORD_EXPR_FIELD

```
record_expr_field_list = '{' ( outer_attrs field ( ',' | &'}' ) )* '}'
field = (IDENT | INT_NUMBER)→NAME_REF ':' expr                 → RECORD_EXPR_FIELD
      | expr                     // &(IDENT | INT_NUMBER)       → RECORD_EXPR_FIELD   (shorthand)
      | '..' expr?               // base / defaults; a ',' after it → error, not consumed
```

**Edge cases**

- `S {}`, `S { x }`, `S { x, y: 32, }`, `S { x, ..Default::default() }`, `S { x, .. }`, `S { .. }`, `TupleStruct { 0: 1 }`,
  `S { #[cfg(test)] field: 1 }` (t:record_lit, t:struct_initializer_with_defaults,
  t:destructuring_assignment_struct_rest_pattern, t:record_literal_field_with_attr; v:RA+RC).
- **DIFF**: the shorthand form parses a whole expression, so `S { x.y }`, `S { x + 1 }` and `S { 0 }` are accepted with
  no error, while rustc requires an identifier (v:RA+RC). Fields starting with another token (`self`, a keyword) give
  "expected identifier" (both reject).
- `S { ..x, }` and `S { x: 1, ..d, y: 2 }` give "cannot use a comma after the base struct" without consuming the comma, so
  later fields still parse (RECOVERY, both reject) (t!:comma_after_functional_update_syntax; v:RA+RC).
- `S { 0x0: 1 }` and `S { 1u8: 2 }`: VAL "Tuple (struct) field access …". rustc accepts `0x0:` and rejects `1u8:` (v:RA+RC).
- `S { S::default() }`, `S { field ..x }` and `S { field = foo }` are RECOVERY (t!:record_literal_missing_ellipsis_recovery,
  t!:record_literal_before_ellipsis_recovery, t!:record_literal_field_eq_recovery).

#### `atom_expr(r)` (dispatch; returns BlockLike)

```
atom_expr = literal | builtin_expr | path_expr
          | tuple_expr | array_expr | if_expr | let_expr | '_' → UNDERSCORE_EXPR
          | loop_expr | while_expr | try_block_expr | match_expr | return_expr | become_expr | yield_expr
          | yeet_expr                                   // 'do' &@yeet
          | continue_expr | break_expr
          | label ( loop_expr | for_expr | while_expr | stmt_list → BLOCK_EXPR )      // LIFETIME_IDENT &':'
          | ( 'const' | 'unsafe' | 'async' | 'gen' ) stmt_list → BLOCK_EXPR           // &(kw '{')
          | 'async' 'gen' stmt_list | ( 'async' | 'gen' ) 'move' stmt_list | 'async' 'gen' 'move' stmt_list → BLOCK_EXPR
          | stmt_list → BLOCK_EXPR                                                     // '{'
          | closure_expr                                // 'const' | 'static' | 'async' | 'move' | '|' | 'for' &'<'
          | for_expr                                    // 'for'
literal = 'true' | 'false' | INT_NUMBER | FLOAT_NUMBER | BYTE | CHAR | STRING | BYTE_STRING | C_STRING   → LITERAL
```

**Edge cases**

- Effect blocks keep the keyword directly inside BLOCK_EXPR (no modifier node): `unsafe {}`, `const {}`, `async {}`,
  `async move {}` (t:effect_blocks), and in 2024 `gen {}`, `async gen {}`, `gen move {}`, `async gen move {}`
  (t:gen_blocks).
- Labels apply only to `loop`, `for`, `while` and plain blocks. `'a: unsafe {}` gives "expected a loop or block" in RA and
  "expected `while`, `for`, `loop` or `{` after a label" in rustc (both reject) (t:label, t:labeled_block,
  t!:misplaced_label_err; v:RA+RC). A lone `'a` is "expected expression".
- `'a: loop { break 'a 1 } + 1` in expression position is a binary expression (v:RA+RC). `break 'a: loop {}` is rejected
  by both (rustc asks for parentheses) (v:RA+RC).
- `do` without `yeet` and `box x` are errors ("expected expression"). rustc also rejects `box` expressions (v:RA+RC).
- `async x` enters `closure_expr` and fails with "expected `|`".

#### `tuple_expr` → TUPLE_EXPR | PAREN_EXPR, `array_expr` → ARRAY_EXPR

```
tuple_expr = '(' ( expr ( ',' expr )* ','? )? ')'      // PAREN_EXPR iff exactly one expr and no comma
array_expr = '[' ( expr ( ',' expr )* ','? | expr ';' expr )? ']'
```

**Edge cases**

- `()`, `(1)` (PAREN_EXPR), `(1,)`, `(#[a] 1)`, `[1; 2]`, `[1, 2,]`, `[]`, `[#[a] 1]` (t:tuple_expr, t:tuple_attrs,
  t:array_expr, t:array_attrs; v:RA+RC). `[1; 2; 3]` is rejected by both. `(,)` and `(a, , b)` are RECOVERY
  (t!:tuple_expr_empty_expr).

#### `closure_expr` → CLOSURE_EXPR

```
closure_expr = for_binder? 'const'? 'static'? 'async'? 'gen'? 'move'? param_list_closure
               ( opt_ret_type block_expr | expr )
```

**Edge cases**

- Accepted in expression position: `const || 1`, `static || 1`, `async || 1`, `async move || 1`, `static async move || 1`,
  `static move || 1`, `const move || 1`, `for<'a> async move || 1`, `async gen || 1`, `static gen || 1`
  (t:lambda_expr, t:closure_binder, t:const_closure; v:RA+RC). The modifier order is fixed: `async static ||` and
  `move async ||` are rejected by both (v:RA+RC).
- **DIFF**: `const async move || 1` is accepted by RA and rejected by rustc (v:RA+RC).
- **DIFF**: `gen || 1` / `gen move || 1` cannot start a closure in RA, because a closure must begin with
  `const`/`static`/`async`/`move`/`|`/`for`. rustc rejects them too, but differently ("expected expression, found reserved
  keyword `gen`"). rustc's `use ||` and `async use ||` closures (UNSTABLE `ergonomic_clones`) are not supported by RA
  (v:RA+RC).
- A return type forces a block body: `|| -> u8 1` is rejected by both, while `|| -> i32 { 92 }()` calls the closure
  (t:lambda_ret_block; v:RA+RC). The body is a full `expr`: `|| _ = 0` (t:closure_body_underscore_assignment), and
  `|a| |b| a + b` nests (v:RA+RC).
- `unsafe || {}` is not a closure (both reject) (v:RA+RC).

#### `if_expr` → IF_EXPR, `loop_expr` → LOOP_EXPR, `while_expr` → WHILE_EXPR, `for_expr` → FOR_EXPR, `label` → LABEL

```
if_expr    = 'if' expr_no_struct block_expr ( 'else' ( if_expr | block_expr ) )?
loop_expr  = label? 'loop' block_expr
while_expr = label? 'while' expr_no_struct block_expr
for_expr   = label? 'for' pattern 'in' expr_no_struct block_expr
label      = lifetime ':'
```

**Edge cases**

- `if { true } {}`, `while { true } {}`, `if S {}` (S is a path) (t:if_expr, t:while_expr). `if a {} else b;` is rejected
  by both (v:RA+RC).
- `for <T>::A in x {}` is read as a closure binder by both parsers (rejected). **DIFF**: `for <T as Tr>::A in x {}` is
  rejected by RA but accepted by rustc, whose binder lookahead is finer (v:RA+RC).
- Conditions can be let chains (§R.12.3).

#### `let_expr` → LET_EXPR

```
let_expr = 'let' pattern '=' expr_let(r)
```

**Edge cases**

- See §R.12.3.

#### `match_expr` → MATCH_EXPR, `match_arm_list` → MATCH_ARM_LIST, `match_arm` → MATCH_ARM, `match_guard` → MATCH_GUARD

```
match_expr     = 'match' expr_no_struct match_arm_list
match_arm_list = '{' inner_attrs ( match_arm | error_block | ','⟨ERROR⟩ )* '}'
match_arm      = outer_attrs pattern_top_r({'=', 'if'}) match_guard? '=>'
                 ( ','⟨error "expected expression"⟩ | expr_stmt ( ',' | &'}' | ⟨if Block⟩ ) )
match_guard    = 'if' expr                     // full expr: let chains and struct literals allowed
```

**Edge cases**

- Arm bodies use `expr_stmt`, so block-like bodies need no comma, and a block-like body *ends the arm*
  (t:match_arms_commas). Consequences:
  - `_ => {} - 1,` is rejected by both (in RA, `-1` is read as the next arm's pattern) (v:RA+RC).
  - **DIFF**: `_ => m! {} (),` gives arm `m!{}` plus a broken arm `()` in RA, while rustc calls the macro result
    ("braced macro calls do not end a match arm"). `_ => m!{} 1 => {}` is accepted by RA, while rustc requires a comma
    (v:RA+RC).
  - **DIFF**: `_ => async {} 1 => {}` is accepted by RA, while rustc requires a comma (async blocks are not block-like
    there) (v:RA+RC).
  - `_ => if a {} else {}.foo(),` continues with the method call in both parsers (v:RA+RC).
- Guards: `_ if let foo = bar && c =>`, `() if let Foo {} = Foo {} =>`, `_ if Test > Test{field: 0} =>`
  (t:match_guard, t:guard_let_struct, t:match_arm; v:RA+RC).
- Leading `|` and outer and inner attributes (t:match_arm, t:match_arms_outer_attributes,
  t:match_arms_inner_attribute). **DIFF**: arms without a body (never patterns, `match x { ! }`) are not supported
  (§R.11).

#### `block_expr` → BLOCK_EXPR, `stmt_list` → STMT_LIST

```
block_expr = stmt_list          // missing '{' → error "expected a block", no node
stmt_list  = '{' expr_block_contents '}'
```

**Edge cases**

- `block_expr` is the only body form for fns, closures with a return type, `if`/`else`/loops, `let … else`,
  `const {}` patterns and asm `label {}`.

#### `return_expr` → RETURN_EXPR, `become_expr` → BECOME_EXPR, `yield_expr` → YIELD_EXPR, `yeet_expr` → YEET_EXPR, `continue_expr` → CONTINUE_EXPR, `break_expr` → BREAK_EXPR

```
return_expr   = 'return' expr?                  // operand iff &EXPR_FIRST
become_expr   = 'become' expr                   // operand required
yield_expr    = 'yield' expr?
yeet_expr     = 'do' @yeet expr?
continue_expr = 'continue' lifetime?
break_expr    = 'break' lifetime? expr?         // no operand if forbid_structs && '{'
```

**Edge cases**

- `if break {}`, `while break {}`, `for i in break {}`, `match break {}` and `if break 'a {}` take `{` as the body
  (t:break_ambiguity; v:RA+RC). There is no such rule for `return`, `yield` or `do yeet`: `if return {}` takes `{}` as the
  return value and then lacks a block (both reject) (v:RA+RC).
- `return #[attr] 1` (t:return_attr). `become f()` (UNSTABLE `explicit_tail_calls`), `do yeet 1` (UNSTABLE `yeet_expr`),
  `yield` (UNSTABLE `coroutines`) (t:become_expr, t:yeet_expr, t:yield_expr; v:RA+RC).
- `break 'l 92`, `continue 'l` (t:break_expr, t:continue_expr).

#### `try_block_expr` → BLOCK_EXPR (with TRY_BLOCK_MODIFIER)

```
try_block_expr = ( 'try' ( @bikeshed type_ )? → TRY_BLOCK_MODIFIER ) stmt_list
```

**Edge cases**

- `try {}` and `try bikeshed T<U> {}` (UNSTABLE `try_blocks`, `try_blocks_heterogeneous`) (t:try_block_expr; v:RA+RC).
  2018+ only: in 2015, `try { x }` is the struct literal `try { x }` in both parsers (v:RA+RC).
- `try!(x)` in 2018+ gives BLOCK_EXPR(TRY_BLOCK_MODIFIER) with "expected a block", then `!(x)` (RECOVERY, §R.2.7).

#### `builtin_expr` → OFFSET_OF_EXPR | FORMAT_ARGS_EXPR | ASM_EXPR | INCLUDE_BYTES_EXPR | CFG_PRED_EXPR

```
builtin_expr = builtin_kw(offset_of) '(' type_ ',' '('? ( name_ref_mod_path_or_index ( '.' … )* ) ')'? ')'   → OFFSET_OF_EXPR
             | builtin_kw(format_args) '(' expr ( ',' ( ( name_any_identifier '=' )? expr → FORMAT_ARGS_ARG ) … )? ')'
             | builtin_kw(asm | global_asm | naked_asm) parse_asm_expr                                       → ASM_EXPR
             | builtin_kw(include_bytes)                                                                     → INCLUDE_BYTES_EXPR
             | builtin_kw(cfg) '(' cfg_predicate ','? ')'                                                    → CFG_PRED_EXPR
```

**Edge cases**

- These forms are RA-internal (§R.2.6). The `offset_of` field list may be wrapped in one extra pair of parentheses, which
  is a hack for MBE-wrapped `expr` fragments (t:offset_of_parens). `k#format_args("{type}", type=1)` treats `type=` as a
  named argument (`=` not followed by `=`) (t:format_args_named_arg_keyword).
- `k#include_bytes` takes no arguments (t:include_bytes).

#### `parse_asm_expr` → ASM_EXPR (and ASM_* children), `parse_options`, `parse_clobber_abi`, `parse_reg`

```
parse_asm_expr = '(' expr ( ',' asm_piece )* ','? ')'
asm_piece = outer_attrs ( @clobber_abi '(' ( STRING ( ',' STRING )* ','? )? ')'            → ASM_CLOBBER_ABI
                        | @options '(' ( asm_option ( ',' asm_option )* ','? )? ')'         → ASM_OPTIONS
                        | ( name_any_identifier '=' )? asm_operand                          → ASM_OPERAND_NAMED
                        | expr )                                // template string, only before the first operand
asm_operand = ( 'in' | @out | @lateout ) parse_reg expr→ASM_OPERAND_EXPR                    → ASM_REG_OPERAND
            | ( @inout | @inlateout ) parse_reg ( expr ( '=>' expr )? )→ASM_OPERAND_EXPR     → ASM_REG_OPERAND
            | @label block_expr                                                             → ASM_LABEL
            | 'const' expr                                                                  → ASM_CONST
            | @sym ( '(' type_path ')' | type_path )                                        → ASM_SYM
parse_reg   = '(' ( name_ref_mod_path | STRING )→ASM_REG_SPEC ')'
asm_option  = @pure | @nomem | @readonly | @preserves_flags | @noreturn | @nostack | @may_unwind | @att_syntax | @raw  → ASM_OPTION
```

**Edge cases**

- Template expressions are accepted only before the first operand, `options` or `clobber_abi` (`allow_templates`). Every
  operand is wrapped in ASM_OPERAND_NAMED, with or without a name, and the direction keyword is wrapped in ASM_DIR_SPEC. `out(reg) _` uses UNDERSCORE_EXPR (t:asm_expr, t:asm_kinds, t:asm_label,
  t:asm_sym_paren, t:asm_piece_attr; v:RA).
- Operand names may be keywords: `fn = const 0` (t:asm_keyword_name). `label crashy = { … }` is RECOVERY
  (t!:bad_asm_expr).

#### R.12.1 Block-like expressions at statement start (summary)

**Edge cases**

- In statement position (`expr_stmt`), an atom that is BLOCK_EXPR (any flavour), IF/WHILE/FOR/LOOP/MATCH, or a `{…}` macro
  call ends the expression unless a `.`/`?` postfix follows:
  - `{} - 1;` is a block plus `-1`; `{1} & 2` a block plus `&2`; `{1} * 2` a block plus a deref; `{1} || 2` a block plus a
    closure; `{1} .. 2` a block plus `..2`; `{1} < 2` a block plus a `<2…` qualified path (error); `if a {} else {} as u8`
    a stray `as` (error); `m!{} - 1` a macro plus `-1`. All of these agree with rustc (v:RA+RC).
  - `match x {}.foo() + 1`, `{x}?`, `{1}.0` and `m!{}.foo()` continue as one expression (v:RA+RC).
  - **DIFF**: `async {}` and `gen {}` blocks are block-like in RA but not in rustc (where `ExprKind::Gen` is not
    "complete"). `async {} - 1;` is two statements in RA and one binary expression in rustc, and
    `async {} let x = 1;` is accepted by RA but needs `;` in rustc (v:RA+RC).
  - `unsafe {}`, `const {}`, `try {}` and labeled blocks are block-like in both parsers (v:RA+RC).
- `m!() - 1` (parenthesized macro) is an ordinary binary expression (v:RA+RC).

#### R.12.2 Macro calls by position (summary)

| position | tree | delimiter rules |
|---|---|---|
| item lists (file, `mod`, impl, trait, extern, MacroItems) | MACRO_CALL (item) | `;` required unless `{…}` |
| statement | EXPR_STMT(MACRO_EXPR(MACRO_CALL)) or tail MACRO_EXPR | `{…}` is block-like |
| expression | MACRO_EXPR(MACRO_CALL) | any delimiter |
| type (incl. generic argument) | MACRO_TYPE(MACRO_CALL) | cannot be followed by `+` bounds |
| pattern (incl. range end) | MACRO_PAT(MACRO_CALL) | any delimiter |
| `macro_rules! name …` | MACRO_RULES | `;` required unless `{…}` |
| bounds (`T: m!()`) | ERROR (t!:type_bounds_macro_call_recovery) | — |

**Edge cases**

- The tree of a macro call is always a raw TOKEN_TREE. `asm!`, `format_args!`, `offset_of!`, `cfg!` and `include_bytes!`
  get structured trees only in RA's expansion output (`k#…` forms) (v:RA+RC).
- Macro paths are Mode::Expr paths (in items: use paths). `x!=y` is never a macro.

#### R.12.3 `let` expressions and let chains (summary)

**Edge cases**

- `let` is an ordinary atom, so LET_EXPR can appear in any expression position. The parser accepts it everywhere, and VAL
  ("`let` expressions are not supported here") allows it only under IF/WHILE/MATCH_GUARD through `&&` and parentheses.
  rustc rejects misplaced `let` while parsing (`let y = let x = 1;`, `if let x = 0..1 {}`, `if let x = a = b {}`) (both
  reject) (v:RA+RC).
- The scrutinee is parsed at bp 5, so `if let x = a && b` is `(let x = a) && b`, `if let x = a == b` is
  `let x = (a == b)`, `if let x = 0..1 {}` is `(let x = 0)..1` (VAL) and `if let x = a || b` is `(let x = a) || b` (VAL;
  rustc: "`||` operators are not supported in let chain conditions") (t:let_expr; v:RA+RC).
- **DIFF**: parenthesized lets `if (let x = 1) {}` and `while a && (let b = c) {}` pass both RA's parser and its validation
  (t:let_expr), while rustc rejects them (v:RA+RC).
- **DIFF**: let chains are accepted in every edition, while rustc rejects them before 2024 ("let chains are only allowed in
  Rust 2024 or later") (v:RA+RC).
- `if let A | B = x && let C = y && z {}` (v:RA+RC).

#### R.12.4 Range expressions (summary)

**Edge cases**

- Forms: `a..b`, `a..`, `..b`, `..`, `a..=b`, `..=b`. `a..=` parses but fails VAL. Ranges have the lowest binding power
  after assignment (bp 2), and an omitted RHS terminates the operator loop at that level (§R.12 `expr_bp`).
- In patterns, ranges are a different production with different end rules (§R.11 `pattern_single_r`).

#### R.12.5 Closures, labels, struct-literal restrictions (summary)

**Edge cases**

- Struct literals are forbidden directly in `if`/`while` conditions, `match` scrutinees and `for` iterables, including
  through binary/unary/range operators and `let` scrutinees: `if x == S {} {}`, `if !S {} {}`, `if let x = S {} {}` all
  use `{}` as the body. Parentheses, call arguments and indexing re-allow them (`if (S {}) {}`, `if x.f(S {}) {}`)
  (t:if_expr, t:match_expr; v:RA+RC). The closure-body difference is listed in §R.12.0.

#### R.12.6 Attributes on expressions and statements (summary)

**Edge cases**

- `expr_bp` parses `outer_attrs` first and then `extend_to`s the *operand* returned by `lhs`, so attributes attach to the
  leftmost unary/postfix operand, not to the binary expression: `#[a] x + y` gives `BIN_EXPR(PATH_EXPR(#[a] x) + y)` and
  `#[a] x.f() + y` gives `BIN_EXPR(METHOD_CALL_EXPR(#[a] x.f()) + y)`. rustc likewise attaches them to the LHS (v:RA+RC,
  rustc-dump debug).
- Attributes are accepted on RHS operands and operands of prefix operators (`a + #[x] b`, `- #[x] a`, `& #[x] a`), on
  arguments, tuple and array elements, record fields and values, closures, match arm bodies and `if` expressions
  (t:attr_on_expr_stmt, ok/0070_expr_attr_placement; v:RA+RC). The prefix-range exception is a **DIFF** (§R.12
  `expr_bp`).
- Statement attributes go on LET_STMT, on items, or on the expression as above (`#[C] #[D] {}` gives BLOCK_EXPR with two
  ATTRs) (t:attr_on_expr_stmt; v:RA+RC).

---

### R.13 Error recovery and validation

#### R.13.1 Mechanisms (`parser.rs`, `grammar.rs`)

```
expect(k)          = k | ⟨error "expected K"⟩                         // never consumes on failure
err_and_bump(msg)  = ANY → ERROR                                      // always consumes one token
err_recover(msg,S) = ⟨error⟩ if current ∈ S ∪ {'{', '}'} | ANY → ERROR
error_block        = '{' expr_block_contents '}' → ERROR               // items, fields, variants, arms, record-pattern fields
delimited          = stray separators → ERROR                         // §R.3
```

**Edge cases**

- `err_recover` never consumes `{` or `}`, so brace structure survives every recovery. `token_tree` repairs
  mismatched delimiters locally (§R.5).
- The parser has no backtracking or snapshots: every decision is made with at most 4 tokens of lookahead
  (`nth(0..=3)`), plus contextual-keyword and jointness bits. The only post-hoc restructuring is `precede`/`extend_to`
  (wrapping completed nodes) and the float split.
- A step limit (`PARSER_STEP_LIMIT`, 15M in release builds) panics on a stuck parser. Every loop makes progress by
  construction.

#### R.13.2 Recovery sets

| set | members | used by |
|---|---|---|
| ITEM_RECOVERY_SET | `fn struct enum impl trait const async unsafe extern static let mod pub crate use macro ;` | names of items, use trees, Use/Attr/Vis path segments |
| ITEM_PAREN_RECOVERY_SET | ITEM ∪ `(` | `fn` name |
| TYPE_RECOVERY_SET | `) ] } > , pub` | `type_` errors, Type path segments |
| PAT_RECOVERY_SET | `let if while loop match ) ] } , = &` | `atom_pat`, `ident_pat` name |
| match-arm pattern | `= if` | `pattern_top_r` in `match_arm` |
| EXPR_RECOVERY_SET | `( } ) ] ,` | `expr_bp` start; Expr path segments (∪ ITEM) |
| USE_TREE_LIST_RECOVERY_SET | `; , . IDENT` ∪ ITEM | nested use trees |
| GENERIC_ARG_RECOVERY_SET | `> ,` | `const_arg_expr`, missing assoc binding |

#### R.13.3 Accepted only on error paths (RECOVERY), consolidated

**Edge cases**

- `fn f() usize {}` (RET_TYPE without `->`). Stray `)`/`]`/`>` after a fn or closure return type (t!:fn_ret_recovery,
  t!:closure_ret_recovery).
- `let` at item level (ERROR(LET_STMT…), t!:top_level_let). `unsafe {}` at item level (t!:unsafe_block_in_mod).
  `pub` with no item (t!:pub_expr).
- `pub()` (t!:crate_visibility_empty_recover). `#![unsafe]` (t!:meta_recovery). `#[cfg(key = ident)]`
  (t!:key_ident_cfg_predicate).
- Record literals `S { a = 1 }`, `S { a ..b }`, `S { S::default() }`, `S { ..x, y }`; record pattern `S { a = p }`.
- `try!(x)` in 2018+. `x.(1)`. `'loop: impl` (t!:misplaced_label_err). `for<'a> &'a u8` (missing fn/path after the
  binder). Non-lifetime bounds on a lifetime parameter.
- `T: T![]` (ERROR inside TYPE_BOUND). `impl impl X {}` (t!:impl_type). `let … = {…} else {…}` (error, but LET_ELSE is
  built).
- **RECOVERY without any diagnostic** (the tree looks valid): `&raw x` (re-tagged `raw`). Leftover tokens in
  Pattern/Type/Expr/MetaItem top entries (bare ERROR node).

#### R.13.4 Validation errors (`crates/syntax/src/validation.rs`; not parse errors, but reported by `SourceFile::parse`)

| check | example accepted by the parser | rustc |
|---|---|---|
| inner attrs in non-statement blocks | `let _ = { #![a] 1 };` | accepts (**DIFF**) |
| numeric field names | `x.0u8`, `x.0x1`, `S { 0x0: 1 }` | rejects `0u8` while parsing, accepts `0x1` |
| `pub(ident)` | `pub(foo) struct S;` | parse error |
| unnecessary visibility | `impl Tr for S { pub fn f() {} }` (skipped if the impl has attributes) | later (E0449) |
| inclusive range without end | `a..=` | parse error |
| path keywords | `a::self::b`, `use crate::crate` | later |
| ambiguous `+` after `&`/`*`/fn-pointer return | `&dyn A + B`, `*const impl A + B`, `fn() -> dyn A + B` | parse error |
| trait object without trait | `dyn 'a`, `impl 'a + use<>` | later |
| `macro_rules!` with visibility | `pub macro_rules! m {}` | parse error |
| `const mut` | `const mut X: u8 = 1;` | parse error |
| `let` placement | `let y = let x = 1;`, `if let x = a || b` | parse error |
| literal escapes | (same checks as the lexer, unescaping) | lexer |

(v:RA+RC for every example row.)

---

### R.14 Index of RA/rustc differences (all verified with both oracles)

**Token layer**

1. Composite punctuation is assembled in the parser. `let ():::X = ();` parses in RA (`:` + `::X`) but not in rustc
   (lexed `::` `:`). `a<-b` is `a < -b` in RA, while rustc has an `<-` token and errors. (§R.2.3)
2. The lexer is edition-blind for unknown prefixes (`foo"x"` errors even in 2015), raw lifetimes (`'r#a` OK in 2015),
   C strings (`c"x"` OK in 2015). `r#self`/`r#crate` are accepted. `k#foo` (non-keyword) is ERROR. Unknown characters in
   macro input raise no error. (§R.2.1)
3. Float field names without a dot (`x.1e0`) give "illegal float literal". (§R.2.5)
4. The legacy `builtin # kw` and the RA-internal `k#asm`/`k#format_args`/`k#include_bytes`/`k#cfg` builtins are RA only.
   `k#type_ascribe`, `k#wrap_binder`, `k#unwrap_binder`, `k#field_of` and `k#view_type` are rustc only. (§R.2.6)

**Items**

5. The modifier bag is accepted on any item keyword (`async trait`, `extern "C" impl`, `const extern {}`, `safe trait`,
   `unsafe type`, `const static`, `impl(crate) fn`). (§R.5)
6. `default` must be the last modifier: `default const fn`, `default extern "C" fn` and `default const impl` are rejected,
   while `unsafe default fn` and `unsafe default impl` are accepted. `const auto trait` misparses. `async gen unsafe fn`
   is rejected. (§R.5)
7. `impl const Tr for S` is accepted (rustc now requires `const impl`). `impl !Tr {}`, `impl for<'a> Fn() for S`,
   `impl const !Tr` and `final trait` are accepted. `impl impl Tr`, `impl Tr for impl X`, `impl Tr for ..` and
   `impl(crate) {}` (as an impl block) are rejected. (§R.5)
8. `unsafe mod`, module-level `const {}` blocks, `pub` on variants, `safe fn` in impls, 2015 anonymous parameters and
   `use Self::X` are rejected by RA. `type const`, `mut(…)` after `unsafe`, `struct`/`static` inside impls, `struct` inside
   extern blocks and `macro m() []` are accepted by RA. (§R.5, §R.10)

**Types, bounds, generics**

9. `fn f() -> A + B` and `type A = ?Sized;` are rejected. `x as dyn A + B` and `<T as A + B>::X` are accepted.
   `<T as Self>` and `T: Self` are rejected. (§R.3, §R.6, §R.9)
10. Bound modifier combinations are not checked (`for<'a> ?A`, `~const ?A`, `async ?A`, `('a)`, `(use<'a>)` accepted).
    Negative bounds `!A` and unsafe binders are unsupported. `where impl A: B` is rejected. (§R.7, §R.9)
11. A multi-segment path as a const parameter default (`= i32::MAX`) is accepted. `fn(mut y: u8)` / `fn(&x: &u8)` pointer
    parameters are rejected. (§R.7, §R.10)

**Patterns**

12. Top-level or-patterns and a leading `|` are accepted in `let` statements and fn parameters. (§R.11)
13. `0..=`/`0...` without an end, `&0..=5`, `0..=m!()`, `S { .., }` and `S { .., a }` are accepted. (§R.11)
14. `box` patterns and const-block patterns are still parsed by RA (rustc removed both). `!pat` (NOT_NULL) takes any
    sub-pattern, while rustc's never patterns (`!` alone, arms without a body) and guard patterns are unsupported.
    (§R.11)

**Expressions and statements**

15. `async {}`/`gen {}` blocks are block-like (statement ends, `;` and arm comma optional). Braced macro calls end match
    arms (`_ => m!{} ()`), and no comma is needed after them. (§R.12.1, §R.12 `match_arm`)
16. Record-literal shorthand fields accept any expression starting with IDENT/INT (`S { x.y }`, `S { 0 }`). (§R.12
    `record_expr_field_list`)
17. `let` is accepted anywhere by the parser. Parenthesized lets in conditions pass validation, and let chains are
    accepted in all editions. (§R.12.3)
18. Comparison chains and range chains are accepted silently. `x.await()`, `#[x] ..b`, `const async move ||` and
    `<T>::m!()` are accepted. `x.use`, `use ||` closures and `for <T as Tr>::A in …` are rejected. Closure bodies inside
    conditions re-allow struct literals. (§R.12)

## Appendix D. Lexical grammar as implemented by rustc and rust-analyzer

Sources: rustc `bdf712ee8` — `compiler/rustc_lexer/src/lib.rs` (raw lexer, read in full),
`compiler/rustc_parse/src/lexer/{mod.rs,tokentrees.rs,unicode_chars.rs}` ("cooking"),
`compiler/rustc_ast/src/token.rs` (`Token::glue`, `break_two_token_op`), `compiler/rustc_span/src/lib.rs`
(`normalize_src`); rust-analyzer `37721d14` — `crates/parser/src/{lexed_str.rs,frontmatter.rs,shortcuts.rs,parser.rs}`,
`crates/parser/test_data/lexer/**`; Reference `src/{input-format,shebang,whitespace,comments,tokens,identifiers,keywords}.md`.
rust-analyzer depends on `ra-ap-rustc_lexer 0.180.0`, whose `lib.rs` is **byte-identical** to the rustc checkout,
so both implementations share the raw lexer; all differences come from the layers around it.

### Contents

1. Pipeline, notation, character classes
2. Input normalization (`normalize_src`): BOM, CRLF, NUL
3. `strip_shebang`
4. Frontmatter: `frontmatter`, `validate_frontmatter`, RA `ScriptSource::parse`
5. `advance_token` (dispatcher)
6. `whitespace`
7. Comments: `line_comment`, `block_comment`, `cook_doc_comment`
8. Identifiers: `ident_or_unknown_prefix`, `invalid_ident`, raw identifiers, `k#` forced keywords
9. Keywords per edition (rustc classes vs RA `SyntaxKind`s)
10. `lifetime_or_char`, `single_quoted_string`
11. Quoted literals: `double_quoted_string`, `c_or_byte_string`, `raw_double_quoted_string`, `cook_quoted`
12. Numbers: `number`, `eat_decimal_digits`, `eat_float_exponent`, `eat_literal_suffix`
13. Reserved syntax: `report_unknown_prefix`, `maybe_report_guarded_str`, edition splits
14. Trivia, spacing and gluing: `next_token_from_cursor`, `Lexer::bump`, `Token::glue`, RA `nth_at`
15. Unknown characters and RA `ERROR` tokens
16. Token kind mapping table (rustc_lexer → rustc → rust-analyzer)
17. Where errors are reported (lexer vs parser vs later)
18. DIFF summary

---

### 1. Pipeline, notation, character classes

rustc: `SourceFile::new` → `normalize_src` (§2) → `lex_token_trees` (`rustc_parse/src/lexer/mod.rs`):
`strip_shebang` (§3) → `Cursor::new(src, FrontmatterAllowed::{Yes|No})` → per token
`Cursor::advance_token` (raw `rustc_lexer::TokenKind`, never fails, errors are flags) →
`Lexer::next_token_from_cursor` "cooks" it into `rustc_ast::token::TokenKind` (interning, NFC, edition checks,
escape validation, diagnostics; drops whitespace/non-doc comments/frontmatter) → `Lexer::bump` glues adjacent
punctuation with `Token::glue` and computes `Spacing` → `lex_token_trees` builds delimited token trees
(unbalanced delimiters are lexer-level errors) → parser (may re-split glued tokens, §14).
`StripTokens::ShebangAndFrontmatter` is used for the crate root, out-of-line modules (`rustc_expand/src/module.rs`)
and `include!` in item position; `include!` in expression position and proc-macro `Literal::from_str` use
`StripTokens::Nothing` (no shebang, no frontmatter); `source_str_to_stream` (proc-macro `TokenStream::from_str`)
strips only the shebang.

rust-analyzer: `LexedStr::new(edition, text)` (`lexed_str.rs`): cargo's `ScriptSource::parse` (copied into
`frontmatter.rs`) decides SHEBANG/FRONTMATTER (§3, §4); then **re-creates** `rustc_lexer::tokenize(&text[offset..],
FrontmatterAllowed::No)` for every token and maps it with `Converter::extend_token`/`extend_literal` to a
`SyntaxKind`, attaching error strings. No normalization, no gluing: punctuation stays single-char; the parser glues
on demand (§14). `LexedStr::to_input` (`shortcuts.rs`) feeds the parser: trivia = `WHITESPACE | COMMENT` only
(`SyntaxKind::is_trivia`); doc comments, SHEBANG and FRONTMATTER are real tokens (doc comments are parsed as
`DOC_COMMENT` attributes, `grammar/attributes.rs`; SHEBANG/FRONTMATTER are eaten by `source_file`). IDENTs are
remapped to contextual keywords there.

Notation (shared notation plus): `'x'` a literal char; `U+XXXX` a code point; `[^ ...]` any char except;
`&x` / `!x` positive / negative lookahead (not consumed); `→ Kind` the produced raw `rustc_lexer::TokenKind`;
`EOF` end of input. `[v]` = verified with both `ra-dump lex` and `rustc-dump tokens` (almost all such examples are
also in `lexer-vectors.txt`); `[v:ra]`, `[v:rustc]` = verified with one oracle.

```
WS        = U+0009 | U+000A | U+000B | U+000C | U+000D | U+0020          // is_whitespace = Pattern_White_Space
          | U+0085 | U+200E | U+200F | U+2028 | U+2029
HWS       = U+0009 | U+0020                                              // is_horizontal_whitespace
ID_START  = '_' | XID_Start          ID_CONT = XID_Continue              // is_id_start / is_id_continue (unicode-ident, Unicode 18.0)
EMOJI     = non-ASCII char with the Unicode Emoji property                 // is_emoji: !c.is_ascii() && c.is_emoji_char()
DEC       = '0'..'9'                 HEX = DEC | 'a'..'f' | 'A'..'F'
PUNCT1    = ';' ',' '.' '(' ')' '{' '}' '[' ']' '@' '#' '~' '?' ':' '$' '=' '!' '<' '>' '-' '&' '|' '+' '*' '^' '%'   // '/' handled separately
```

### 2. Input normalization — `normalize_src` (`rustc_span/src/lib.rs`)

```
normalize_src = remove_bom normalize_newlines     // before lexing; spans keep a NormalizedPos map to original offsets
remove_bom        = U+FEFF at offset 0 is dropped (only there)
normalize_newlines = every "\r\n" -> "\n" (single pass); lone '\r' kept
```
- **Edge cases**
  - DIFF: rust-analyzer's parser crate does neither. A leading BOM is an `ERROR` token in RA, nothing in rustc:
    `\ufefffn f(){}` → RA `ERROR FN_KW …`, rustc `Ident Ident …` [v]. (RA's LSP layer normalizes line endings in
    `rust-analyzer/src/line_index.rs::LineEndings::normalize`; there is no BOM handling anywhere in RA.)
  - A BOM anywhere else is an unknown char in both: `a\ufeffb` → `IDENT ERROR IDENT` / rustc error `unknown start
    of token: \u{feff}` [v].
  - CRLF is plain whitespace for RA (`WHITESPACE "\r\n"`); the difference becomes visible inside tokens: `/// a\r\n`
    — RA's OUTER_DOC_COMMENT text includes `\r` (no error), rustc sees `/// a` [v]; `"a\\\r\nb"` (backslash CRLF) —
    rustc: string continuation, OK; RA: `unknown character escape` (backslash followed by CR) [v].
  - Lone CR is whitespace (in `WS`) for both: `a\rb` → two idents [v]. Inside literals/doc comments it is an error
    only in rustc (§7, §11).
  - NUL (`U+0000`) is not whitespace: `a\x00b` → RA `IDENT ERROR IDENT`, rustc error `unknown start of token: \u{0}`
    [v]; a NUL inside a string/comment is fine, inside a C string it is an error (§11). The raw lexer uses `'\0'` as its
    EOF sentinel but always double-checks `is_eof()`, so real NULs are never mistaken for EOF.
  - Input must be UTF-8; invalid files are rejected before lexing (`tests/ui/parser/utf16-le-without-bom.rs`);
    `ra-dump`/`rustc-dump` skip non-UTF-8 input.

### 3. `strip_shebang` (`rustc_lexer/src/lib.rs`) and RA's copy (`frontmatter.rs`)

```
strip_shebang    = &BOF '#' '!' !(shebang_trivia* '[') [^'\n']*        // returns 2 + len of rest of first line (lines(): excludes "\n" and a "\r" before it)
shebang_trivia   = Whitespace | LineComment{doc_style: None} | BlockComment{doc_style: None, terminated: any}
                                                                      // decided by running tokenize() on the rest of the FILE
// RA, LexedStr::new: if cargo ScriptSource::parse(text) is Ok -> SHEBANG = cargo strip_shebang span, which is
//   '#' '!' (rest.trim_start() does not start with '[') ... up to and INCLUDING the first '\n'
// else (frontmatter error) -> SHEBANG = rustc_lexer::strip_shebang length (no '\n')
```
rustc removes the shebang text before creating the cursor (it never becomes a token); RA emits `SHEBANG`, eaten by
`source_file` before `FRONTMATTER`.
- **Edge cases**
  - `#!` must be at offset 0: `\n#!/bin/sh`, ` #!/bin/sh` → `POUND BANG SLASH IDENT …` [v]
    (`tests/ui/parser/shebang/shebang-must-start-file.rs`).
  - `#![allow(x)]`, `#!    [allow(x)]`, `#!\n[allow(x)]` are inner attributes, not shebangs, in both [v]
    (`rustc_lexer/src/tests.rs::test_valid_shebang`).
  - `#!` alone or `#!\nfn f(){}` is a shebang (`SHEBANG "#!\n"` in RA) [v]; `#!/*` (unterminated comment-looking) is a
    shebang in both [v]; `#! /*! doc */ [allow(x)]` is a shebang in both (doc comments are not skipped) [v].
  - DIFF: rustc skips non-doc comments when looking for `[`, cargo/RA only skips whitespace (`str::trim_start`):
    `#! /* c */ [allow(x)]` → RA `SHEBANG`, rustc inner attribute; `#! // c\n[allow(x)]` → RA `SHEBANG "#! // c\n"`
    then `L_BRACK …` [v]. Real test: `tests/ui/parser/shebang/sneaky-attrib.rs` (`#!//bin/bash` + comments + `[allow…]`)
    is `ok` for rustc and 6 errors for RA [v].
  - DIFF: the two whitespace sets differ: cargo's `trim_start` uses Unicode `White_Space`. `#!\u200e[a]` (LRM is
    Pattern_White_Space only) → RA `SHEBANG`, rustc attribute; `#!\u00a0[allow(x)]` (NBSP is White_Space only) → RA
    `POUND BANG ERROR L_BRACK …`, rustc: whole line is a shebang, no tokens [v].
  - DIFF: rustc strips the BOM first, so `\ufeff#!/bin/sh\n…` has a shebang; RA: `ERROR POUND BANG SLASH …` [v].
  - RA SHEBANG length depends on the path: `#!/bin/sh\nfn f(){}` → `SHEBANG "#!/bin/sh\n"` (cargo path, includes LF;
    also includes `\r\n`), but `#!/bin/sh\n-1` (cargo rejects 1–2 leading dashes as a broken fence) → `SHEBANG
    "#!/bin/sh"` + `WHITESPACE "\n"` (rustc_lexer fallback) [v:ra].
  - A block comment spanning lines makes the shebang end at the first LF anyway: `#! /* a\nb */ /bin/sh` → shebang is
    `#! /* a`, then `b * / / bin …` are tokens (both) [v] (`tests.rs::test_valid_shebang`: `Some(10)`).

### 4. Frontmatter (UNSTABLE `frontmatter`, gated in `validate_frontmatter`)

rustc raw lexer (only while `FrontmatterAllowed::Yes`, i.e. until the first non-`Whitespace` token of the
shebang-stripped file):
```
frontmatter(has_invalid_preceding_whitespace) =       // entered from advance_token: '-' &'--', or WS+ &'---' (last WS char != '\n')
    '-'{3,} HWS* infostring? HWS* &'\n'?              // invalid_infostring = (next char != '\n'); EOF also counts as invalid
    ( body '\n' '-'{n,} [^'\n']*                      // closing: first "\n" + n dashes (n = opening length); rest of that line is eaten
    | recovery )                                      // no closing: up to "\n---" (that line included), else before "\nuse ", "\n//!",
                                                      //   "\n#![", else a line with only HWS before "---", else to EOF
infostring  = ID_START (ID_CONT | '-' | '.')*         // e.g. `cargo`, `Cargo.toml`, `_x`
→ Frontmatter{has_invalid_preceding_whitespace, invalid_infostring}
```
`validate_frontmatter` (cooking; token is then dropped like whitespace) reports: invalid preceding whitespace,
invalid infostring, bare CR in the body, unclosed, whitespace before the closing fence, closing length ≠ opening,
more than 255 dashes, non-whitespace after the closing dashes.

rust-analyzer: the `rustc_lexer::TokenKind::Frontmatter` arm in `extend_token` is dead code (RA always tokenizes
with `FrontmatterAllowed::No`). Instead:
```
ScriptSource::parse (cargo) = shebang? ws_lines? '-'{3,} [^'\n']* '\n' body? '\n' '-'{n} HWS* ('\r'? '\n' | EOF)
                              // any infostring accepted; ws_lines = whitespace up to the LAST '\n' before the fence
FRONTMATTER token = from end of SHEBANG (or 0) to the start of content, i.e. leading blank lines + fences + body
                    + the newline after the closing fence; emitted only if parse() is Ok and found a fence
```
Any cargo error (1–2 dashes, unclosed, closing fence shorter/longer, extra text after close, a second fence after
blank lines) → no FRONTMATTER and no SHEBANG-with-LF; the dashes are lexed as `MINUS` tokens.
- **Edge cases**
  - Happy path: `---\nx\n---\nfn f(){}` → RA `FRONTMATTER FN_KW …`, rustc `Ident Ident …` [v]; `---\n---\n` (empty) and
    `----\nx\n----\n` (4 dashes) are valid in both [v]. RA test `ok/frontmatter.rs`, `ok/shebang_frontmatter.rs`;
    rustc `rustc_lexer/src/tests.rs::frontmatter_allowed`, `tests/ui/frontmatter/*`.
  - Leading blank lines are allowed and belong to RA's token: `\n\n---\nx\n---\n` → `FRONTMATTER "\n\n---\nx\n---\n"`
    (rustc: separate Whitespace) [v].
  - After a shebang: `#!/bin/sh\n---\nx\n---\nfn f(){}` → `SHEBANG FRONTMATTER FN_KW …` [v]. After any other token
    (comment, attribute) it is not a frontmatter: `// c\n---\nx\n---\n` → `COMMENT MINUS MINUS MINUS IDENT …` in both,
    rustc lexes `Minus` tokens without lexer error (parser then fails) [v].
  - Infostring: `---Cargo.toml`, `--- cargo ` OK in both [v]. DIFF: `---cargo,x`, `---cargo toml`, `---.toml`, `---1x`
    → RA `FRONTMATTER` without error; rustc `invalid infostring for frontmatter` [v] (`infostring-comma.rs`,
    `infostring-space.rs`, `infostring-dot-leading.rs`).
  - DIFF (recovery): `  ---\nx\n---\n` (indented opening) → RA `MINUS…`, rustc frontmatter + `invalid preceding
    whitespace for frontmatter opening`; `----\nx\n---\n` → RA `MINUS…`, rustc `frontmatter close does not match the
    opening`; `---\nx\n--- y\n` → `extra characters after frontmatter close are not allowed`; `---\nx\n  ---\n` →
    `invalid preceding whitespace for frontmatter close` [v].
  - Unclosed: `---\nx\nfn f(){}` → RA `MINUS MINUS MINUS IDENT FN_KW …`; rustc: token swallows everything, fatal-like
    `unclosed frontmatter` with no tokens; `---\nx\nuse a;` → rustc recovers before `use` (`Ident Ident Semi` + error) [v].
  - `---` alone: RA `MINUS MINUS MINUS`; rustc `invalid infostring` + `unclosed frontmatter` [v].
  - Two fences: `---\nx\n---\n---\ny\n---\n` → RA: cargo error "only one frontmatter is supported", so *both* blocks are
    `MINUS…` tokens; rustc: first is a frontmatter, second is `Minus` tokens [v].
  - DIFF: bare CR in the body `---\nx\ry\n---\n` → rustc `bare CR not allowed in frontmatter`, RA OK [v].
  - `--x`, `-1` at file start: not fences (`-` needs `--` after it; the whitespace path needs `---`) → `MINUS …` [v].
  - Frontmatter is never recognized in `include!` expression context or proc-macro strings (`StripTokens::Nothing`):
    there `---` is three `Minus`.

### 5. `advance_token` (`Cursor::advance_token`, `rustc_lexer/src/lib.rs`)

```
advance_token =
    WS+ &'---'                         frontmatter(true)     // FrontmatterAllowed::Yes and last WS char != '\n'
  | WS+                                → Whitespace          // (same arm when frontmatter allowed)
  | '-' &'--'                          frontmatter(false)    // FrontmatterAllowed::Yes
  | '/' '/' line_comment | '/' '*' block_comment | '/' → Slash
  | WS whitespace
  | 'r' '#' &ID_START eat_identifier   → RawIdent            // "raw_ident" is inlined here
  | 'r' &('#' | '"') raw_double_quoted_string(1) eat_literal_suffix?   → Literal{RawStr}   // suffix only if Ok
  | 'r' ident_or_unknown_prefix
  | 'k' '#' &ID_START eat_identifier   → ForcedKeywordIdent
  | 'k' ident_or_unknown_prefix
  | 'b' c_or_byte_string(Byte, ByteStr, RawByteStr)
  | 'c' c_or_byte_string(-, CStr, RawCStr)
  | ID_START ident_or_unknown_prefix
  | DEC number eat_literal_suffix      → Literal{Int | Float}
  | '#' ('"' | '#')                    → GuardedStrPrefix    // exactly 2 chars; cooking decides (§13)
  | PUNCT1                             → Semi | Comma | Dot | OpenParen | … | Percent
  | '\'' lifetime_or_char
  | '"' double_quoted_string eat_literal_suffix?   → Literal{Str}         // suffix only if terminated
  | EMOJI invalid_ident                → InvalidIdent
  | ANY                                → Unknown             // one char per token
// after any non-Whitespace token: frontmatter_allowed = No
```
- **Edge cases**
  - Longest-match is *not* the rule; the dispatch is by first char with bounded lookahead (`first`, `second`,
    `third`). E.g. `r#1` is a broken raw string, not `r` `#` `1`: RA `STRING!` / rustc fatal `found invalid character;
    only # is allowed in raw string delimitation: 1` [v]; `r#` at EOF likewise (bad char reported as `\u{0}`) [v].
  - Every punctuation char is its own token (no `==`, `::` …); gluing is a later layer in both compilers (§14).
  - `_` is lexed by the `ID_START` arm → `Ident` (RA maps text `_` to `UNDERSCORE`, §8).
  - Uppercase prefixes are not literal prefixes: `R"x"`, `B"x"`, `bR"x"`, `Br"x"` → unknown prefix (§13) [v].

### 6. `whitespace`

```
whitespace = WS*        → Whitespace     // first WS char already eaten
```
- **Edge cases**
  - The full set (tab, LF, VT, FF, CR, space, NEL U+0085, LRM U+200E, RLM U+200F, LS U+2028, PS U+2029) separates
    tokens in both: `a\u0085b`, `a\u2028b\u2029c`, `a\u200eb\u200fc`, `a\x0bb\x0cc` → idents only [v]
    (`tests/ui/lexer/unicode-pattern-white-space.rs`). RA test `ok/whitespace.rs`.
  - Unicode spaces outside Pattern_White_Space are *not* whitespace: NBSP U+00A0, U+2000–U+200A, U+202F, U+205F,
    U+3000, ZWSP U+200B, WJ U+2060, SHY U+00AD → `Unknown` (§15) [v].
  - RA makes one `WHITESPACE` token per run, including CR LF; only WHITESPACE and COMMENT are parser trivia.

### 7. Comments — `line_comment`, `block_comment`; cooking `cook_doc_comment`

```
line_comment  = '/' '/' doc? [^'\n']*                 // stops before '\n' (a '\r' before it stays inside)
              doc: '/' !'/' → Outer  |  '!' → Inner   // "///x" outer, "////x" plain, "//!x" inner (also "//!!", "///!")
block_comment = '/' '*' doc? ( '/' '*' nest | '*' '/' unnest | ANY )*      // depth counter, ends when depth == 0
              doc: '*' ![*/] → Outer  |  '!' → Inner  // "/**x" outer, "/***", "/**/" plain, "/*!" inner (also "/*!*/", "/**!*/")
→ LineComment{doc_style} | BlockComment{doc_style, terminated}
// RA: doc_style None → COMMENT, Outer → OUTER_DOC_COMMENT, Inner → INNER_DOC_COMMENT (+ error if !terminated)
// rustc: non-doc comments are dropped (spacing Alone); doc → DocComment(Line|Block, Outer|Inner, text without the
//        3-char opener and the 2-char "*/"); unterminated block comment = fatal error E0758
```
- **Edge cases**
  - Doc classification [v] (`tests.rs::comment_flavors`, RA `ok/single_line_comments.rs`, `ok/block_comment.rs`):
    `/// a`, `///! a`, `/** a */`, `/**!*/` outer; `//! a`, `//!! a`, `/*! a */`, `/*!*/` inner; `//`, `//// a`,
    `/**/`, `/***/`, `/*** a */` plain. Empty `///` and `//!` are doc comments [v].
  - Nesting: `/* /* */ */x` is one comment then `x` [v] (`tests.rs::nested_block_comments`). `/* */ */x` →
    comment, `*`, `/`, `x` [v]. `/*/x` is unterminated (the `/` after `/*` does not start a nested comment) [v];
    `/*/ */` is fine.
  - Unterminated: `/* /* */x` → RA `COMMENT` + `Missing trailing */ symbols…`; rustc fatal `unterminated block
    comment` (no tokens) [v] (`tests/ui/lexer/unterminated-nested-comment.rs`, RA `err/unclosed_*block_comment*`).
    The comment runs to EOF, so everything after is swallowed.
  - Doc comments may nest any comment kind: `/** /* */x` is an unterminated *doc* comment (`unterminated block
    doc-comment`) [v].
  - DIFF: bare CR in doc comments is a rustc lexer error, accepted by RA: `/// a\rb` → `bare CR not allowed in
    doc-comment`; `/** a\rb */` → `… in block doc-comment` [v] (`lex-bare-cr-string-literal-doc-comment.rs`). CR in
    non-doc comments is fine in both (`// a\rb`, `lex-bare-cr-nondoc-comment.rs`) [v].
  - DIFF (parser side): doc comments are tokens, not trivia, in both; RA's parser accepts them only where outer/inner
    attributes may appear (`grammar/attributes.rs`), rustc likewise (`fn f() { /// doc\n }` → both error) [v].
  - A comment between punctuation breaks gluing in both: `-/**/-` → two `Minus`; RA `MINUS COMMENT MINUS` [v].
  - Bidi controls (U+202A–U+202E, U+2066–U+2069) inside comments/doc comments/literals only trigger deny-by-default
    lints `text_direction_codepoint_in_comment/literal` (buffered, not visible in rustc-dump); outside they are
    `Unknown` [v].

### 8. Identifiers

```
ident_or_unknown_prefix(already_invalid) = ID_CONT*        // ID_START already eaten
      ( &('#' | '"' | '\'')   → UnknownPrefix              // only the identifier; the '#', '"', '\'' is the next token
      | &EMOJI invalid_ident  → InvalidIdent
      |                       → Ident )
invalid_ident  = (ID_CONT | EMOJI)*                        → InvalidIdent
eat_identifier = ID_START ID_CONT* | ε                     // used by raw idents, k#, literal suffixes; accepts "_"
raw identifier = 'r' '#' ID_START ID_CONT*                 → RawIdent            // emoji never continue a raw ident
forced keyword = 'k' '#' ID_START ID_CONT*                 → ForcedKeywordIdent  // UNSTABLE forced_keywords, 2021+
```
Cooking (`next_token_from_cursor`): `Ident` → `Ident(nfc_normalize(text), Normal)`; `RawIdent` →
`Ident(nfc(text[2..]), Raw)` + error ``x` cannot be a raw identifier`` unless `Symbol::can_be_raw` (false for `_`,
`crate`, `self`, `Self`, `super`, `{{root}}`, `$crate`, empty); `ForcedKeywordIdent` → edition ≥ 2021:
`Ident(nfc(text[2..]), ForcedKeyword)` (gated), edition < 2021: rewind so only `k` was consumed → `Ident(k)` +
lint `rust_2021_prefixes_incompatible_syntax`; `InvalidIdent` → `Ident(nfc, Normal)` recorded in
`bad_unicode_identifiers` (error "identifiers cannot contain emoji" emitted later in `rustc_interface::passes`), except
a *single-char* InvalidIdent that is in the confusables table `UNICODE_ARRAY` (e.g. `➖`) goes to the `Unknown`
path (§15).
rust-analyzer (`extend_token`): `Ident` with text `_` → `UNDERSCORE`; other `Ident` →
`SyntaxKind::from_keyword(text, edition)` or `IDENT`; `RawIdent` → `IDENT` (no check); `InvalidIdent` → `IDENT` +
"Ident contains invalid characters"; `UnknownPrefix` → `IDENT` + "unknown literal prefix" (all editions; text
`builtin` exempt); `ForcedKeywordIdent`: edition < 2021 → split, only `k` → `IDENT`, rest re-lexed; `k#_` →
`UNDERSCORE`; else `SyntaxKind::from_any_keyword(text[2..])` (any strict/reserved/edition/contextual keyword, edition
ignored) or `ERROR` + "invalid forced keyword".
- **Edge cases**
  - `_` → RA `UNDERSCORE`, rustc `Ident(_)` (a keyword symbol); `__`, `_a`, `a_1` are identifiers [v]. RA test
    `ok/ident.rs`.
  - Unicode: `Москва 東京` OK [v]; a combining mark cannot start a token: `\u0300a` → `ERROR IDENT` / `unknown start of
    token: \u{300}` [v]; non-ASCII digits are XID_Continue but not XID_Start: `٣` → `ERROR`, `a٣` → `IDENT` [v].
    Invisible XID_Start letters are identifiers: `\u3164` (Hangul filler) → `IDENT` [v].
  - ZWJ/ZWNJ (U+200D, U+200C) continue identifiers in both (`a\u200db` → one `IDENT`) [v]; rustc only lints
    `uncommon_codepoints` (`tests/ui/lexer/zero-width-in-ident.rs`). The Reference (`ident.zero-width-chars`) still says
    they are not allowed — outdated since Unicode 15.1.
  - NFC: rustc normalizes ident/raw ident/lifetime symbols (`e\u0301` → `é`, Kelvin sign U+212A → ASCII `K`); RA keeps
    the source text (`IDENT "e\u{301}"`) and does not normalize anywhere (no `unicode-normalization` dependency)
    [v:rustc tokens, v:ra lex]. Token boundaries are unaffected. No identifier NFC-normalizes to a keyword.
  - Emoji (`is_emoji`: non-ASCII with Emoji property, so `©`, `™`, `‼`, `↔` count; ASCII `#`, `*`, digits do not):
    `a🦀`, `🦀a`, `©` → RA `IDENT!`; rustc `Ident` with no parse error (reported after parsing) [v]
    (`tests/ui/lexer/lex-emoji-identifiers.rs`). `1🦀` → `INT_NUMBER IDENT!` (emoji is not a suffix start) [v].
  - Keycap sequences: `1\ufe0f\u20e3` → `INT_NUMBER ERROR ERROR` (VS16 and U+20E3 are not emoji chars by themselves; rustc substitutes nothing) [v].
  - DIFF: single confusable emoji is substituted by rustc: `a ➖ b` → rustc `Ident Minus Ident` + `unknown start of
    token: \u{2796}`; RA `IDENT IDENT! IDENT`. Inside an identifier (`a➖b`) or doubled (`➖➖`) it stays an
    InvalidIdent in both [v].
  - Raw identifiers: `r#fn r#foo r#union` → `IDENT`×3 / `Ident/raw` [v] (RA `ok/raw_ident.rs`); edition-independent
    (`r#async` in 2015 OK) [v]; `r#a#b` → `IDENT POUND IDENT` [v]; `r#a🦀` → `IDENT IDENT!` [v].
  - DIFF: `r#_`, `r#crate`, `r#self`, `r#super`, `r#Self` → rustc lexer error (``_` cannot be a raw identifier``, also
    inside macro input: `m!(r#_)` errors) but still `Ident/raw`; RA `IDENT`, no error anywhere (`fn r#_() {}` is `ok`
    for RA) [v].
  - `r#` followed by a non-ID_START char is a raw *string* attempt (§11): `r# x` → RA `STRING! IDENT` (the bad char is
    consumed into the STRING token) / rustc fatal [v].
  - `k#`: `k#fn` → 2018 `IDENT POUND FN_KW` / `Ident Pound Ident`; 2021 `FN_KW` / `Ident/forced` [v] (RA
    `ok/forced_keywords*.rs`); `k#_` 2021 → `UNDERSCORE` / `Ident/forced` [v]; contextual keywords are produced
    directly by RA's *lexer*: `k#union k#dyn k#crate` → `UNION_KW DYN_KW CRATE_KW` [v].
  - DIFF: `k#foo` (not a keyword) → RA `ERROR!` ("invalid forced keyword", RA `err/forced_keywords.rs`); rustc
    `Ident/forced`, no lexer error; its parser never accepts it as an identifier (`ident_of_kind_is_reserved` is
    always true for ForcedKeyword: `fn f() { k#foo; }` → `expected expression, found k#foo`) [v].
  - `k#` / `k#1` (no ID_START) → unknown prefix `k` + `POUND` … (§13) [v].

### 9. Keywords per edition

rustc never distinguishes keywords at token level (`Ident(sym)`; checks like `Token::is_keyword`, `is_reserved_ident`
happen in the parser; edition taken from the token span). RA's lexer maps strict, reserved and edition keywords to
`*_KW` kinds (`from_keyword`), keeps weak keywords as `IDENT` and remaps them in `to_input`/`bump_remap`
(`from_contextual_keyword`).

| class (rustc `symbol.rs` predicate) | words | RA raw lexer |
|---|---|---|
| special (`is_special`) | `_` (`$crate`, `{{root}}` only internal) | `UNDERSCORE` |
| used, always (`is_used_keyword_always`) | `as break const continue crate else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while` | `AS_KW … WHILE_KW` (`self` `SELF_KW`, `Self` `SELF_TYPE_KW`) |
| unused/reserved, always | `abstract become box do final macro override priv typeof unsized virtual yield` | `ABSTRACT_KW … YIELD_KW` (lexed as keywords) |
| used, ≥ 2018 | `async await dyn` | `ASYNC_KW AWAIT_KW DYN_KW` from 2018; `IDENT` in 2015 (`dyn` contextual `DYN_KW` in 2015) |
| reserved, ≥ 2018 / ≥ 2024 | `try` / `gen` | `TRY_KW` from 2018 / `GEN_KW` from 2024; else `IDENT` |
| lifetime keywords | `'static` `'_` | `LIFETIME_IDENT` |
| weak (`is_weak`) | `auto catch contract_ensures contract_requires default deref field_of macro_rules offset_of pattern_type pin raw reuse safe type_ascribe union unwrap_binder view_type wrap_binder yeet` | `IDENT` |
| RA contextual (parser remap) | `asm att_syntax auto bikeshed builtin cfg cfg_attr clobber_abi default deref dyn(2015) format_args global_asm include_bytes inlateout inout is label lateout macro_rules may_unwind naked_asm nomem noreturn nostack null offset_of options out pattern_type preserves_flags pure raw readonly safe sym union yeet` | `IDENT` → `*_KW` in parser |

- **Edge cases**
  - Edition table verified: `async await dyn try gen` → 2015 `IDENT`×5; 2018/2021 `ASYNC_KW AWAIT_KW DYN_KW TRY_KW
    IDENT`; 2024 … `GEN_KW` [v]; `fn try() {}` errors from 2018, `fn gen() {}` from 2024, `fn yield() {}` in all
    editions, `fn union()`, `fn raw()`, `fn safe()`, `fn default()`, `fn auto()`, `fn builtin()` OK everywhere (both) [v].
  - rustc weak keywords missing from RA's list (`catch pin reuse field_of view_type type_ascribe …`) and RA's extra
    contextual words (`asm`, `builtin`, `format_args`, `is`, `null`, …) only matter to the parser (RA parses
    `builtin # offset_of(…)` etc. as syntax; rustc treats them via macros/`builtin #` special-casing).
  - A keyword immediately followed by `"`, `'` or `#` is an *unknown prefix*, not a keyword, in RA (§13).

### 10. `lifetime_or_char` and `single_quoted_string`

```
lifetime_or_char =                                   // '\'' already eaten
    &(ANY '\'') single_quoted_string eat_literal_suffix?     → Literal{Char}     // second char is '\'': surely a char
  | !(ID_START | DEC | EMOJI) single_quoted_string eat_literal_suffix?  → Literal{Char}
  | 'r' '#' ID_START ID_CONT*                                → RawLifetime
  | ANY ident_or_unknown_prefix(invalid)                     // first char eaten unconditionally (may be a digit)
      ( '\''                          → Literal{Char{terminated}}   // NO suffix eaten here
      | &'#' (not digit-start)        → UnknownPrefixLifetime       // token = '\'' + prefix
      |                               → Lifetime{starts_with_number: digit-start or emoji seen} )
single_quoted_string =
    !'\\' ANY '\''                                            // one-symbol fast path, terminated
  | ( '\\' ANY | [^'\'' '/' '\n'] | '\n' &'\'' )* ( '\'' → terminated | &'/' | &'\n' | EOF → unterminated )
```
Cooking: `Lifetime` → `Lifetime(nfc(text incl. '), Normal)`, digit start → stashed error "lifetimes cannot start with a
number" (emoji → bad_unicode_identifiers); `RawLifetime` ≥ 2021 → `Lifetime('name, Raw)` + error if `!can_be_raw`, and
if a `'` follows directly → error "character literal may only contain one codepoint"; < 2021 → rewind to `'r`
(lint) so `'r#a` = `'r` `#` `a`; `UnknownPrefixLifetime` → `report_unknown_prefix` + `Lifetime(text)`;
unterminated `Char` → fatal E0762. RA: `Lifetime` → `LIFETIME_IDENT` (+ "Lifetime name contains invalid characters"
if the flag is set), `RawLifetime` → `LIFETIME_IDENT` (all editions, no check), `UnknownPrefixLifetime` →
`LIFETIME_IDENT` + "Unknown lifetime prefix" (all editions), `Char` → `CHAR` (+ escape check, §11).
- **Edge cases** (RA tests `ok/lifetimes.rs`, `ok/chars.rs`, `err/char_literals.rs`, `err/lifetime_starts_with_a_number.rs`)
  - `'a` lifetime, `'a'` char, `'ab` lifetime, `'ab'` CHAR with "character literal may only contain one codepoint"
    (rustc `Literal/Err`) [v]; `'_` lifetime, `'_'` char; `'static 'self 'fn` all lexed as lifetimes (keyword checks
    are parse-level) [v].
  - Digits: `'1` and `'1a` → `LIFETIME_IDENT!` / `Lifetime` + "lifetimes cannot start with a number"; `'1'` is a char;
    `'12'` a too-long char [v]. `'1#` → lifetime `'1` + `#` (digit start disables UnknownPrefixLifetime) [v].
  - Asymmetric suffixes: `'a'b` → one `CHAR` with suffix `b` (fast path eats a suffix); `'ab'cd` → `CHAR` `'ab'` then
    `IDENT cd` (the lifetime path never eats a suffix) [v].
  - Quotes: `'\''` char; `'''` → CHAR! / "character constant must be escaped: `'`"; `''` → "empty character literal";
    `'` and `'\'` → unterminated (`'\'`: the escape eats the closing quote) — rustc fatal [v].
  - Literal control chars: `'\n'` (real LF) and `'\t'` (real TAB) are terminated chars with error "character constant
    must be escaped" (Reference's CHAR_LITERAL excludes them; the lexer accepts then cooking rejects) [v].
  - Line/comment stops: `'a\n'` → lifetime `'a`, then an unterminated `'` [v]; `'//'` → unterminated `'` + line comment
    (`/` stops the scan); `'/'` is fine (fast path); `'a/'` → `LIFETIME_IDENT SLASH CHAR!` [v].
  - Emoji: `'🦀'` is a valid char; `'🦀` and `'a🦀` → `LIFETIME_IDENT!` (invalid flag) [v] (`tests/ui/lexer/emoji-in-lifetime.rs`).
  - Raw lifetimes: `'r#a` → RA `LIFETIME_IDENT` in all editions; rustc 2021+ `Lifetime/raw`, 2015/2018 `Lifetime Pound
    Ident` — DIFF [v] (`tests/ui/lifetimes/raw/three-tokens.rs`). `'r#a'` → RA `LIFETIME_IDENT CHAR!`; rustc 2021
    "character literal may only contain one codepoint" (fatal follow-up), 2018 unterminated char [v].
  - DIFF: `'r#_`, `'r#self`, `'r#Self`, `'r#crate` → rustc ``… cannot be a raw lifetime``; RA no error; `'r#static` is
    OK in rustc [v] (`tests/ui/lifetimes/raw/raw-lt-invalid-raw-id.rs`).
  - Prefixed lifetimes: `'foo#` → `LIFETIME_IDENT! POUND`; rustc 2021+ "prefix `'foo` is unknown", 2018 lint only —
    DIFF (RA errors in every edition) [v] (`tests/ui/lexer/prefixed-lifetime.rs`). `'r#` / `'r#1` → unknown prefix
    `'r` [v]. `'r#foo#` → raw lifetime + `#` [v].
  - `'a"x"` → `LIFETIME_IDENT STRING` (only `'` and `#` are special after a lifetime) [v].

### 11. Quoted literals

```
double_quoted_string = ( '\\' ('\\' | '"') | [^'"'] )* ( '"' → terminated | EOF )   // LF allowed; other escapes not checked here
c_or_byte_string(single, normal, raw) =                 // 'b' or 'c' already eaten
    '\'' single_quoted_string eat_literal_suffix?        → Literal{Byte}       // only for 'b'
  | '"' double_quoted_string eat_literal_suffix?         → Literal{ByteStr | CStr}
  | 'r' &('"' | '#') raw_double_quoted_string(2) eat_literal_suffix?  → Literal{RawByteStr | RawCStr}
  | ident_or_unknown_prefix                              // b#, c', br', cr', bb", cb" … → UnknownPrefix
raw_double_quoted_string(prefix_len) = '#'{n} '"' ANY*? '"' '#'{n}   // shortest match: ends at the first '"' followed by n '#'
      // n > 255 → Err(TooManyDelimiters) (whole string still eaten); bad char after the '#'s → Err(InvalidStarter)
      //   (that char IS consumed); EOF → Err(NoTerminator); extra trailing '#'s are not consumed
      → RawStr{n_hashes: Some(n) | None}  (suffix eaten only if Ok)
guarded_double_quoted_string = '#'{n} '"' double_quoted_string ('#'{0..n} eat_literal_suffix)?  // 2nd part only if terminated; only via cooking, §13
eat_literal_suffix = eat_identifier                      // any identifier, including "_" and keywords
```
Cooking `cook_lexer_literal`: unterminated Char/Byte/Str/ByteStr/CStr → fatal (E0762, E0763, E0765, E0766, E0767);
raw with `None` → `report_raw_str_error` → fatal (`unterminated raw string` E0748 / `found invalid character; only #
is allowed in raw string delimitation` / `too many # symbols`); otherwise `cook_quoted` runs
`rustc_literal_escaper::check_for_errors` on the content → `token::Err` on fatal escape errors (warnings for
`\`-continuation whitespace). Suffix `_` → error "underscore literal suffix is not allowed" and the suffix is dropped;
any other suffix is kept in `token::Lit.suffix`. RA `extend_literal`: `Str`/`RawStr` → `STRING`, `ByteStr`/
`RawByteStr` → `BYTE_STRING`, `CStr`/`RawCStr` → `C_STRING`, `Char` → `CHAR`, `Byte` → `BYTE`; non-raw terminated
literals get the escaper's message (`err_to_msg`), except `LoneSlash`, `BareCarriageReturn`,
`BareCarriageReturnInRawString` and the two whitespace warnings, which map to "" = no error; raw literals only get
"Invalid raw string literal" when `n_hashes` is `None`; no suffix checks.
- **Edge cases** (RA tests `ok/strings.rs`, `ok/byte_strings.rs`, `ok/raw_strings.rs`, `err/strings.rs`,
  `err/byte_strings.rs`, `err/c_strings.rs`, `err/byte_char_literals.rs`, `err/unclosed_*`, `err/unstarted_raw_*`)
  - Escaped quote/backslash only matter for termination: `"a\"b"` one string; `"a\\"b` → string `"a\\"` with suffix
    `b` [v]. Unterminated `"abc` / `"a\` → `STRING!` / rustc fatal `unterminated double quote string` [v].
  - LF inside strings is fine (`"a\nb"`), `"a\<LF>b"` is a continuation [v]. DIFF: bare CR → rustc `bare CR not allowed
    in string, use \r instead` (also in `b"…"`, `c"…"`; raw: `… in raw string`), RA no error [v]
    (`tests/ui/lexer/lex-bare-cr-string-literal-doc-comment.rs`). `"a\r\nb"` is fine after rustc's CRLF normalization [v].
  - Escape errors are reported by both at lex time: `"\q"` unknown escape, `"\x80"` out of range, `"\u{110000}"` and
    `"\u{D800}"` invalid, `"\u{}"` empty, `"\u{_1}"` invalid start, `"\u1234"` incorrect sequence [v]; `"\u{1_F_6_0_0}"`
    OK [v]. A real NUL in `"…"` is fine [v].
  - Byte literals: `b"é"` / `b'é'` non-ASCII error; `b"\xff"` OK; `b"\u{41}"` "unicode escape in byte string";
    `b'ab'`, `b''`, `b'''` errors; `b'` unterminated (fatal E0763) [v].
  - C strings: `c"a\0b"`, `c"a<NUL>b"` (real NUL), `c"\x00"`, `c"\u{0}"` → "null character(s) in C string
    literal(s)" in both; `c"\xff"`, `c"é"` OK [v]. DIFF: raw `cr"a\x00b"` → rustc error, RA none [v].
  - DIFF: `br"é"` → rustc "non-ASCII character in raw byte string literal", RA none (RA never validates raw contents) [v].
  - Raw strings: `r"a\"` is complete (`\` has no meaning) [v]; `r#"a"b"#`, `r##"a"#b"##` OK [v]; `r#"abc` and
    `r##"abc"#` → `STRING!` / fatal `unterminated raw string` [v] (`tests.rs::test_unterminated`); `r#"abc"##` →
    `STRING POUND` (extra `#` not consumed) [v] (`test_too_many_terminators`); 255 hashes OK, 256 → `STRING!` / `too
    many # symbols` [v] (`test_too_many_hashes`); `r#~"abc"#` → `STRING! STRING POUND` (bad starter consumed) / fatal [v]
    (`test_invalid_start`); `r#x"abc"#` → raw ident, string, `#` [v]; `r ""` → `IDENT STRING` [v].
  - In 2024 extra trailing hashes become a reserved token: `r#"x"###` → 2021 `STRING POUND POUND`, 2024 `STRING ERROR!`
    / `Literal/StrRaw(1) Literal/Err` "reserved multi-hash token is forbidden" [v].
  - Suffixes on strings are lexed: `"abc"suffix`, `r#"abc"#suffix`, `"x"é` keep the suffix; `"abc"r#x` → suffix `r`
    then `#`, `x` (no raw-ident suffix) [v]. DIFF: `"abc"_` → rustc lexer error (also inside macros: `m!("a"_)`), RA OK
    [v].
  - Prefix combinations that are *not* literal prefixes: `c'a'`, `br'x'`, `cr'x'`, `bb"x"`, `b#x`, `c#x`, `rb"x"`,
    `rc"x"`, `bc"x"`, `cb"x"` → unknown prefix + separate literal (§13) [v]. `br#x` is a broken raw byte string (fatal
    in all editions) [v].

### 12. Numbers — `number`, `eat_decimal_digits`, `eat_hexadecimal_digits`, `eat_float_exponent`

```
number(first) =
    '0' 'b' eat_decimal_digits?                          // no digit → Int{Binary, empty_int}; NOTE: decimal digits 0-9 accepted
  | '0' 'o' eat_decimal_digits?                          // ditto, Octal
  | '0' 'x' eat_hexadecimal_digits?                      // ditto, Hexadecimal
  | '0' (DEC | '_') eat_decimal_digits | '0' &('.' | 'e' | 'E') | '0' → Int{Decimal}
  | DEC eat_decimal_digits
  then ( '.' !('.' | ID_START) (DEC eat_decimal_digits (('e'|'E') eat_float_exponent)?)?   → Float
       | ('e' | 'E') eat_float_exponent                                                      → Float
       | → Int )                                         // radix prefixes are lowercase only; after a non-empty radix prefix the
                                                         // '.'/exponent check still applies (→ binary/octal/hex Float, rejected in cooking)
eat_decimal_digits    = ('_' | DEC)*        (true iff a DEC was seen)
eat_hexadecimal_digits = ('_' | HEX)*
eat_float_exponent    = ('+' | '-')? eat_decimal_digits    (no digit → empty_exponent)
then eat_literal_suffix = (ID_START ID_CONT*)?             // suffix_start recorded
→ Literal{Int{base, empty_int} | Float{base, empty_exponent}, suffix_start}
```
Cooking: `empty_int` → "no valid digits found for number" (`token::Err`); Binary/Octal digits checked → "invalid
digit for a base 2/8 literal"; `empty_exponent` → "expected at least one digit in exponent"; Float with base ≠ 10 →
"binary/octal/hexadecimal float literal is not supported". RA: `INT_NUMBER` (+ "Missing digits after the integer base
prefix") / `FLOAT_NUMBER` (+ "Missing digits after the exponent symbol"); nothing else checked.
- **Edge cases** (RA tests `ok/numbers.rs`, `err/empty_int.rs`, `err/empty_exponent.rs`; rustc
  `tests/ui/lexer/lex-bad-numeric-literals.rs`, `lex-bad-binary-literal.rs`, `lex-bad-octal-literal.rs`,
  `floating-point-0e10-issue-40408.rs`)
  - Leading zeros/underscores are decimal ints: `0 00 0_ 007 1_000 1__` [v]; `1_` has no suffix (`_` is a digit
    separator) [v].
  - Empty radix: `0x`, `0b_`, `0x.5` (→ `0x` `.` `5`), `0xsuffix` (one token, suffix `suffix`) → `INT_NUMBER!` /
    "no valid digits found for number" [v].
  - Uppercase prefix is a suffix: `0XFF` → `INT_NUMBER` = `0` + suffix `XFF`; `0B1` likewise [v] (error only when the
    literal is lowered, §17).
  - DIFF: `0b2`, `0b102`, `0o8`, `0o9`, `0b12u8` → one `INT_NUMBER` without RA error; rustc lexer error "invalid digit
    for a base N literal" (inside macros too) [v]. RA's own `ok/numbers.rs` contains `0b1790 0o1790`.
  - `e`/`E` after binary/octal digits makes a float: DIFF `0b1e3`, `0o7e3`, `0b1.0`, `0o1.5` → `FLOAT_NUMBER` (RA OK) /
    "binary/octal float literal is not supported" [v]; `0b101e` → both "expected at least one digit in exponent" [v].
  - Hex: `e`/`E` are digits (`0xe`, `0x1e3`, `0x1f32` are ints, the last without suffix) [v]; `0x1p3` → int with suffix
    `p3` [v]; DIFF `0x1.0`, `0x1.` → `FLOAT_NUMBER` / "hexadecimal float literal is not supported" [v]; `0xf.f` →
    `INT DOT IDENT` (`.` before an ID_START is never part of a number) [v].
  - Exponents: `1e3 1E3 1e+3 1E-3 1e_3 1e+_3 1e3_` floats [v]; `1e`, `1e+`, `1.0e`, `0e`, `1.0E-` → `FLOAT_NUMBER!` /
    `Literal/Err` [v]; `2em`, `2.0em` → empty exponent + suffix `m` (one error token, not `2` + ident) [v]; `1e3e3` →
    float with suffix `e3` [v]; `1e3.5` → `FLOAT DOT INT` [v].
  - The `.` rule (`'.' !('.' | ID_START)`): `1.` float; `1. 2`, `1.;` → `1.` float [v]; `1..2`, `1...2`, `1..=2`, `1..`
    → int + dots [v]; `1.e5`, `1.foo()`, `1._0`, `1._`, `1.f32`, `1.é` → `INT DOT IDENT` (`1._` → `UNDERSCORE`) [v];
    `1.🦀` → `FLOAT_NUMBER IDENT!` (emoji is not ID_START) [v]; `.5` → `DOT INT` [v].
  - Chained: `1.0.0` → `FLOAT DOT INT`; `x.0.1` → `IDENT DOT FLOAT("0.1")`; `x.1e1` → `IDENT DOT FLOAT` [v]. Splitting
    floats into tuple indices is parser work (rustc `Parser::break_up_float`, RA `Parser::split_float` +
    `LexedStr::to_input` marking floats not ending in `.` as joint).
  - Suffixes: `1u8 1_u8 1usize 1i128 0b1u8 0xffu8 0o7_i32` [v]; `1f32 1_f32` are *Int* tokens with suffix (float
    kind decided later); `1.0_f32 1.0f32 1e3f32` floats; `1.0u8`, `1suffix`, `1.0f80` all lex fine [v] (§17).
  - `1_.2` is a float; `12_34.56_78` too [v].

### 13. Reserved syntax and edition-dependent splitting

`report_unknown_prefix` (UnknownPrefix, UnknownPrefixLifetime): edition (of the span's expansion) ≥ 2021 → error
"prefix `x` is unknown"; earlier → allow-by-default lint `rust_2021_prefixes_incompatible_syntax`; the token is
`Ident`/`Lifetime` either way and the following `#`/`"`/`'` is lexed separately.
`maybe_report_guarded_str` (GuardedStrPrefix `#"`/`##`): re-lexes from the first `#` with
`guarded_double_quoted_string`; edition ≥ 2024 → one `Literal(Err)` token covering `#…"…"#…suffix` ("invalid string
literal"), or just `##` ("reserved multi-hash token is forbidden") when no string follows, unterminated → fatal;
edition < 2024 → lint `rust_2024_guarded_string_incompatible_syntax`, return `Pound` for the first `#` and re-lex
from the second char. Edition-gated rewinds: `c"…"`/`cr"…"` (any CStr/RawCStr incl. broken ones) < 2021 → `Ident(c|cr)`
+ re-lex; RawLifetime < 2021 → `'r` + re-lex; ForcedKeywordIdent < 2021 → `k` + re-lex.
RA: UnknownPrefix → `IDENT` + error in **all editions** (except text `builtin`), UnknownPrefixLifetime likewise;
GuardedStrPrefix ≥ 2024 → `ERROR` of 2 chars + "Invalid string literal (reserved syntax)", then re-lex after it; < 2024 →
`POUND` (1 char) then re-lex; CStr/RawCStr → `C_STRING` in all editions; RawLifetime → `LIFETIME_IDENT` in all
editions; ForcedKeywordIdent split < 2021.

| input | 2015/2018 rustc | 2021 rustc | 2024 rustc | RA (all editions unless noted) |
|---|---|---|---|---|
| `foo"bar"` `foo'x'` `foo#bar` | Ident + lit/`#` (lint) | error, same tokens | error | `IDENT!` + `STRING`/`CHAR`/`POUND IDENT` |
| `'foo#x` | Lifetime Pound Ident | error | error | `LIFETIME_IDENT! POUND IDENT` |
| `c"x"` / `cr##"x"##` | `Ident Str` / `Ident Pound Pound Str Pound Pound` | `CStr` / `CStrRaw(2)` | same | `C_STRING` |
| `'r#a` | `Lifetime Pound Ident` | `Lifetime/raw` | same | `LIFETIME_IDENT` |
| `k#fn` | `Ident Pound Ident` | `Ident/forced` | same | ≤2018 `IDENT POUND FN_KW`, ≥2021 `FN_KW` |
| `#"x"#` | `Pound Str Pound` | same | `Literal/Err` (1 token) | ≤2021 `POUND STRING POUND`; 2024 `ERROR! IDENT! STRING!` |
| `##` | `Pound Pound` | same | `Literal/Err` | ≤2021 `POUND POUND`; 2024 `ERROR!` |

- **Edge cases** (rustc `tests/ui/rust-2021/reserved-prefixes*.rs`, `tests/ui/rust-2024/reserved-guarded-strings*.rs`,
  `tests/ui/lexer/emoji-literal-prefix.rs`; RA `err/unterminated_string_unknown_prefix.rs`,
  `ok/guarded_str_prefix_edition_2021.rs`)
  - DIFF (significant): RA turns a keyword glued to a literal into `IDENT`, breaking pre-2021 code that rustc accepts:
    edition 2015/2018 `match"x"{ _ => {} }`, `if"x"=="y" {}`, `return"x";`, `if let"x" = y {}`, `break'a;`,
    `return'c'` → rustc `ok`, RA parse errors (lexer: `IDENT! STRING`) [v]. In 2021+ both reject.
  - Whitespace resolves it: `foo #bar` → plain `IDENT POUND IDENT` [v]; raw idents may be followed by `#`:
    `r#foo#bar` → `IDENT POUND IDENT`, no error [v] (Reference example `lexes!{r#let#foo}`).
  - DIFF: `builtin#offset_of` in 2021 → rustc "prefix `builtin` is unknown"; RA plain `IDENT POUND IDENT` (exempted
    for its `builtin # …` syntax) [v].
  - Prefix kinds: any identifier incl. non-ASCII (`é"x"` → error) [v]; an emoji prefix is an InvalidIdent, never an
    UnknownPrefix (`🦀"x"` → `IDENT! STRING`, rustc no prefix error) [v].
  - Unknown prefix before an unterminated string: `x"` → 2015 rustc fatal unterminated string only; 2021 also
    "prefix `x` is unknown"; RA `IDENT! STRING!` in both [v]. RA adds "(note: check for unterminated string
    literal)" to the message when a recent STRING contains `(` and `//` or `;\n` (`has_likely_unterminated_string`).
  - Guarded strings 2024: `##"x"##` one rustc token, RA `ERROR! STRING ERROR!`; `#"x"##` → rustc `Literal/Err Pound`
    (closing hashes capped at the opening count); `###` → `Err(##) Pound`; `####` → two errors; `#"x` → fatal
    unterminated; `# "x"` (space) fine [v]. `k#"x"` 2024 → rustc `Ident Literal/Err` (two errors), RA `IDENT! ERROR!
    IDENT! STRING!` [v]. `#[…]`, `#!`, `r#…`, `br#…` never involve GuardedStrPrefix (`#` must be followed by `"` or `#`).
  - DIFF (recovery): for `#"x"#` in 2024 RA's 2-char `ERROR` leaves `x"#…` to be re-lexed, producing an unknown prefix
    and an unterminated string that swallows the rest of the file; rustc consumes the whole guarded literal [v].
  - DIFF: `cr#x` (broken raw C string) in 2018 → rustc `Ident Pound Ident` (rewound), RA `C_STRING!`; 2021 both errors
    (rustc fatal) [v]. `c"x"suffix` 2018 → rustc `Ident Literal/Str+suffix` [v].

### 14. Trivia, spacing and gluing

rustc `next_token_from_cursor`: loops over raw tokens; Whitespace, non-doc comments, Frontmatter, swallowed/skipped
unknown chars set `preceded_by_whitespace = true` and are dropped. `tokentrees.rs::Lexer::bump`:
```
bump = loop { next = next_token_from_cursor();
              if next.preceded_by_whitespace         → this.spacing = Alone; stop
              else if let Some(g) = this.glue(next)  → this = g; continue      // greedy, left to right
              else                                   → this.spacing = calculate_spacing(next); stop }
calculate_spacing(next) = Joint if next.is_punct() | Alone if next == Eof | JointHidden otherwise
```
`Token::glue` (`rustc_ast/src/token.rs`) — complete table (anything else returns None):
`= =`→`==` EqEq, `= >`→`=>` FatArrow, `< =`→`<=` Le, `< <`→`<<` Shl, `< <=`→ShlEq, `< -`→`<-` LArrow,
`> =`→`>=` Ge, `> >`→`>>` Shr, `> >=`→ShrEq, `! =`→`!=` Ne, `+ =`→PlusEq, `- =`→MinusEq, `- >`→`->` RArrow,
`* =`, `/ =`, `% =`, `^ =` → StarEq SlashEq PercentEq CaretEq, `& =`→AndEq, `& &`→AndAnd, `| =`→OrEq, `| |`→OrOr,
`<< =`→ShlEq, `>> =`→ShrEq, `. .`→DotDot, `. ..`→DotDotDot, `.. .`→DotDotDot, `.. =`→DotDotEq, `: :`→PathSep,
`SingleQuote Ident`→Lifetime (proc-macro only; the lexer never produces SingleQuote).
The parser can split back only the *first* char (`break_and_eat` with `break_two_token_op(1)`), only when it asks for
`+` (`eat_plus`), `&` (`expect_and`), `|` (`expect_or`), `<` (`eat_lt`) or `>` (`expect_gt`).

rust-analyzer: the raw lexer and `LexedStr` keep single chars; `LexedStr::to_input` marks token *i* joint with *i+1*
when both are non-trivia and adjacent (an intervening IDENT does not reset the flag; FLOAT_NUMBER not ending in `.` is
always joint, for `split_float`); `Parser::nth_at(kind)` recognizes a composite only when asked
(`at_composite2/3`: kinds match and all inner boundaries joint) and `eat` bumps 2 or 3 raw tokens as one. Token trees
(`grammar/items.rs::token_tree`) use `bump_any`, so macro bodies keep single-char punctuation.

| text | rustc TokenKind (glued by lexer) | parser re-split | RA raw kinds | RA composite (parser) |
|---|---|---|---|---|
| `;` `,` `.` `:` `#` `$` `?` `~` `@` `!` `=` `<` `>` `-` `+` `*` `/` `%` `^` `&` `\|` | Semi Comma Dot Colon Pound Dollar Question Tilde At Bang Eq Lt Gt Minus Plus Star Slash Percent Caret And Or | — | SEMICOLON COMMA DOT COLON POUND DOLLAR QUESTION TILDE AT BANG EQ L_ANGLE R_ANGLE MINUS PLUS STAR SLASH PERCENT CARET AMP PIPE | same |
| `(` `)` `{` `}` `[` `]` | OpenParen CloseParen OpenBrace CloseBrace OpenBracket CloseBracket (token-tree delimiters) | — | L_PAREN R_PAREN L_CURLY R_CURLY L_BRACK R_BRACK | same |
| `_` | Ident(`_`) | — | UNDERSCORE | UNDERSCORE |
| `==` `!=` `=>` | EqEq Ne FatArrow | — | EQ EQ / BANG EQ / EQ R_ANGLE | EQ2 NEQ FAT_ARROW |
| `<=` `<<` `<<=` | Le Shl ShlEq | `<`+`=`, `<`+`<`, `<`+`<=` | L_ANGLE… | LTEQ SHL SHLEQ |
| `>=` `>>` `>>=` | Ge Shr ShrEq | `>`+`=`, `>`+`>`, `>`+`>=` | R_ANGLE… | GTEQ SHR SHREQ |
| `<-` | LArrow | `<`+`-` | L_ANGLE MINUS | — (none; stays `<` `-`) |
| `->` | RArrow | — | MINUS R_ANGLE | THIN_ARROW |
| `+=` `-=` `*=` `/=` `%=` `^=` | PlusEq MinusEq StarEq SlashEq PercentEq CaretEq | `+=`→`+`+`=` only | X EQ | PLUSEQ MINUSEQ STAREQ SLASHEQ PERCENTEQ CARETEQ |
| `&=` `&&` `\|=` `\|\|` | AndEq AndAnd OrEq OrOr | first char | AMP EQ / AMP AMP / PIPE EQ / PIPE PIPE | AMPEQ AMP2 PIPEEQ PIPE2 |
| `..` `...` `..=` | DotDot DotDotDot DotDotEq | — | DOT DOT (DOT / EQ) | DOT2 DOT3 DOT2EQ |
| `::` | PathSep | — | COLON COLON | COLON2 |

- **Edge cases**
  - Greedy left-to-right gluing [v]: `<<==` → `ShlEq Eq`; `>>=>` → `ShrEq Gt`; `&&&` → `AndAnd And`; `....` →
    `DotDotDot Dot`; `<--` → `LArrow Minus`; `-->` → `Minus RArrow`; `=>>` → `FatArrow Gt`; `::::` → `PathSep PathSep`;
    `::<` → `PathSep Lt`; `:::` → `PathSep Colon`; `<=>` → `Le Gt`; `===` → `EqEq Eq`; `!==` → `Ne Eq`; `..==` →
    `DotDotEq Eq`; `...=` → `DotDotDot Eq`.
  - No compound assignment for `&&=`, `||=`: → `AndAnd Eq`, `OrOr Eq` [v]. No `?=`, `~=`, `@=`, `#!`, `$$` tokens [v].
  - DIFF: `<-` exists only in rustc. `fn f(){ a<-b; }` → rustc error "unexpected token: `<-`" (recovered as `<`, see
    `AssocOp::from_token`), RA `ok` as `a < -b` [v]. Where the parser expects `<` it splits: `f::<-1>()`, `A<-1>` OK in
    both [v].
  - Whitespace or any comment prevents gluing in both: `- >`, `-/**/>`, `: :` are two tokens (`fn f() - > i32` errors
    in both) [v].
  - `'a::b` → `Lifetime PathSep Ident` [v]. A doc comment is a token, so punctuation directly before it gets
    `JointHidden` (like before an ident/literal/delimiter), not `Alone`; `JointHidden` matters only for
    pretty-printing, proc macros see `Joint` only before punctuation.

### 15. Unknown characters and RA `ERROR` tokens

rustc, `Unknown | InvalidIdent(confusable)` arm of `next_token_from_cursor`: count following repeats of the *same*
char (only for the diagnostic span); `unicode_chars::check_for_substitution` looks the char up in `UNICODE_ARRAY`
(265 confusables from Unicode 10 `confusables.txt`) and maps it to an ASCII token via `ASCII_ARRAY`; emits "unknown
start of token: X" (with notes for NUL and invisible chars); if a substitute token exists (`_ - , ; : ! ? . ( ) [ ] { } *
/ & + < = == >`) it is **returned as a real token**, otherwise the char is skipped (counts as whitespace) and the
following identical chars are swallowed without new errors. NBSP: after the first reported NBSP, every later NBSP in
the file is silently whitespace (`nbsp_is_whitespace`).
- **Edge cases**
  - Substitution [v]: `a；b` → `Ident Semi Ident` (+error); `a；；b` → two `Semi`, two errors (swallowing only applies
    when no token is produced); U+2212 MINUS SIGN followed by `1` → `Minus Literal/Integer`; `“x”` → `Ident` only (quotes have no
    substitute); `€€` → no tokens, one error; `a\x00\x00b` → `Ident Ident`, one error.
  - NBSP: `a\u00a0b\u00a0c` → one rustc error total; RA `IDENT ERROR IDENT ERROR IDENT` [v].
  - RA produces `ERROR` (no lexer message; the parser reports it) for every `Unknown` char, one token per char:
    `\\`, `` ` ``, `€`, `¬`, `\x01`, `\x7f`, NUL, BOM, NBSP, U+2009, U+3000, ZWSP, U+2060, U+00AD, bidi controls,
    combining marks or non-ASCII digits at token start, confusables (`；`, `\u2212`, `“`), unassigned/private code points [v].
  - RA `ERROR` *with* a message (`ERROR!` in the vectors) only for: `k#<non-keyword>` in 2021+ ("invalid forced
    keyword") and `#"`/`##` in 2024 ("Invalid string literal (reserved syntax)") [v]. Everything else erroneous keeps a
    real kind with an attached message (`IDENT!` emoji/unknown prefix, `LIFETIME_IDENT!`, literal kinds, `COMMENT!`).

### 16. Token kind mapping table

| `rustc_lexer::TokenKind` | rustc cooked `TokenKind` | rust-analyzer `SyntaxKind` |
|---|---|---|
| `Whitespace` | dropped (spacing Alone) | `WHITESPACE` (trivia) |
| `LineComment{None}` / `BlockComment{None,_}` | dropped (unterminated block → fatal) | `COMMENT` (trivia; `!` if unterminated) |
| `LineComment{Some(s)}` / `BlockComment{Some(s),_}` | `DocComment(Line\|Block, Outer\|Inner, sym)` | `OUTER_DOC_COMMENT` / `INNER_DOC_COMMENT` (not trivia) |
| `Frontmatter{..}` | validated, dropped | (never produced; `FRONTMATTER` comes from cargo's parser) |
| — (stripped before lexing) | — | `SHEBANG` |
| `Ident` | `Ident(nfc sym, Normal)` | `UNDERSCORE` / `*_KW` (edition) / `IDENT` |
| `RawIdent` | `Ident(sym, Raw)` (+error for `_ crate self Self super`) | `IDENT` |
| `ForcedKeywordIdent` | ≥2021 `Ident(sym, ForcedKeyword)`; <2021 `Ident(k)` + re-lex | ≥2021 `*_KW`/`UNDERSCORE`/`ERROR`; <2021 `IDENT(k)` + re-lex |
| `InvalidIdent` | `Ident` (error later) or, if one confusable char, substitution | `IDENT` + error |
| `UnknownPrefix` | `Ident` (+error ≥2021) | `IDENT` + error (all editions; `builtin` exempt) |
| `UnknownPrefixLifetime` | `Lifetime(text)` (+error ≥2021) | `LIFETIME_IDENT` + error |
| `RawLifetime` | ≥2021 `Lifetime(sym, Raw)`; <2021 `Lifetime('r)` + re-lex | `LIFETIME_IDENT` |
| `Lifetime{starts_with_number}` | `Lifetime(nfc sym, Normal)` (+stashed error) | `LIFETIME_IDENT` (+error) |
| `GuardedStrPrefix` | ≥2024 `Literal(Err)` (whole guarded literal or `##`); <2024 `Pound` + re-lex | ≥2024 `ERROR` (2 chars); <2024 `POUND` + re-lex |
| `Literal{Int}` / `{Float}` | `Literal(Integer\|Float\|Err, suffix)` | `INT_NUMBER` / `FLOAT_NUMBER` |
| `Literal{Char}` / `{Byte}` | `Literal(Char\|Byte\|Err)` | `CHAR` / `BYTE` |
| `Literal{Str}` / `{RawStr}` | `Literal(Str\|StrRaw(n)\|Err)` | `STRING` |
| `Literal{ByteStr}` / `{RawByteStr}` | `Literal(ByteStr\|ByteStrRaw(n)\|Err)` | `BYTE_STRING` |
| `Literal{CStr}` / `{RawCStr}` | ≥2021 `Literal(CStr\|CStrRaw(n)\|Err)`; <2021 `Ident(c\|cr)` + re-lex | `C_STRING` |
| one-char punctuation | same kind, then glued (§14) | single-char kinds |
| `Unknown` | error; substitute token or skipped | `ERROR` |
| `Eof` | `Eof` | `EOF` (not stored as a token) |

### 17. Where errors are reported

Lexer level (rustc: emitted while building token trees, so they also fire inside macro invocations and `#[cfg(false)]`
items; fatal ones abort lexing and `rustc-dump tokens` shows no tokens):
- fatal: unterminated block comment, char, byte, string, byte string, C string, raw string; invalid raw string starter;
  more than 255 `#`; unterminated guarded string (2024); unclosed or mismatched delimiters (not fatal per se, but no
  token stream is returned).
- recoverable: escape errors (all non-raw literals) and invalid chars in raw byte/C strings (non-ASCII, NUL, CR); bare CR
  in doc comments and frontmatter; frontmatter shape errors; `r#_`-style raw identifiers/lifetimes; unknown prefixes
  (≥2021); guarded strings/multi-hash (≥2024); lifetime starting with a digit; empty int; invalid binary/octal digit;
  empty exponent; non-decimal float; `_` suffix; unknown start of token.
RA `LexedStr` errors (all non-fatal, attached to tokens): unterminated comments/literals, invalid raw strings, escape
errors (minus bare CR / lone slash), empty int, empty exponent, invalid ident (emoji), unknown prefix (all editions),
unknown lifetime prefix, lifetime with invalid chars, invalid forced keyword, reserved guarded syntax (2024).
After the lexer:
- rustc parser: tuple-index suffixes (`x.0usize` → "suffixes on a tuple index are invalid") [v]; numeric literals with
  invalid suffix in pattern position (`let 1xyz = x;`, `1.0u8 => …` → "expected identifier, found …") [v].
- rustc later (not visible in `rustc-dump`): literal suffix validity and int overflow in expressions/attributes
  (`"a"suffix`, `1.0u8`, `0XFF`, `999…9` parse `ok` [v]; reported by `LitKind::from_token_lit` in
  `rustc_ast_lowering::lower_lit` / attribute parsing); emoji identifiers (`rustc_interface::passes`); feature gates
  (`frontmatter`, `forced_keywords`); lints (`uncommon_codepoints`, `confusable_idents`, `mixed_script_confusables`,
  `text_direction_codepoint_in_*`, `rust_2021_prefixes_incompatible_syntax`, `rust_2024_guarded_string_incompatible_syntax`).
- RA never checks literal suffixes, radix digits, non-decimal floats, `_` suffix, raw-identifier restrictions, bare CR.
  RA's `ra-dump check` also includes `syntax` crate validation errors (e.g. tuple index `x.0x1`, `x.0_0`).

### 18. DIFF summary (all verified with both oracles)

1. BOM: removed by rustc, `ERROR` token in RA; consequently `\ufeff#!…` is a shebang only for rustc.
2. CRLF not normalized by RA's parser crate: `\r` stays inside doc comment tokens; `\`+CRLF in a string is an
   "unknown character escape" for RA.
3. Shebang detection: rustc skips non-doc comments before `[` (by tokenizing), RA/cargo skips only Unicode
   `White_Space` (`sneaky-attrib.rs` fails in RA; `#!\u200e[a]`, `#!\u00a0[a]` differ); RA's SHEBANG includes the LF
   (cargo path) or not (fallback path).
4. Frontmatter: RA accepts any infostring and emits FRONTMATTER only for a fully valid frontmatter (else `MINUS`
   tokens); rustc tokenizes and reports errors (indent, length mismatch, extra text, bare CR, infostring); a second
   fence directly after the first invalidates RA's whole frontmatter.
5. Unknown prefixes are errors in every edition for RA (`IDENT!`), lints before 2021 in rustc — so 2015/2018
   `match"x"`, `if"x"==…`, `return"x"`, `break'a` parse in rustc but not in RA.
6. `builtin#…` is exempt from the unknown-prefix error in RA only.
7. Raw lifetimes `'r#a` are one `LIFETIME_IDENT` in RA in all editions; three tokens in rustc before 2021.
8. C strings `c"…"`/`cr"…"` are `C_STRING` in RA in all editions; `Ident` + string in rustc before 2021 (also `cr#x`).
9. `r#_ r#crate r#self r#super r#Self` and `'r#_ 'r#self …`: rustc lexer errors, RA accepts.
10. `k#foo`: RA `ERROR` at lex time, rustc `Ident/forced` (rejected by the parser where an identifier is needed).
11. Guarded strings (2024): rustc one `Literal(Err)` token for the whole `#…"…"#`, RA a 2-char `ERROR` and re-lexing
    (different recovery, can swallow the rest of the file).
12. Single-char confusables: rustc substitutes a real token (`；`→`Semi`, `➖`→`Minus`, `\u2212`→`Minus`), RA `ERROR` /
    `IDENT!`.
13. Literal validation only in rustc: binary/octal digit errors (`0b2`), non-decimal floats (`0x1.0`, `0b1e3`), `_`
    suffix, bare CR in strings/raw strings, non-ASCII in raw byte strings, NUL in raw C strings.
14. `<-` is a token (LArrow) only in rustc: `a<-b` is an error in rustc, `a < -b` in RA.
15. NFC: rustc normalizes identifier symbols (`e\u0301` = `é`, `\u212a` = `K`), RA keeps raw text.
16. Composite punctuation: rustc glues in the lexer and splits `+ & | < >` in the parser; RA glues in the parser on
    demand and never inside token trees.
Reference vs implementation (both compilers agree): ZWJ/ZWNJ allowed in identifiers (lint only); `0b2`/`0b1e3`/`2em`
form single error tokens rather than being split; frontmatter and `k#` are undocumented; tables are Unicode 18.0
(Reference says 17.0); the lexer accepts any lifetime-like `'1`, emoji lifetimes and literal control chars in char
literals, rejecting them only in cooking.

## Appendix E. The Reference grammar versus the implementations

Compares every *syntactic* production of the Rust Reference (at c9cc328, 2026-11-17)
with what rustc's parser accepts (`rustc_parse` at bdf712ee8 = rustc 1.102.0-nightly 2026-11-21) and what
rust-analyzer's parser builds (`crates/parser` at 37721d14). Lexical productions (tokens, literals, comments,
identifiers, keyword lists) belong to Appendix D.

**Legend.** Each block restates Reference productions in the shared notation, keeping the Reference nonterminal
names; token classes use rust-analyzer names (`IDENT`, `LIFETIME_IDENT`, `INT_NUMBER`, `FLOAT_NUMBER`, `STRING` =
STRING_LITERAL or RAW_STRING_LITERAL, ...). Then `ra:` gives the SyntaxKind (shape from `rust.ungram`) and the
parser function(s) in `crates/parser/src/grammar/`; `rustc:` gives the AST type/variant (`rustc_ast/src/ast.rs`) and
the parse function(s) in `rustc_parse/src/parser/`. Discrepancy tags:

- **R⊂**: the Reference cannot derive something rustc's parser accepts (Reference stricter or outdated);
- **R⊃**: the Reference derives something rustc's parser rejects (Reference looser; usually the rule lives only in
  prose, or nowhere);
- **R?**: the Reference is ambiguous or silent and the implementations choose a resolution;
- **DIFF**: rustc and rust-analyzer disagree; **UNSTABLE(feature)**; **RECOVERY**: diagnosed by rustc, not part of
  the language.

Verification shorthand: `rustc ✓/✗` = `rustc-dump check` ok/err (parser only: no expansion, no feature gates);
`RA ✓/✗` = `ra-dump check`; `RA ✗val` = the error comes only from rust-analyzer's post-parse validation
(`crates/syntax/src/validation.rs`, `validation/block.rs`). Edition 2024 unless noted. Every example in this
appendix was run through both oracles.

### Contents

0. Cross-cutting observations
1. Crate and items
2. Visibility
3. Attributes, meta items, conditional compilation
4. Generic parameters, where clauses, bounds
5. Paths
6. Types
7. Patterns
8. Statements and blocks
9. Expressions (9.1 classes and precedence, 9.2 operators, 9.3 ranges, 9.4 primary and postfix,
   9.5 struct expressions, 9.6 closures, 9.7 blocks and loops, 9.8 `if`/`match`/let chains,
   9.9 expression attributes)
10. Macros
11. Inline assembly
12. Naming map (Reference ↔ rust-analyzer ↔ rustc; RA-only nodes; syntax missing from the Reference)

### 0. Cross-cutting observations

- **Parsing is not acceptance.** rustc's parser accepts many forms that the Reference forbids only in prose; they
  are rejected later (AST validation in `rustc_ast_passes`, name resolution, feature gates). All rustc ✓:
  `pub impl S {}`, `unsafe mod m {}`, `enum E { pub A }`, `safe fn f() {}`, `fn f<'static>() {}`, `type A = dyn;`,
  `#[a = 1 + 1] fn f() {}`, `let x = _;`, `fn f(x: u8, ...) {}`, `trait T { pub fn f(); }`. A grammar matching
  rustc's *parser* keeps them.
- **`_except [X]_` is not a subtraction in practice.** Both implementations thread restriction flags through the
  expression parser (rustc `Restrictions::{STMT_EXPR, NO_STRUCT_LITERAL, CONST_EXPR, ALLOW_LET, IN_IF_GUARD, IS_PAT,
  IN_LET}`, `parser/mod.rs`; RA `Restrictions { forbid_structs, prefer_stmt }`, `grammar/expressions.rs`). A
  restriction applies to every operand reached without crossing a delimiter (`(..)`, `[..]`, `{..}`), not just to
  the top node (§9.5, §9.8).
- **RA = permissive parser + validation.** Many RA rejections are validation errors over a complete tree (`let`
  placement, empty `dyn`/`impl`, ambiguous `+`, inner attributes in some blocks, `crate` not first in a path,
  `pub(ident)`, numeric field names), others are not checked at all.
- **Unstable syntax is parsed**, gates come after expansion. `builtin # kw` no longer exists in rustc: it was
  replaced by forced-keyword identifiers `k#kw` (lexer `ForcedKeywordIdent`, edition 2021+ only, UNSTABLE
  forced_keywords): `fn f() { builtin # offset_of(S, a); }` rustc ✗ RA ✓; `k#offset_of(S, a)` rustc ✓ RA ✓. RA
  accepts both spellings (`Parser::start_builtin_kw`).
- **Precedence order agrees** across all three (table in §9.1); the differences are in enforcing non-associativity
  (rustc does, RA does not) and in which expressions end a statement.

### 1. Crate and items

#### 1.1 Crate, Item, VisItem, MacroItem

```
Crate     = InnerAttribute* Item*
Item      = OuterAttribute* (VisItem | MacroItem)
VisItem   = Visibility? (Module | ExternCrate | UseDeclaration | Function | TypeAlias | Struct
          | Enumeration | Union | ConstantItem | StaticItem | Trait | Implementation | ExternBlock)
MacroItem = MacroInvocationSemi | MacroRulesDefinition
```

ra: SOURCE_FILE (`entry::top::source_file` eats SHEBANG, FRONTMATTER, then `items::mod_contents`); items via
`item_or_macro` → `opt_item` (visibility, then modifiers) → `opt_item_without_modifiers`. No node for Item/VisItem:
ATTR/DOC_COMMENT and VISIBILITY are children of the item node. rustc: `ast::Crate { attrs, items }`
(`parse_crate_mod` → `parse_mod`), `ast::Item { attrs, vis, kind: ItemKind }` (`parse_item` → `parse_item_common` →
`parse_item_kind`, item.rs).

Discrepancies:
- R⊂ VisItem lacks item kinds rustc parses (§12.3): `macro` 2.0 (rustc `ItemKind::MacroDef { macro_rules: false }`,
  RA MACRO_DEF), `reuse` delegation (RA ✗), module-level `const { … }` (`ItemKind::ConstBlock`, RA ✗), trait
  aliases, `auto`/`const` traits, `default`/`final`.
- R⊃ Visibility is syntax on every VisItem: `pub impl S {}`, `pub extern "C" {}` ✓ both (E0449 later).
- MacroItem takes no Visibility: `pub macro_rules! m {}` rustc ✗ RECOVERY ("can't qualify macro_rules invocation
  with `pub`"), RA ✗val (MACRO_RULES gets a VISIBILITY child, then a validation error); `pub m!();` ✗ both.
  Modifiers never precede the visibility (`unsafe pub fn` ✗).
- R? `macro_rules` is weak: a definition needs `macro_rules ! IDENT`; `macro_rules! {}` and `macro_rules!();` are
  ordinary calls of a macro named `macro_rules` (✓ both; RA test `macro_rules_as_macro_name`, rustc
  `is_macro_rules_item`).
- A stray `;` after an item is an error at module level (`struct S {};` ✗ both) but an empty statement in blocks;
  inner attributes only before the first item (`fn f() {} #![c]` ✗ both).

#### 1.2 Module, ExternCrate, UseDeclaration

```
Module         = 'unsafe'? 'mod' IDENT (';' | '{' InnerAttribute* Item* '}')
ExternCrate    = 'extern' 'crate' CrateRef AsClause? ';'
CrateRef       = IDENT | 'self'               AsClause = 'as' (IDENT | '_')
UseDeclaration = 'use' UseTree ';'
UseTree        = (SimplePath? '::')? '*'
               | (SimplePath? '::')? '{' (UseTree (',' UseTree)* ','?)? '}'
               | SimplePath ('as' (IDENT | '_'))?
```

ra: MODULE (+ITEM_LIST) `mod_item`; EXTERN_CRATE (NAME_REF, RENAME) `extern_crate`, `opt_rename`; USE / USE_TREE /
USE_TREE_LIST (`use_item::use_`, `use_tree`, `use_tree_list`; `paths::use_path`). rustc: `ItemKind::Mod(Safety,
Ident, ModKind::{Loaded, Unloaded})` `parse_item_mod`; `ItemKind::ExternCrate(Option<Symbol>, Ident)`
`parse_item_extern_crate`, `parse_crate_name_with_dashes`; `ItemKind::Use(UseTree { prefix, kind:
UseTreeKind::{Simple(rename), Nested { items }, Glob} })` `parse_use_item` → `parse_use_tree`,
`parse_use_tree_glob_or_nested`, `parse_use_tree_list`, `parse_rename`.

Discrepancies:
- DIFF `unsafe mod m {}` / `unsafe mod m;`: derivable (prose rejects it), rustc ✓ (rejected in AST validation), RA ✗
  ("expected fn, trait or impl").
- `extern crate foo-bar;` ✗ both (rustc RECOVERY "crate name using dashes"); `extern crate crate;` / `super` /
  `Self` ✗ both; `extern crate self;` without `as` ✓ both (prose requires `as`).
- R? syntax that resolution may reject: `use *;`, `use ::*;`, `use {a, b};`, `use a::{};`, `use a::{{b}};`,
  `use a::self;`, `use self;`, `use crate;` ✓ both.
- R⊂ rustc's `PathStyle::Mod` accepts `Self` (not a SimplePathSegment): `use Self::A;` rustc ✓ RA ✗
  (`is_use_path_start` lacks `Self`); RA is inconsistent: `use a::Self;` ✓, `use a::{Self};` ✗.
- Consistent ✗: `use a::*::b;`, `use a as b as c;`, `use a::<b>;`, `use $crate::a;` (source level).

#### 1.3 Function

```
Function           = FunctionQualifiers 'fn' IDENT GenericParams? '(' FunctionParameters? ')'
                     FunctionReturnType? WhereClause? (BlockExpression | ';')
FunctionQualifiers = 'const'? 'async'? ItemSafety? ('extern' Abi?)?
ItemSafety         = 'safe' | 'unsafe'
Abi                = STRING                                   // no suffix
FunctionParameters = SelfParam ','? | (SelfParam ',')? FunctionParam (',' FunctionParam)* ','?
SelfParam          = OuterAttribute* (ShorthandSelf | TypedSelf)
ShorthandSelf      = ('&' LIFETIME_IDENT?)? 'mut'? 'self'
TypedSelf          = 'mut'? 'self' ':' Type
FunctionParam      = OuterAttribute* (FunctionParamPattern | '...' | Type)  // bare Type: 2015 only
FunctionParamPattern = PatternNoTopAlt ':' (Type | '...')
FunctionReturnType = '->' Type
```

ra: FN `items::fn_`; qualifiers are tokens in FN collected by `opt_item` (DEFAULT_KW, FINAL_KW, CONST_KW, ASYNC_KW,
GEN_KW, UNSAFE_KW, SAFE_KW, ABI); ABI `abi`; PARAM_LIST `params::param_list_fn_def` → `list_(Flavor::FnDef)`;
SELF_PARAM (NAME `self`) `opt_self_param`; PARAM `param`, `variadic_param`; RET_TYPE `opt_ret_type` (+RECOVERY
`opt_no_arrow_ret_type`). rustc: `ItemKind::Fn(Box<Fn { defaultness, ident, generics, sig: FnSig { header: FnHeader
{ constness, coroutine_marker, safety, ext }, decl: FnDecl { inputs: [Param], output: FnRetTy } }, contract, body
}>)`; `parse_fn` (function.rs) ← `check_fn_front_matter`, `parse_fn_front_matter`; `parse_fn_decl` →
`parse_fn_params` → `parse_param_general` / `parse_self_param` (self is a `Param`; `Param::to_self` →
`SelfKind::{Value, Region, Pinned, Explicit}`); `parse_ret_ty`; `parse_contract`; `parse_fn_body`.

Discrepancies:
- Qualifier order is fixed in both: `async const fn`, `unsafe const fn`, `extern "C" unsafe fn` ✗ (rustc RECOVERY
  with a reorder suggestion); `const async unsafe extern "C" fn` ✓ both.
- R⊂ extra qualifiers (§12.3): `gen fn`, `async gen fn`, `default fn`, `final fn` ✓ both; contracts
  (`contract_requires {…} contract_ensures e` before the body) rustc ✓ RA ✗; `&pin mut self` rustc ✓ RA ✗.
- R⊃ `safe fn f() {}` outside extern blocks ✓ both (prose-only rule). `async fn` in 2015 ✗ both (rustc RECOVERY
  "`async fn` is not permitted in Rust 2015").
- DIFF anonymous parameters (2015): `trait T { fn f(u8); }` rustc ✓ in 2015 (✗ 2018+), RA ✗ in every edition
  (`Flavor::FnDef` always wants `pat ':' type`, "omitted param idents are not supported").
- DIFF `fn f(A | B: u8) {}` rustc ✗ ("function parameters require top-level or-patterns in parentheses",
  `tests/ui/or-patterns/or-patterns-syntactic-fail.rs`), RA ✓ (`param` uses `patterns::pattern`). The Reference
  (PatternNoTopAlt) agrees with rustc.
- R⊃ `...` in any position and any function: `fn f(...) {}`, `extern { fn f(..., x: u8); }` ✓ both (position/ABI
  checked later; C-variadic definitions are stable since 1.99).
- `self` must come first: `fn f(x: u8, self) {}` rustc ✗ ("unexpected `self` parameter in function"), RA ✗ ("missing
  type"); `fn f(&self: Self)`, `fn f(&mut 'a self)`, `fn f(ref self)` ✗ both; `fn f(#[a] self)`,
  `fn f(mut self: Self)` ✓.
- DIFF the return type is `Type` in the Reference and rustc (`parse_ret_ty(AllowPlus::Yes)`), but RA's
  `opt_ret_type` always uses `type_no_bounds`: `fn f() -> Tr + Send {}` rustc ✓ RA ✗ (`impl A + B` and `dyn A + B`
  still work in RA because they parse their own bound lists).
- DIFF Abi suffix: `extern "C"x fn f() {}` rustc ✗ ("suffixes on string literals are invalid"), RA ✓; `extern b"C"`,
  `extern c"C"` ✗ both; `extern r"C"` ✓ both.

#### 1.4 TypeAlias, ConstantItem, StaticItem

```
TypeAlias    = 'type' IDENT GenericParams? (':' Bounds?)? WhereClause? ('=' Type WhereClause?)? ';'
ConstantItem = 'const' (IDENT | '_') ':' Type ('=' Expression)? ';'
StaticItem   = ItemSafety? 'static' 'mut'? IDENT ':' Type ('=' Expression)? ';'
```

ra: TYPE_ALIAS `type_alias`; CONST `consts::konst`; STATIC `consts::static_` (both `const_or_static`). rustc:
`ItemKind::TyAlias(Box<TyAlias { defaultness, ident, generics, bounds, ty, after_where_clause }>)`
`parse_type_alias`; `ItemKind::Const(Box<ConstItem { defaultness, ident, generics, ty, body }>)` `parse_const_item`;
`ItemKind::Static(Box<StaticItem { safety, mutability, ident, ty, expr }>)` `parse_global_static_front_matter`,
`parse_static_item`.

Discrepancies:
- Both where-clause positions of TypeAlias parse, even together: `type A where T: Copy = u8 where T: Copy;` ✓ both
  (the leading one is deprecated, checked later).
- R⊂ generic const items `const C<T>: u8 = 1 where T: Copy;` ✓ both (RA tests `generic_const`,
  `const_where_clause`). DIFF `type const C: u8 = 1;` RA ✓ (test `type_const`), rustc ✗ at this commit.
- R⊃ bodiless free items `const X: u8;`, `fn f();`, `type T;` and `unsafe static X: u8 = 1;` /
  `safe static X: u8 = 1;` outside extern blocks ✓ both.
- `const X = 1;` / `static X = 1;` ✗ both (RECOVERY "missing type"); `static _: u8 = 1;` ✗ both (only `const` takes
  `_`); `const mut X` ✗ both (RA ✗val).

#### 1.5 Struct, Union

```
Struct       = StructStruct | TupleStruct
StructStruct = 'struct' IDENT GenericParams? WhereClause? ('{' StructFields? '}' | ';')
TupleStruct  = 'struct' IDENT GenericParams? '(' TupleFields? ')' WhereClause? ';'
StructFields = StructField (',' StructField)* ','?   StructField = OuterAttribute* Visibility? IDENT ':' Type
TupleFields  = TupleField (',' TupleField)* ','?     TupleField  = OuterAttribute* Visibility? Type
Union        = 'union' IDENT GenericParams? WhereClause? '{' StructFields? '}'
```

ra: STRUCT / UNION (`adt::strukt`, `adt::union`, `struct_or_union`), RECORD_FIELD_LIST / RECORD_FIELD
(`record_field_list`), TUPLE_FIELD_LIST / TUPLE_FIELD (`tuple_field_list` with `opt_visibility(p, true)`). rustc:
`ItemKind::Struct(Ident, Generics, VariantData)` / `Union`, `VariantData::{Struct{fields}, Tuple(fields, _),
Unit(_)}`, `FieldDef { vis, ident: Option<Ident>, ty, extras: Option<FieldDefExtras { safety, mut_restriction,
default }> }`; `parse_item_struct`, `parse_item_union`, `parse_record_struct_body`, `parse_tuple_struct_body`,
`parse_field_def` → `parse_single_struct_field` → `parse_name_and_ty`, `parse_unsafe_field`.

Discrepancies:
- R? `union` is weak: an item only when followed by an identifier (rustc `is_kw_followed_by_ident(kw::Union)`, RA
  `nth(1) == IDENT`); `union U;`, `union U(u8);` ✗ both.
- R⊂ field extensions (§12.3): default values (record ✓ both; tuple `struct S(u8 = 1);` rustc ✓ RA ✗), `unsafe`
  fields, `mut(..)` restrictions (RA MUT_RESTRICTION before or after `unsafe`).
- `struct S { _: u8 }` (removed unnamed fields) and `struct S { m!() }` ✗ both.
- Consistent oddity: `struct S<T> where T: Copy (T);` ✓ both, as a unit struct whose bound is the parenthesized-args
  path `Copy(T)`.

#### 1.6 Enumeration

```
Enumeration      = 'enum' IDENT GenericParams? WhereClause? '{' EnumVariants? '}'
EnumVariants     = EnumVariant (',' EnumVariant)* ','?
EnumVariant      = OuterAttribute* Visibility? IDENT (EnumVariantTuple | EnumVariantStruct)? EnumVariantDiscriminant?
EnumVariantTuple = '(' TupleFields? ')'   EnumVariantStruct = '{' StructFields? '}'   EnumVariantDiscriminant = '=' Expression
```

ra: ENUM `adt::enum_`, VARIANT_LIST / VARIANT (`variant_list`), discriminant in CONST_ARG. rustc:
`ItemKind::Enum(Ident, Generics, EnumDef)`, `Variant { vis, ident, data: VariantData, disr_expr: Option<AnonConst>
}`; `parse_item_enum`, `parse_enum_variant` (`parse_field_ident`).

Discrepancies:
- DIFF `enum E { pub A }`: derivable (prose rejects), rustc ✓ (later error), RA ✗ (`variant` never parses a
  visibility).
- R⊂ `enum E { _ }` (UNSTABLE unnamed_enum_variants) ✓ both (`parse_field_ident` exempts `_` for enums).
- Discriminants on tuple/struct variants ✓ in all three (`enum E { A { x: u8 } = 1 }`); `enum E { m!() }` ✗ both
  (rustc RECOVERY "macros cannot expand to enum variants").

#### 1.7 Trait

```
Trait = 'unsafe'? 'trait' IDENT GenericParams? (':' Bounds?)? WhereClause? '{' InnerAttribute* AssociatedItem* '}'
```

ra: TRAIT `traits::trait_` (`unsafe`, `auto`, `const`, IMPL_RESTRICTION come from `opt_item`), ASSOC_ITEM_LIST
`assoc_item_list`. rustc: `ItemKind::Trait(Box<Trait { impl_restriction, constness, safety, is_auto, ident,
generics, bounds, items }>)`, `ItemKind::TraitAlias`; `check_trait_front_matter`, `parse_item_trait`.

Discrepancies:
- R⊂ (§12.3, ✓ both): `auto trait`, `const trait`, `pub impl(crate) trait`, trait aliases `trait T = A + B;` /
  `trait T = where Self: A;` (RA reuses TRAIT with `=` and TYPE_BOUND_LIST).
- `trait T: {}` (empty bounds) ✓ both, as in the Reference.

#### 1.8 Implementation

```
Implementation = InherentImpl | TraitImpl
InherentImpl   = 'impl' GenericParams? Type WhereClause? '{' InnerAttribute* AssociatedItem* '}'
TraitImpl      = 'unsafe'? 'impl' GenericParams? '!'? TypePath 'for' Type WhereClause?
                 '{' InnerAttribute* AssociatedItem* '}'
```

ra: IMPL `traits::impl_`; generics vs qualified path decided by `not_a_qualified_path`; trait and self type both
parsed by `impl_type` → `types::type_`. rustc: `ItemKind::Impl(Impl { generics, constness, of_trait:
Option<Box<TraitImplHeader { defaultness, safety, polarity, trait_ref }>>, self_ty, items })`;
`check_impl_frontmatter`, `parse_item_impl`, `parse_polarity`; the trait is parsed as a type and converted to a
path.

Discrepancies:
- DIFF rustc rejects at parse time what the Reference excludes, RA accepts: `unsafe impl S {}` ("inherent impls
  cannot be unsafe"), `impl !S {}` ("inherent impls cannot be negative"), `impl (T) for S {}`,
  `impl dyn T for S {}`, `impl &T for S {}`, `impl <T as Tr>::A for S {}`, `impl Tr<u8> + Send for S {}` (rustc ✗
  "expected a trait, found type", RA ✓).
- DIFF const impls: rustc now parses `const impl T for S {}` / `const unsafe impl …` and rejects
  `impl const T for S {}`; RA accepts both (test `impl_item_const`).
- DIFF `impl Tr for impl A {}` rustc ✓ (rejected later), RA ✗ (`impl_type` refuses `impl`).
- R? `impl <T>::A {}`: generics or qualified self type? Both choose generics `impl<T> ::A` (rustc AST
  `GenericParam T` + `Ty::Path ::A`; RA `not_a_qualified_path`).
- `impl ! {}` (inherent impl for `!`) ✓ both; `impl for S {}` ✗ both; `default impl` ✓ both.

#### 1.9 ExternBlock and AssociatedItem

```
ExternBlock    = 'unsafe'? 'extern' Abi? '{' InnerAttribute* ExternalItem* '}'
ExternalItem   = OuterAttribute* (MacroInvocationSemi | Visibility? StaticItem | Visibility? Function)
AssociatedItem = OuterAttribute* (MacroInvocationSemi | Visibility? (TypeAlias | ConstantItem | Function))
```

ra: EXTERN_BLOCK + EXTERN_ITEM_LIST (`extern_item_list` → `mod_contents`), ASSOC_ITEM_LIST (`assoc_item_list` →
`item_or_macro`): RA accepts *any* item kind in both lists. rustc: `ItemKind::ForeignMod(ForeignMod { safety, abi,
items })`, `ForeignItemKind::{Static, Fn, TyAlias, MacCall}` (`parse_item_foreign_mod`, `parse_foreign_item`);
`AssocItemKind::{Const, Fn, Type, MacCall, Delegation, DelegationMac}` (`parse_impl_item` / `parse_trait_item` →
`parse_assoc_item`, `parse_item_list`).

Discrepancies:
- DIFF rustc ✗ at parse time, RA ✓: `extern { const X: u8; }` ("extern items cannot be `const`"),
  `extern { struct S; }`, `trait T { static X: u8; }` / `impl S { static X: u8 = 1; }` ("associated `static` items
  are not allowed", `tests/ui/parser/assoc/assoc-static-semantic-fail.rs`), `trait T { struct S; }` ("struct is not
  supported in `trait`s or `impl`s").
- R⊂ `extern { type T; }`, `default fn`/`type`/`const` in impls ✓ both; `reuse T::f;` in impls rustc ✓ RA ✗.
- R⊃ bodies, initializers and visibilities that semantics forbid: `extern { fn f() {} }`,
  `extern { static X: u8 = 1; }`, `trait T { pub fn f(); }` ✓ both; `impl T for S { pub fn f() {} }` rustc ✓, RA
  ✗val ("Unnecessary visibility qualifier").

### 2. Visibility

```
Visibility = 'pub' ( '(' ('crate' | 'self' | 'super' | 'in' SimplePath) ')' )?
```

ra: VISIBILITY / VISIBILITY_INNER, `opt_visibility(p, in_tuple_field)` → `opt_visibility_inner` (paths via
`paths::vis_path`, Mode::Vis). rustc: `Visibility { kind: VisibilityKind::{Public, Restricted { path, shorthand },
Inherited} }`, `parse_visibility(FollowedByType)` (mod.rs), RECOVERY `recover_incorrect_vis_restriction`.

Discrepancies:
- R? In tuple fields `pub (` is ambiguous with a parenthesized type. Both take `pub(crate|self|super)` as a
  restriction only when the next token after the keyword is `)` and `pub(in` always, so `struct S(pub (crate::A));`
  = `pub` + type `(crate::A)` (✓ both) and `struct S(pub (crate));`, `struct S(pub (self));` are errors in both,
  although the Reference derives them as `pub` + parenthesized type `(crate)` (R⊃).
- DIFF/RECOVERY `pub(foo) fn f() {}` rustc ✗ RECOVERY "incorrect visibility restriction"; RA parses VISIBILITY_INNER
  with path `foo` (`opt_visibility_inner` accepts IDENT) and reports it in validation (RA ✗val). Outside tuple
  fields RA accepts `pub(ident)` syntactically.
- `pub()` ✗ both; `pub(crate::a)` ✗ both (needs `in`).
- `crate fn f() {}` (old `crate` visibility) ✗ both.
- R⊂ rustc also parses the same restriction syntax after `impl` / `mut` (IMPL_RESTRICTION, MUT_RESTRICTION;
  `parse_impl_restriction`, `parse_mut_restriction` → `parse_restriction`).

### 3. Attributes, meta items, conditional compilation

#### 3.1 Attribute syntax

```
InnerAttribute = '#' '!' '[' Attr ']'        OuterAttribute = '#' '[' Attr ']'
Attr           = SimplePath AttrInput? | 'unsafe' '(' SimplePath AttrInput? ')'
AttrInput      = DelimTokenTree | '=' Expression
```

ra: ATTR (`attributes::attr`, `inner_attrs`, `outer_attrs`; doc comments are DOC_COMMENT nodes), meta via
`attributes::meta`: UNSAFE_META, PATH_META, KEY_VALUE_META (`Path '=' Expr`), TOKEN_TREE_META (`Path TokenTree`),
plus CFG_META / CFG_ATTR_META (§3.3). rustc: `Attribute { kind: AttrKind::{Normal(NormalAttr { item: AttrItem {
unsafety, path, args: AttrArgs::{Empty, Delimited(DelimArgs), Eq { expr }} } }), DocComment(..)}, style }`;
`parse_outer_attributes`, `parse_inner_attributes`, `parse_attribute`, `parse_attr_item` (attr.rs),
`parse_attr_args` (mod.rs).

Discrepancies:
- `= Expression` really is any expression at parse time: `#[a = 1 + 1]`, `#[a = b]`, `#[a = m!()]`, `#[a = 1u8]` ✓
  both (value restrictions are applied by attribute parsing later).
- The path is a mod-style path without generic args: `#[a::<b>]` ✗ both. rustc's `PathStyle::Mod` also takes `Self`
  (`#[Self]`, `#[self::a]` ✓ both); `#[$crate::a]` ✗ at source level.
- `#[unsafe no_mangle]` ✗ both; `#[]` ✗ both; `#[r#unsafe]` ✓ (raw identifier path).
- Inner attribute placement: rustc rejects `#![...]` after the first statement of a block, inside `(..)`/`[..]`, in
  struct bodies and struct literals ("an inner attribute is not permitted in this context"); RA ✗ too (it never
  tries `#!` there). Allowed in both after `{` of blocks, match bodies, impls, traits, extern blocks
  (`fn f() { match x { #![a] _ => {} } }` ✓ both).
- Which *block expressions* may carry inner attributes: see §8.2 (Reference list, RA validation and rustc's parser
  all differ).

#### 3.2 Meta item grammars (attribute-specific)

```
MetaItem    = SimplePath | SimplePath '=' Expression | SimplePath '(' MetaSeq? ')'
MetaSeq     = MetaItemInner (',' MetaItemInner)* ','?      MetaItemInner = MetaItem | Expression
MetaWord = IDENT   MetaNameValueStr = IDENT '=' STRING
MetaListPaths = IDENT '(' (SimplePath (',' SimplePath)* ','?)? ')'
MetaListIdents = IDENT '(' (IDENT (',' IDENT)* ','?)? ')'
MetaListNameValueStr = IDENT '(' (MetaNameValueStr (',' MetaNameValueStr)* ','?)? ')'
InlineAttribute = 'inline' ('(' ('always' | 'never') ')')?
OptimizeAttribute = 'optimize' '(' ('size' | 'speed' | 'none') ')'
CollapseDebuginfoAttribute = 'collapse_debuginfo' '(' ('yes' | 'no' | 'external') ')'
ProcMacroDeriveAttribute = 'proc_macro_derive' '(' IDENT (',' 'attributes' '(' (IDENT (',' IDENT)* ','?)? ')')? ','? ')'
```

ra: none of these are parsed by the parser: attribute arguments stay a TOKEN_TREE inside TOKEN_TREE_META (except
cfg/cfg_attr). rustc: not parsed by the item parser either; they are interpreted after parsing by
`rustc_attr_parsing` (and `Parser::parse_meta_item`, `parse_meta_item_kind`, `parse_meta_item_inner`,
`parse_meta_seq_top`, `parse_unsuffixed_meta_item_lit` in attr.rs) into `MetaItem { path, kind: MetaItemKind::{Word,
List(MetaItemInner*), NameValue(MetaItemLit)} }`.

Discrepancies:
- R? These are semantic grammars over a DelimTokenTree, not part of the context-free syntax: `#[inline(sometimes)]`,
  `#[optimize(fast)]` parse in both. rustc's meta parser additionally rejects suffixed literals in name-value
  position and requires literals (not expressions) except where a macro call is permitted
  (`#[doc = include_str!(..)]`).

#### 3.3 Conditional compilation

```
ConfigurationPredicate = ConfigurationOption | ConfigurationAll | ConfigurationAny
                       | ConfigurationNot | 'true' | 'false'
ConfigurationOption    = IDENT ('=' STRING)?
ConfigurationAll = 'all' '(' ConfigurationPredicateList? ')'   ConfigurationAny = 'any' '(' … ')'
ConfigurationNot = 'not' '(' ConfigurationPredicate ')'
ConfigurationPredicateList = ConfigurationPredicate (',' ConfigurationPredicate)* ','?
CfgAttribute     = 'cfg' '(' ConfigurationPredicate ')'
CfgAttrAttribute = 'cfg_attr' '(' ConfigurationPredicate ',' CfgAttrs? ')'
CfgAttrs         = Attr (',' Attr)* ','?
CfgSelect        = CfgSelectArms?          // body of cfg_select! { … }
CfgSelectArms    = CfgSelectConfigurationPredicate '=>'
                   ( '{' TokenTree '}' ','? CfgSelectArms?
                   | ExpressionWithBlockNoAttrs ','? CfgSelectArms?
                   | ExpressionWithoutBlockNoAttrs (',' CfgSelectArms?)? )
CfgSelectConfigurationPredicate = ConfigurationPredicate | '_'
```

ra: parsed *in the parser*: `meta` dispatches on contextual `cfg` / `cfg_attr` followed by `(` to `cfg_meta`
(CFG_META) / `cfg_attr_meta` (CFG_ATTR_META); predicates by `cfg_predicate`: CFG_ATOM (`IDENT ('=' STRING)?` or
`true`/`false`) and CFG_COMPOSITE (any `IDENT '(' list ')'`). The same predicate parser serves `k#cfg(..)`
expressions (CFG_PRED_EXPR) and patterns (CFG_PRED_PAT). `cfg_select!` is an ordinary MACRO_CALL. rustc: attribute
arguments are token trees for the parser; `cfg`/`cfg_attr` are parsed at cfg-stripping time (`rustc_attr_parsing`);
`cfg_select!` arms by `rustc_attr_parsing/src/attributes/cfg_select.rs::parse_cfg_select` with
`Parser::parse_cfg_select_branch_rhs` (parser/cfg_select.rs).

Discrepancies:
- DIFF RA rejects malformed predicates at parse time, rustc's parser does not look inside: `#[cfg(a = 1)]`,
  `#[cfg()]`, `#[cfg(a b)]`, `#[cfg_attr(a)]` rustc ✓ (rejected later by attribute parsing) vs RA ✗. RA accepts
  `#[cfg(not(a, b))]` and `#[cfg(foo(a))]` (composite keyword and arity unchecked) and a trailing comma `#[cfg(a,)]`
  that the Reference's CfgAttribute lacks.
- `true`/`false` predicates (stable 1.88) are in the Reference and RA (CFG_ATOM).
- CfgSelect: rustc's arm rule matches the Reference's split: a `{…}` arm or a block-like expression
  (`classify::expr_is_complete`) needs no comma; others need one unless last. Like statements, async blocks are
  *not* block-like there.

### 4. Generic parameters, where clauses, bounds

#### 4.1 GenericParams

```
GenericParams = '<' (GenericParam (',' GenericParam)* ','?)? '>'
GenericParam  = OuterAttribute* (LifetimeParam | TypeParam | ConstParam)
LifetimeParam = Lifetime (':' LifetimeBounds?)?
TypeParam     = IDENT (':' Bounds?)? ('=' Type)?
ConstParam    = 'const' IDENT ':' Type ('=' (BlockExpression | IDENT | '-'? LiteralExpression))?
```

ra: GENERIC_PARAM_LIST `generic_param_list` (via `delimited`), LIFETIME_PARAM `lifetime_param` (+ `lifetime_bounds`
→ TYPE_BOUND_LIST), TYPE_PARAM `type_param`, CONST_PARAM `const_param` (default wrapped in CONST_ARG by
`generic_args::const_arg`). rustc: `Generics { params, where_clause }`, `GenericParam { attrs, ident, bounds, kind:
GenericParamKind::{Lifetime, Type { default }, Const { ty, default } } }`; `parse_generics` → `parse_generic_params`
→ `parse_lt_param_bounds`, `parse_ty_param`, `parse_const_param` (generics.rs).

Discrepancies:
- R⊃ order is not syntax: `struct S<T, 'a>;`, `struct S<const N: u8, T>;` ✓ both.
- R⊃ `'static`/`'_` are Lifetimes, hence derivable as parameters: `fn f<'static>() {}`, `fn f<'_>() {}` ✓ both
  (rejected later).
- DIFF ConstParam defaults: rustc follows the Reference (`= N`, `= {1}`, `= -1` ✓; `= a::B` and `= 1 + 1` ✗
  "expressions must be enclosed in braces"); RA accepts any path (`const_arg_expr` → PATH_EXPR, test
  `const_param_default_path`), ✗ on `1 + 1`.
- R? in impl headers `<` may start generics or a qualified self type (§1.8).

#### 4.2 WhereClause

```
WhereClause              = 'where' (WhereClauseItem ',')* WhereClauseItem?
WhereClauseItem          = LifetimeWhereClauseItem | TypeBoundWhereClauseItem
LifetimeWhereClauseItem  = Lifetime ':' LifetimeBounds?
TypeBoundWhereClauseItem = ForLifetimes? Type ':' Bounds?
```

ra: WHERE_CLAUSE / WHERE_PRED (`opt_where_clause`, `where_predicate`; FOR_BINDER via `types::for_binder`). rustc:
`WhereClause { predicates: [WherePredicate { attrs, kind: WherePredicateKind::{BoundPredicate(WhereBoundPredicate {
bound_generic_params, bounded_ty, bounds }), RegionPredicate(WhereRegionPredicate)} }] }`; `parse_where_clause` →
`parse_where_clause_common` → `parse_where_clause_predicates` → `parse_ty_where_predicate_kind`.

Discrepancies:
- R⊂/DIFF attributes on predicates `fn f() where #[cfg(a)] T: Copy {}` (UNSTABLE where_clause_attrs): rustc ✓, RA ✗.
- RECOVERY `where T = U` / `where T == U` ✗ both (rustc "general type equality constraints are not supported",
  `tests/ui/parser/equality-predicates-0.rs`).
- `for<'a> 'a: 'b` ✗ both (ForLifetimes only before a type).
- Empty bound lists `where 'a:` / `where T:` and an empty clause `impl<T> Tr for T where {}` ✓ both.

#### 4.3 Bounds

```
Bounds         = Bound ('+' Bound)* '+'?
Bound          = Lifetime | TraitBound | UseBound
TraitBound     = ('?' | ForLifetimes)? TypePath | '(' ('?' | ForLifetimes)? TypePath ')'
LifetimeBounds = (Lifetime '+')* Lifetime?
Lifetime       = LIFETIME_IDENT                // incl. 'static, '_
UseBound       = 'use' UseBoundGenericArgs
UseBoundGenericArgs = '<' '>' | '<' (UseBoundGenericArg ',')* UseBoundGenericArg ','? '>'
UseBoundGenericArg  = Lifetime | IDENT | 'Self'
ForLifetimes   = 'for' GenericParams
```

ra: TYPE_BOUND_LIST / TYPE_BOUND (`bounds`, `bounds_without_colon(_m)`, `type_bound`, `path_type_bound`),
USE_BOUND_GENERIC_ARGS (inside `type_bound`), LIFETIME, FOR_BINDER (`types::for_binder`). rustc:
`GenericBound::{Trait(PolyTraitRef { bound_generic_params, modifiers: TraitBoundModifiers { constness, asyncness,
polarity }, trait_ref, parens }), Outlives(Lifetime), Use(Vec<PreciseCapturingArg::{Lifetime, Arg}>)}`;
`parse_generic_bounds` → `parse_generic_bounds_common` → `parse_generic_bound` → `parse_lifetime_bound` /
`parse_trait_bound` (`parse_higher_ranked_binder`, `parse_trait_bound_modifiers`, `parse_bound_constness`) /
`parse_use_bound` (ty.rs).

Discrepancies:
- DIFF `T: for<'a> ?Sized`: Reference excludes, rustc ✗ ("`for<...>` binder not allowed with `?`"), RA ✓ (test
  `question_for_type_trait_bound`). `T: ?for<'a> Sized` ✗ both.
- DIFF parenthesized lifetime `T: ('a)`: Reference excludes, rustc ✗ RECOVERY ("lifetime bounds may not be
  parenthesized"), RA ✓.
- R⊂ modifiers rustc parses: `[const]`, `~const` (old spelling), `const` (UNSTABLE const_trait_impl), `async`
  (UNSTABLE async_trait_bounds, after constness: `const async A` ✓, `async const A` ✗), `!Trait` (internal
  negative_bounds; rustc ✓ RA ✗). `?const` ✗ both.
- Consistent: ForLifetimes is `for GenericParams`, so type parameters in binders are derivable, and both parsers
  accept them: `fn f<T: for<U> Tr<U>>() {}`, `type A = for<T> fn(T);` ✓ (UNSTABLE non_lifetime_binders).
- R? `use<..>` arguments: RA parses `Lifetime | NameRef` (IDENT or `Self`); rustc parses them with the
  generic-argument parser and converts. `T: ?use<>` ✗ both.

### 5. Paths

```
SimplePath        = '::'? SimplePathSegment ('::' SimplePathSegment)*
SimplePathSegment = IDENT | 'super' | 'self' | 'crate' | '$crate'
PathInExpression  = '::'? PathExprSegment ('::' PathExprSegment)*
PathExprSegment   = PathIdentSegment ('::' GenericArgs)?
PathIdentSegment  = IDENT | 'super' | 'self' | 'Self' | 'crate' | '$crate'
GenericArgs       = '<' GenericArgList? '>' | '(' TypeList? ')' ('->' TypeNoBounds)?
GenericArgList    = (GenericArg ',')* GenericArg ','?        TypeList = (Type ',')* Type ','?
GenericArg        = Lifetime | Type | GenericArgsConst | GenericArgsBinding | GenericArgsBounds
GenericArgsConst  = BlockExpression | LiteralExpression | '-' LiteralExpression | SimplePathSegment
GenericArgsBinding = TypePathSegment '=' Type
GenericArgsBounds  = TypePathSegment ':' Bounds?
QualifiedPathInExpression = QualifiedPathType ('::' PathExprSegment)+
QualifiedPathType   = '<' Type ('as' TypePath)? '>'
QualifiedPathInType = QualifiedPathType ('::' TypePathSegment)+
TypePath          = '::'? TypePathSegment ('::' TypePathSegment)*
TypePathSegment   = PathIdentSegment ('::'? GenericArgs)?
```

ra: PATH is left-nested (`Path = (qualifier:Path '::')? segment:PathSegment`), PATH_SEGMENT with NAME_REF or
TYPE_ANCHOR (`<T as Tr>`), GENERIC_ARG_LIST, PARENTHESIZED_ARG_LIST (+RET_TYPE), RETURN_TYPE_SYNTAX `(..)`, TYPE_ARG
/ LIFETIME_ARG / CONST_ARG / ASSOC_TYPE_ARG. One function, five modes: `paths::{use_path, vis_path, attr_path,
type_path, expr_path}` → `path(p, Mode)` → `path_segment`, `path_for_qualifier`; arguments `opt_path_args` →
Mode::Type `opt_path_type_args` (`<`, `::<`, `(`, `::(`), Mode::Expr `generic_args::opt_generic_arg_list_expr`
(`::<` only), none for Use/Attr/Vis; `generic_arg`, `const_arg(_expr)`, `type_arg`, `lifetime_arg`. rustc: `Path {
segments: [PathSegment { ident, args: Option<GenericArgs> }] }` plus `QSelf { ty, position }` stored next to the
path (`ExprKind::Path(Option<QSelf>, Path)`, same in TyKind/PatKind);
`GenericArgs::{AngleBracketed(AngleBracketedArgs { args: [AngleBracketedArg::{Arg(GenericArg::{ Lifetime, Type,
Const(AnonConst)}), Constraint(AssocItemConstraint { ident, gen_args, kind: AssocItemConstraintKind::{Equality {
term: Term::{Ty, Const} }, Bound { bounds }} })}] }), Parenthesized(ParenthesizedArgs { inputs, output }),
ParenthesizedElided(span)}`; `parse_path(PathStyle::{Expr, Type, Mod, Pat})` → `parse_path_inner` →
`parse_path_segments` → `parse_path_segment` → `parse_angle_args` → `parse_angle_arg` / `parse_generic_arg` /
`parse_const_arg` / `parse_assoc_equality_term`; `parse_qpath` (path.rs).

Discrepancies:
- R? The Reference has four path families; RA has one PATH shape (NAME_REF segments; definitions use NAME, §12) and
  rustc one `Path` + optional `QSelf`. The family is a property of the parse context (PathStyle / Mode), not of the
  tree.
- DIFF turbofish in expressions: `Vec<u8>::new()` rustc ✗ RECOVERY (chained comparison with a turbofish suggestion),
  RA ✓ as `(Vec < u8) > ::new()` (no chained-comparison check).
- DIFF parenthesized args in an expression path, derivable from PathExprSegment: `let x = Fn::(u8);` rustc ✓
  (`GenericArgs::Parenthesized`, rejected later), RA ✗ (Mode::Expr only looks for `::<`).
- `<T>` without a segment ✗ both ("expected `::`"); the trait in QualifiedPathType must be a path:
  `<T as ?Sized>::A`, `<T as dyn Tr>::A` ✗ both.
- Keyword segments: `a::super::b` ✓ both; `a::crate` rustc ✓, RA ✗val ("The `crate` keyword is only allowed as the
  first segment of a path"); Reference prose restricts both.
- R⊂ return type notation `T::method(..)` (UNSTABLE return_type_notation) in types, where clauses and bindings
  (`Tr<method(..): Send>`, `where T::method(..): Send`) ✓ both.
- GenericArgsConst: `{1 + 1}`, literals incl. `'a'`, `"a"`, `true`, `-1`, `-1.5` ✓ both; `Foo<1 + 1>`, `Foo<-x>` ✗
  both (rustc "expressions must be enclosed in braces"). R? a lone `N` matches both Type and SimplePathSegment: both
  parsers build a type path (rustc `GenericArg::Type`, RA TYPE_ARG/PATH_TYPE) and resolution reclassifies it.
- Bindings/bounds: `Foo<Item<u8> = u8>`, `Foo<Item: Copy>`, `Foo<Item(u8) -> u8: Copy>`, `Foo<Item = impl Tr>` ✓
  both. R⊂ const equality `Foo<N = 3>` / `Foo<N = {3}>` ✓ both (`Term::Const`; gated as associated_const_equality,
  now merged into gca_min_const_items); the Reference requires `= Type`. A path before `=` (`Foo<a::B = u8>`) ✗
  both.
- `Foo<>` ✓, `Foo<,>` ✗ both; `Foo<_>` ✓ (inferred type or const).
- R⊂ rustc's Mod-style paths also accept `Self` (§1.2, §10).

### 6. Types

```
Type         = TypeNoBounds | ImplTraitType | TraitObjectType
TypeNoBounds = ParenthesizedType | ImplTraitTypeOneBound | TraitObjectTypeOneBound | TypePath
             | TupleType | NeverType | RawPointerType | ReferenceType | ArrayType | SliceType
             | InferredType | QualifiedPathInType | BareFunctionType | MacroInvocation
ParenthesizedType = '(' Type ')'          TupleType = '(' ')' | '(' (Type ',')+ Type? ')'
NeverType = '!'    InferredType = '_'     SliceType = '[' Type ']'    ArrayType = '[' Type ';' Expression ']'
RawPointerType = '*' ('mut' | 'const') TypeNoBounds
ReferenceType  = '&' Lifetime? 'mut'? TypeNoBounds
ImplTraitType  = 'impl' Bounds?           ImplTraitTypeOneBound   = 'impl' TraitBound?
TraitObjectType = Bounds | 'dyn' Bounds?  TraitObjectTypeOneBound = TraitBound | 'dyn' TraitBound?
                  // bare forms: editions <= 2018; `dyn`: keyword from 2018 (weak in 2015)
BareFunctionType = ForLifetimes? FunctionTypeQualifiers 'fn'
                   '(' FunctionParametersMaybeNamedVariadic? ')' BareFunctionReturnType?
FunctionTypeQualifiers = 'unsafe'? ('extern' Abi?)?      BareFunctionReturnType = '->' TypeNoBounds
FunctionParametersMaybeNamedVariadic = MaybeNamedFunctionParameters | MaybeNamedFunctionParametersVariadic
MaybeNamedFunctionParameters = MaybeNamedParam (',' MaybeNamedParam)* ','?
MaybeNamedParam = OuterAttribute* ((IDENT | '_') ':')? Type
MaybeNamedFunctionParametersVariadic = (MaybeNamedParam ',')* MaybeNamedParam ',' OuterAttribute* '...'
```

ra: `types::type_` / `type_no_bounds` → `type_with_bounds_cond(allow_bounds)`: PAREN_TYPE / TUPLE_TYPE
(`paren_or_tuple_type`, decided by comma count), NEVER_TYPE, PTR_TYPE, REF_TYPE, ARRAY_TYPE (length in CONST_ARG) /
SLICE_TYPE (`array_or_slice_type`), INFER_TYPE, FN_PTR_TYPE (`fn_ptr_type`, PARAM_LIST via `param_list_fn_ptr`),
FOR_TYPE (`for_type`: FOR_BINDER + type), IMPL_TRAIT_TYPE, DYN_TRAIT_TYPE (`dyn_trait_type`; 2015 contextual `dyn`
via `is_dyn_weak` → `dyn_trait_type_weak`; `bare_dyn_trait_type` for a leading lifetime;
`opt_type_bounds_as_dyn_trait_type` turns `Path + ...` into a bare object), PATH_TYPE (`path_type_bounds`,
`path_or_macro_type`), MACRO_TYPE, PATTERN_TYPE (`pattern_type`). rustc: `Ty { kind: TyKind::{Paren, Tup, Never,
Ptr(MutTy), Ref(Option<Lifetime>, MutTy), PinnedRef, Array(Ty, AnonConst), Slice, Infer, FnPtr(FnPtrTy { safety,
ext, generic_params, decl }), ImplTrait(_, bounds), TraitObject(bounds, TraitObjectSyntax::{Dyn, None}),
Path(Option<QSelf>, Path), MacCall, CVarArgs, UnsafeBinder, Pat(Ty, TyPat), FieldOf, View, ImplicitSelf, ..} }`;
`parse_ty` / `parse_ty_no_plus` / `parse_as_cast_ty` / `parse_ret_ty` / `parse_ty_for_param` →
`parse_ty_common(AllowPlus, AllowCVariadic, ..)` → `parse_paren_start_ty`, `parse_ty_ptr`, `parse_borrowed_pointee`
(+`parse_pin_and_mut`), `parse_array_or_slice_ty`, `parse_ty_fn_ptr`, `parse_impl_ty`, `parse_dyn_ty`
(`can_begin_dyn_ty`), `parse_path_start_ty`, `parse_bare_trait_object_ty`, `parse_unsafe_binder_ty`, `parse_pat_ty`,
`parse_ty_field_of`, `parse_view_ty`; RECOVERY `parse_typeof_ty`, `parse_ty_c_style_pointer` (ty.rs).

Discrepancies:
- DIFF bare objects the Reference derives: `Box<(Tr) + Send>` (parenthesized TraitBound first) and
  `Box<?Sized + Tr>` rustc ✓, RA ✗ (RA sees PAREN_TYPE / no type start). `fn f() -> Tr + Send`: §1.3.
- No `+` directly under `&`, `*const`, `->` of fn pointers: `&dyn T + Send`, `*const dyn T + Send`,
  `fn() -> dyn T + Send`, `&impl A + B`, `fn() -> impl Tr + Send` ✗ both (rustc RECOVERY "ambiguous `+` in a type";
  RA ✗val); `&(dyn T + Send)` ✓. `&Tr + Send` ✗ both (rustc "expected a path on the left-hand side of `+`").
- DIFF Fn-sugar return is TypeNoBounds: `Box<dyn Fn() -> dyn A + Send>` rustc ✗ (ambiguous `+`), RA ✓ (the inner
  `dyn` takes `+ Send`, no validation there). `impl Fn() -> u8 + Send` ✓ both with two bounds.
- R⊃ empty bound lists (Reference `Bounds?`): `type A = impl;`, `type A = dyn;`, `Box<dyn>`, `Box<dyn use<>>` rustc
  ✓ (E0224 later), RA ✗val ("At least one trait is required"). `dyn ('a)` ✗ both.
- `*u8` ✗ both (RECOVERY). Fn-pointer qualifiers: `const fn()`, `async fn()` ✗ both (rustc RECOVERY "an `fn` pointer
  type cannot be `const`"); `safe fn()` rustc ✓ (FnPtr with `Safety::Safe`, rejected later), RA ✗.
- DIFF MaybeNamedParam names: rustc's `parse_param_general` takes pattern-like prefixes and rejects them after
  parsing: `fn(mut x: u8)`, `fn(&x: u8)` rustc ✓ (AST `Pat::Ident(mut x)`, `Pat::Ref`), RA ✗ (only `IDENT:` / `_:`);
  `fn((a, b): u8)` rustc ✗ ("patterns aren't allowed in function pointer types").
- R⊂ variadics without a preceding parameter: `fn(...)` ✓ both (Reference requires one named param before `...`);
  `extern "C" fn(u8, ...)`, `fn(x: u8, ...)` ✓.
- R⊂ unstable types: `&pin mut T` / `&pin const T` (pin_ergonomics, `TyKind::PinnedRef`) and `unsafe<'a> &'a u8`
  (unsafe_binders) rustc ✓ RA ✗; `k#pattern_type(u32 is 1..)` ✓ both (PATTERN_TYPE); `k#field_of(S, a)`
  (field_projections), `k#view_type(S.{a, b})` rustc ✓ RA ✗.
- `typeof(1)` ✗ both (RECOVERY "reserved keyword but unimplemented"); `[u8; _]` ✓ both.
- R? 2015 `dyn`: a type keyword only when followed by a bound start (rustc `can_begin_dyn_bound_in_rust_2015`; RA
  `is_dyn_weak`: IDENT, `self`, `super`, `crate`, `Self`, LIFETIME_IDENT, `?`, `for`, `(`). `dyn::B`, `dyn<T>` are
  paths; `dyn Tr`, `dyn 'a + Tr`, `dyn(Tr)`, `Box<dyn + Send>` ✓ both. The Reference's footnote does not give this
  rule.
- R⊃ bare trait objects in 2021/2024 still parse: `Box<Tr + Send>`, `fn f(x: Tr) {}` rustc ✓ RA ✓ (the edition error
  comes after parsing).
- Leading `for` makes a bare object: `for<'a> Tr<'a> + Send` ✓ both (RA DYN_TRAIT_TYPE over FOR_TYPE, test
  `no_dyn_trait_leading_for`); `for<'a> fn(&'a u8)` is FOR_TYPE(FN_PTR_TYPE) in RA, `FnPtrTy.generic_params` in
  rustc.

### 7. Patterns

The Reference no longer has a single `RangePattern`: it is split into ModernRangePattern (`..`/`..=` forms) and
ObsoleteRangePattern (`...`), and `PatternWithoutRange` became `PatternWithoutModernRange`.

```
Pattern         = '|'? PatternNoTopAlt ('|' PatternNoTopAlt)*
PatternNoTopAlt = PatternWithoutModernRange | ModernRangePattern
PatternWithoutModernRange = LiteralPattern | IdentifierPattern | WildcardPattern | RestPattern
                | ReferencePattern | StructPattern | TupleStructPattern | TuplePattern
                | GroupedPattern | SlicePattern | PathPattern | MacroInvocation
                | ObsoleteRangePattern                            // editions <= 2018
LiteralPattern    = '-'? LiteralExpression
IdentifierPattern = 'ref'? 'mut'? IDENT ('@' PatternNoTopAlt)?
WildcardPattern   = '_'          RestPattern = '..'
ModernRangePattern = RangeExclusivePattern | RangeInclusivePattern | RangeFromPattern
                   | RangeToExclusivePattern | RangeToInclusivePattern
RangeExclusivePattern = RangePatternBound '..' RangePatternBound
RangeInclusivePattern = RangePatternBound '..=' RangePatternBound
RangeFromPattern = RangePatternBound '..'       RangeToExclusivePattern = '..' RangePatternBound
RangeToInclusivePattern = '..=' RangePatternBound
ObsoleteRangePattern = RangePatternBound '...' RangePatternBound
RangePatternBound = LiteralPattern | PathExpression
ReferencePattern = ('&' | '&&') 'mut'? PatternWithoutModernRange
StructPattern = PathInExpression '{' StructPatternElements? '}'
StructPatternElements = StructPatternFields (',' | ',' StructPatternEtCetera)? | StructPatternEtCetera
StructPatternFields = StructPatternField (',' StructPatternField)*
StructPatternField = OuterAttribute* (INT_NUMBER ':' Pattern | IDENT ':' Pattern | 'ref'? 'mut'? IDENT)
StructPatternEtCetera = '..'
TupleStructPattern = PathInExpression '(' TupleStructItems? ')'   TupleStructItems = Pattern (',' Pattern)* ','?
TuplePattern = '(' TuplePatternItems? ')'
TuplePatternItems = Pattern ',' | RestPattern | Pattern (',' Pattern)+ ','?
GroupedPattern = '(' Pattern ')'
SlicePattern = '[' SlicePatternItems? ']'    SlicePatternItems = Pattern (',' Pattern)* ','?
PathPattern = PathExpression
```

ra: `patterns::pattern` (top level: OR_PAT, leading `|`), `pattern_single` (no alternatives), `pattern_top_r`;
`pattern_single_r` handles `..=`/`..` prefixes and infix ranges (RANGE_PAT, REST_PAT, with an explicit follow set
for half-open ranges); `atom_pat` → IDENT_PAT `ident_pat`, PATH_PAT / TUPLE_STRUCT_PAT / RECORD_PAT / MACRO_PAT
`path_or_macro_pat`, LITERAL_PAT `literal_pat`, WILDCARD_PAT, REF_PAT `ref_pat`, TUPLE_PAT / PAREN_PAT `tuple_pat`,
SLICE_PAT, BOX_PAT, CONST_BLOCK_PAT, NOT_NULL, DEREF_PAT / CFG_PRED_PAT (`builtin_pat`); RECORD_PAT_FIELD_LIST /
RECORD_PAT_FIELD (`record_pat_field_list`, `record_pat_field`). rustc: `Pat { kind: PatKind::{Wild,
Ident(BindingMode(ByRef, Mutability), Ident, Option<Pat>), Struct(QSelf?, Path, [PatField], PatFieldsRest),
TupleStruct(QSelf?, Path, [Pat]), Or, Path(QSelf?, Path), Tuple, Deref, Ref(Pat, Pinnedness, Mutability), Expr
(literals, -lit), Range(Option<Expr>, Option<Expr>, RangeEnd::{Included(RangeSyntax::{DotDotDot, DotDotEq}),
Excluded}), Slice, Rest, Never, Guard, Paren, MacCall, ..} }` (no Box variant any more);
`parse_pat_allow_top_guard`, `parse_pat_no_top_alt`, `parse_pat_no_top_guard` (`eat_or_separator`) →
`parse_pat_with_range_pat` → `parse_pat_tuple_or_parens`, `parse_pat_ident`, `parse_pat_ident_mut`,
`parse_pat_struct` → `parse_pat_fields` → `parse_pat_field`, `parse_pat_tuple_struct`, `parse_pat_mac_invoc`,
`parse_pat_range_begin_with`, `parse_pat_range_to`, `parse_pat_range_end`, `parse_pat_deref`; parameters
`parse_fn_param_pat_colon`, `parse_pat_before_ty` (pat.rs).

Discrepancies:
- DIFF `let` takes PatternNoTopAlt: `let A | B = x;`, `let | A = x;` rustc ✗ RECOVERY ("`let` bindings require
  top-level or-patterns in parentheses"), RA ✓ (`let_stmt` uses `pattern`). Same for parameters (§1.3).
  `if let | A = x`, `for | A in x`, match arms take Pattern (✓ both).
- Trailing `|` ✗ both (`1 | =>`, `(1 | )`; rustc RECOVERY "a trailing `|` is not allowed").
- DIFF ReferencePattern excludes modern ranges: `&0..5`, `&0..=5`, `&..5` rustc ✗ RECOVERY ("the range pattern here
  has ambiguous interpretation", `tests/ui/half-open-range-patterns/half-open-range-pats-ref-ambiguous-interp.rs`),
  RA ✓ (`ref_pat` → `pattern_single`). The obsolete form is allowed, as in the Reference: `&0...5` ✓ both. `&&x`,
  `&mut &x` ✓.
- R⊃ `0...5` parses in every edition (rustc ✓ RA ✓ with `--edition 2021`); the 2021+ hard error is emitted after
  parsing.
- DIFF LiteralPattern `-` before any literal: `-"a"`, `-true` rustc ✓ (`Pat::Expr(Unary(Neg, Lit))`, rejected later)
  as the Reference derives; RA ✗ (`is_literal_pat_start` allows `-` only before INT_NUMBER / FLOAT_NUMBER). `- 1` ✓
  both, `-x` ✗ both.
- Range bounds: literals (char, byte, float, string), paths and qualified paths (`<T>::A..=<T>::B`) ✓ both;
  `1..=2..=3` ✗ both. Half-open `1..` is accepted before `|`, `,`, `)`, `]`, `}`, `=>`, `if`, `=`, `:` (RA list in
  `pattern_single_r`); `[0.., x]` ✓ at parse time.
- DIFF const blocks: `const { 1 }`, `const { 1 }..=5` rustc ✗ ("const blocks cannot be used as patterns";
  inline_const_pat removed in 1.88), RA ✓ (CONST_BLOCK_PAT). Reference agrees with rustc.
- IdentifierPattern: `x @ A | B` = `(x @ A) | B`, `x @ 1..=5`, `x @ ..5`, `x @ y @ z`, `ref x @ Some(y)` ✓ both.
- R⊂ binding modes: `mut ref y` (UNSTABLE mut_ref, `BindingMode(Yes(Not, Not), Mut)`) and `ref pin mut z`
  (pin_ergonomics, `Yes(Pinned, Mut)`) rustc ✓ RA ✗.
- DIFF box patterns: `box y`, `S { box y }` rustc ✗ ("`box` patterns have been removed"; feature removed in 1.100 in
  favour of deref patterns), RA ✓ (BOX_PAT).
- R⊂ new forms: never pattern `match x { ! }` (never_patterns, arm without body), guard pattern `(y if y > 0)`
  (guard_patterns, `PatKind::Guard`) rustc ✓ RA ✗; `k#deref(x)` (deref_patterns, `PatKind::Deref`) ✓ both (RA
  DEREF_PAT). RA parses `!pat` as NOT_NULL (for `!null` in pattern types), so `match x { ! }` is RA ✗ "expected
  pattern".
- R⊂ qualified paths in struct/tuple-struct patterns: `<S>::A { .. }`, `<S as T>::A(..)` ✓ both (rustc
  `PatKind::Struct/TupleStruct` carry a QSelf); the Reference only allows PathInExpression.
- DIFF StructPatternEtCetera: `S { #[a] .. }` rustc ✗ ("expected identifier, found `..`"), RA ✓ (REST_PAT with ATTR,
  test `record_pat_field_list`); `S { .., a }` rustc ✗, RA ✓.
- Shorthand fields are IDENT only: `S { 0: a, 1: b }` ✓, `S { 0 }` ✗ both.
- Multiple rests `(.., ..)`, `[.., ..]` ✓ at parse time in both. `(..)`, `(x,)` are tuples, `(x)` and `(A | B)`
  grouped (RA PAREN_PAT vs TUPLE_PAT decided by commas/rest in `tuple_pat`).
- Macro patterns `a::b!()` ✓ both.

### 8. Statements and blocks

#### 8.1 Statement, LetStatement, ExpressionStatement, BlockExpression

```
Statement    = ';' | Item | LetStatement | ExpressionStatement | OuterAttribute* MacroInvocationSemi
LetStatement = OuterAttribute* 'let' PatternNoTopAlt (':' Type)?
               ( '=' Expression
               | '=' Expression /*not LazyBooleanExpression, not ending in '}'*/
                 'else' BlockExpressionNoInnerAttributes )? ';'
ExpressionStatement = ExpressionWithoutBlock ';' | ExpressionWithBlock ';'?
BlockExpression = '{' InnerAttribute* Statements? '}'
BlockExpressionNoInnerAttributes = '{' Statements? '}'
Statements = Statement+ | Statement+ ExpressionWithoutBlock | ExpressionWithoutBlock
```

ra: BLOCK_EXPR → STMT_LIST (`atom::block_expr` → `stmt_list` → `expr_block_contents` →
`stmt(p, Semicolon::Required)`); LET_STMT (+LET_ELSE) `let_stmt`; EXPR_STMT; items in place; an empty `;` is a bare
SEMICOLON token; the tail expression is the last expression not followed by `;` (no EXPR_STMT wrapper). Expansion
entry MACRO_STMTS (`Semicolon::Optional`). rustc: `Block { stmts, rules: BlockCheckMode::{Default, Unsafe(_)} }`,
`Stmt { kind: StmtKind::{ Let(Local), Item, Expr (no semicolon; also the tail), Semi, Empty, MacCall(MacCallStmt {
mac, style: MacStmtStyle::{Semicolon, Braces, NoBraces} })} }`, `Local { super_, pat, ty, kind: LocalKind::{Decl,
Init(e), InitElse(e, block)} }`; `parse_block` / `parse_inner_attrs_and_block` → `parse_block_common` →
`parse_block_tail` → `parse_full_stmt` → `parse_stmt_without_recovery` (`parse_stmt_path_start`, `parse_stmt_mac`,
`parse_local`, `parse_initializer`, `check_let_else_init_bool_expr`, `check_let_else_init_trailing_brace`)
(stmt.rs).

Discrepancies (let):
- DIFF the let-else restrictions are parse errors in rustc only: `let Some(x) = a && b else { .. };` and `a || b`
  rustc ✗ ("a `&&` expression cannot be directly assigned in `let...else`",
  `tests/ui/let-else/let-else-bool-binop-init.rs`), RA ✓; `(a && b)` ✓ both.
- "Ends with `}`" means the last token of the initializer, in both: `= { a }`, `= match a {…}`, `= S { a }`,
  `= || {}`, `= -{a}`, `= m!{}` before `else` ✗ both ("right curly brace `}` before `else` in a `let...else`
  statement not allowed", `tests/ui/let-else/let-else-brace-before-else.rs`, RA test_err
  `let_else_right_curly_brace`); `= m!()`, `= f(|| {})` ✓.
- DIFF `else` without initializer: `let x else { return };`, `let x: u8 else { .. };` rustc ✗, RA ✓ (`let_stmt`
  checks `else` independently of `=`). Reference agrees with rustc.
- The else block takes no inner attributes (✗ both, RA ✗val); `let x = 1 }` (missing `;`) ✗ both.
- R⊂ `super let x = 1;` (UNSTABLE super_let; `Local::super_`, RA SUPER_KW in LET_STMT) ✓ both.

Discrepancies (statements):
- The Reference's ExpressionWithBlock equals rustc's `classify::expr_is_complete`: `If`, `Match`, `Block` (incl.
  `unsafe {}` and labeled blocks), `While`, `Loop`, `ForLoop`, `TryBlock`, `ConstBlock`; async/gen blocks are not in
  it. RA's `BlockLike::is_blocklike` treats every BLOCK_EXPR as block-like. DIFF: `fn f() { async {} let x = 1; }`,
  `gen {} let x = 1;`, `async move {} let x = 1;` rustc ✗ RA ✓; `async {} - 1;` ✓ both but rustc builds
  `Binary(Sub, Gen, 1)` while RA builds two statements.
- R? after a block-like statement expression rustc stops before binary operators, `as`, `(` and `[` but continues
  with postfix `.` and `?` (`parse_expr_dot_or_call_with` checks `expr_is_complete` only before call/index;
  `parse_expr_assoc_rest` before operators). The Reference only says "parsed as a statement". Both implementations:
  `{1}.to_string();`, `match x {}.f();`, `unsafe {}.f();`, `{x}?;` one expression; `{f}(1);` block + paren;
  `match x {} [1];` block + array; `{1} - 1;`, `{1} * x;`, `{1} & x;` block + unary; `{1}..;` block + RangeFull;
  `{1} + 1;` ✗ ("leading `+`"), `{1} as u8;`, `{1} = 2;`, `loop {} == x;` ✗ (RA tests `stmt_bin_expr_ambiguity`,
  `stmt_postfix_expr_ambiguity`, `expression_after_block`; the restriction is dropped in operator RHS:
  `binop_resets_statementness`).
- Braced macro statements: `m!{} - 1;` = macro statement + `-1`, `m!{}.f();` = method call on the macro, `m![] [0];`
  / `m!() - 1;` continue as one expression (✓ both, same trees).
- R? Tail: a final ExpressionWithBlock (`{ if x {1} else {2} }`) is derivable only as an ExpressionStatement without
  `;`; "final operand" is prose. rustc: last `Stmt::Expr`; RA: tail child of STMT_LIST. rustc distinguishes
  `StmtKind::MacCall` (`m!();`, `m!{}`, also a braced tail: `fn f() -> u8 { m!{} }`) from `ExprKind::MacCall`
  (operands, `m!()` tail); RA always has MACRO_EXPR → MACRO_CALL (in EXPR_STMT or as the tail). `pub 1;` ✗ both.

#### 8.2 Inner attributes in block expressions

The Reference allows inner attributes only in function bodies, loop bodies, blocks used as statements, block
elements of array/tuple/call/tuple-struct arguments, and tail blocks; `if`/`else` and let-else blocks use
BlockExpressionNoInnerAttributes.
- rustc's parser rejects `#![..]` only in `if`/`else`/let-else blocks (✗ "an inner attribute is not permitted in
  this context") and accepts it in every other block expression.
- RA validation (`validation/block.rs`) follows the Reference list. DIFF (rustc ✓, RA ✗val): closure bodies
  `|| { #![a] }`, match arm bodies `_ => { #![a] }`, `let x = { #![a] 1 };`, `x = { #![a] 1 };`. ✓ both: loops,
  `unsafe`/`async`/`const`/`try`/labeled blocks, `g({ #![a] 1 })`, tail blocks.

### 9. Expressions

#### 9.1 Expression classes and precedence

```
Expression = ExpressionWithoutBlock | ExpressionWithBlock
ExpressionWithoutBlock = OuterAttribute* ExpressionWithoutBlockNoAttrs
ExpressionWithoutBlockNoAttrs = LiteralExpression | PathExpression | OperatorExpression
   | GroupedExpression | ArrayExpression | AwaitExpression | IndexExpression | TupleExpression
   | TupleIndexingExpression | StructExpression | CallExpression | MethodCallExpression
   | FieldExpression | ClosureExpression | AsyncBlockExpression | ContinueExpression
   | BreakExpression | RangeExpression | ReturnExpression | UnderscoreExpression | MacroInvocation
ExpressionWithBlock = OuterAttribute* ExpressionWithBlockNoAttrs
ExpressionWithBlockNoAttrs = BlockExpression | ConstBlockExpression | UnsafeBlockExpression
   | LoopExpression | IfExpression | MatchExpression
```

ra: one Pratt parser: `expressions::expr` / `expr_stmt` (prefer_stmt) / `expr_no_struct` (forbid_structs) /
`expr_let` → `expr_bp(p, m, r, bp)` → `lhs` (prefix ops, prefix ranges) → `atom::atom_expr` → `postfix_expr`;
binding powers in `current_op`. No node for the two classes; `BlockLike` is returned alongside. rustc: `parse_expr`
/ `parse_expr_res(Restrictions)` → `parse_expr_assoc_after_attrs` → `parse_expr_prefix` / `parse_expr_prefix_range`
→ `parse_expr_dot_or_call` → `parse_expr_bottom`, then `parse_expr_assoc_rest` (operator loop); precedence
`AssocOp::precedence` / `ExprPrecedence`, fixity `AssocOp::fixity` (`rustc_ast/src/util/parser.rs`); statement
classes `rustc_ast/src/util/classify.rs`.

| level (strong → weak) | Reference | rustc `ExprPrecedence`, fixity | RA `current_op` bp, assoc |
|---|---|---|---|
| paths; `.f()` `.f` `()` `[]` `?` `.await` | postfix | `Unambiguous` (postfix loop) | `postfix_expr` |
| unary `-` `!` `*` `&` `&mut` `&raw` | prefix | `Prefix` | operand at bp 255 |
| `as` | left | `Cast`, Left (`parse_assoc_op_cast`) | 12, Left (`cast_expr`) |
| `*` `/` `%` | left | `Product`, Left | 11 |
| `+` `-` | left | `Sum` | 10 |
| `<<` `>>` | left | `Shift` | 9 |
| `&` / `^` / `\|` | left | `BitAnd` / `BitXor` / `BitOr` | 8 / 7 / 6 |
| `==` `!=` `<` `>` `<=` `>=` | requires parens | `Compare`, None + `check_no_chained_comparison` | 5, Left |
| `&&` / `\|\|` | left | `LAnd` / `LOr` | 4 / 3 |
| `..` `..=` | requires parens | `Range`, None (operator loop breaks after a range) | 2, Left |
| `=` `+=` … | right | `Assign`, Right | 1, Right |
| `return` `break` closures | lowest | `Jump` | operand is a full `expr` |
| `let` scrutinee | ExcludedConditions | `parse_expr_assoc(Excluded(LAnd))` | `expr_let`: bp 5 |

Discrepancies:
- DIFF comparison chains: `a < b < c`, `a == b != c`, `a < b > c` rustc ✗ RECOVERY ("comparison operators cannot be
  chained", `tests/ui/did_you_mean/issue-40396.rs`), RA ✓ (left-assoc, comment in `current_op`). Reference agrees
  with rustc.
- DIFF range chains: `a..b..c`, `..a..b` rustc ✗, RA ✓. R⊂ yet a *prefix* range as the right operand is accepted by
  both: `a.. ..b` ✓ (rustc's range RHS goes through `parse_expr_assoc_after_attrs`, which handles a leading `..`
  regardless of the minimum precedence).
- DIFF/R⊃ `a..b = c`: the Reference derives `(a..b) = c`; rustc ✗ (the operator loop stops after a range), RA ✓.
  `a = b..c`, `x = 1..` ✓ both.
- DIFF `<-` is one token in rustc (`LArrow`, mapped to `<` only for RECOVERY): `if x<-1 {}` rustc ✗ ("unexpected
  token: `<-`", `tests/ui/parser/removed-syntax/removed-syntax-obsolete-in-place.rs`), RA ✓ (lexes `<` `-`). The
  Reference lists `<-` as a token, so it agrees with rustc.
- `a...b` ✗ both (rustc RECOVERY); `a..=` / `..=` without end ✗ both (rustc "inclusive range with no end", RA ✗val);
  unary plus `+1` ✗ both ("leading `+` is not supported").
- R? `as` is followed by a greedily parsed type: `a as usize < b`, `a as usize << b` ✗ both (rustc RECOVERY "`<` is
  interpreted as a start of generic arguments for `usize`", `tests/ui/parser/cast-angle-bracket-precedence.rs`);
  `a as usize > b`, `== b`, `<= b`, `>> b` ✓. The Reference does not mention this.
- Postfix after a cast: `x as u8.foo()`, `x as u8?` ✗ both (rustc RECOVERY "cast cannot be followed by a method
  call", `tests/ui/parser/issues/issue-35813-postfix-after-cast.rs`), as the table implies.

#### 9.2 Operator expressions

```
OperatorExpression = BorrowExpression | DereferenceExpression | TryPropagationExpression
   | NegationExpression | ArithmeticOrLogicalExpression | ComparisonExpression
   | LazyBooleanExpression | TypeCastExpression | AssignmentExpression | CompoundAssignmentExpression
BorrowExpression = ('&' | '&&') ('mut' | 'raw' 'const' | 'raw' 'mut')? Expression
DereferenceExpression = '*' Expression      TryPropagationExpression = Expression '?'
NegationExpression = ('-' | '!') Expression
ArithmeticOrLogicalExpression = Expression ('+'|'-'|'*'|'/'|'%'|'&'|'|'|'^'|'<<'|'>>') Expression
ComparisonExpression = Expression ('=='|'!='|'>'|'<'|'>='|'<=') Expression
LazyBooleanExpression = Expression ('||' | '&&') Expression
TypeCastExpression = Expression 'as' TypeNoBounds
AssignmentExpression = Expression '=' Expression
CompoundAssignmentExpression = Expression ('+='|'-='|'*='|'/='|'%='|'&='|'|='|'^='|'<<='|'>>=') Expression
```

ra: REF_EXPR (`lhs`, contextual RAW_KW), PREFIX_EXPR (`*` `!` `-`), TRY_EXPR (`try_expr`), BIN_EXPR (all binary,
assignment and compound assignment operators), CAST_EXPR (`cast_expr` → `type_no_bounds`). rustc:
`ExprKind::AddrOf(BorrowKind::{Ref, Raw, Pin}, Mutability, e)` (`parse_expr_borrow`, `parse_borrow_modifiers`),
`Unary(UnOp::{Deref, Not, Neg}, e)` (`parse_expr_unary`), `Try`, `Binary(BinOpKind, l, r)`, `Assign`,
`AssignOp(AssignOpKind, l, r)`, `Cast(e, Ty)` (`parse_assoc_op_cast` → `parse_as_cast_ty`); `&&` is split into two
borrows.

Discrepancies:
- `raw` is weak: `&raw`, `&raw.0`, `&raw (x)` are borrows of the variable `raw`; `&raw const x` / `&raw mut x` raw
  borrows (✓ both). DIFF `&raw foo` RA ✓ (REF_EXPR with RAW_KW and no mutability, test `ref_expr`), rustc ✗ (expects
  `const`/`mut`).
- R⊂ `&pin mut x` / `&pin const x` (UNSTABLE pin_ergonomics, `BorrowKind::Pin`) rustc ✓ RA ✗.
- `&'a x` ✗ both (rustc RECOVERY "borrow expressions cannot be annotated with lifetimes").
- R⊂ `move(x)` move expressions (UNSTABLE move_expr, `ExprKind::Move`) rustc ✓ RA ✗; `k#type_ascribe(x, u8)`
  (`ExprKind::Type`), `k#wrap_binder(x)` / `k#unwrap_binder(x)` (`ExprKind::UnsafeBinderCast`) rustc ✓ RA ✗.
- The operand of a unary operator may be a prefix range: `-..5`, `&..` parse as `Neg(Range)` / `AddrOf(Range)`
  (rustc `parse_expr_prefix_common`, RA `lhs`).

#### 9.3 Range expressions

```
RangeExpression = RangeExpr | RangeFromExpr | RangeToExpr | RangeFullExpr | RangeInclusiveExpr | RangeToInclusiveExpr
RangeExpr = Expression '..' Expression         RangeFromExpr = Expression '..'
RangeToExpr = '..' Expression                  RangeFullExpr = '..'
RangeInclusiveExpr = Expression '..=' Expression     RangeToInclusiveExpr = '..=' Expression
```

ra: RANGE_EXPR for all six (`expr_bp` infix with optional RHS, `lhs` prefix). rustc: `ExprKind::Range(Option<e>,
Option<e>, RangeLimits::{HalfOpen, Closed})` (`parse_expr_range`, `parse_expr_prefix_range`,
`is_at_start_of_range_notation_rhs`).

Discrepancies (besides §9.1):
- R? Whether a range has an end is decided by "can the next token begin an expression", with `{` excluded under
  NO_STRUCT_LITERAL: `for x in 0.. {}`, `match 1.. { _ => {} }`, `if x == 0.. {}` ✓ both as RangeFrom (RA tests
  `for_range_from`, `postfix_range`). The Reference grammar is ambiguous between RangeFrom + block and RangeExpr
  with a block end.
- A range cannot take postfix operators: `1.. .method();` ✗ both, while `|| 1.. .method()` is a method call on the
  closure in both (rustc `MethodCall(Closure(Range))`; RA `has_access_after` check, tests
  `closure_postfix_range_method_call`, `closure_range_method_call`).
- `#[a] ..2` rustc ✗, RA ✓ (§9.9).

#### 9.4 Primary and postfix expressions

```
LiteralExpression = CHAR | STRING | BYTE | BYTE_STRING | C_STRING | INT_NUMBER | FLOAT_NUMBER | 'true' | 'false'
PathExpression    = PathInExpression | QualifiedPathInExpression
GroupedExpression = '(' Expression ')'
TupleExpression   = '(' TupleElements? ')'        TupleElements = (Expression ',')+ Expression?
ArrayExpression   = '[' ArrayElements? ']'
ArrayElements     = Expression (',' Expression)* ','? | Expression ';' Expression
IndexExpression   = Expression '[' Expression ']'
TupleIndexingExpression = Expression '.' INT_NUMBER       // TUPLE_INDEX
FieldExpression   = Expression '.' IDENT
CallExpression    = Expression '(' CallParams? ')'        CallParams = Expression (',' Expression)* ','?
MethodCallExpression = Expression '.' PathExprSegment '(' CallParams? ')'
AwaitExpression   = Expression '.' 'await'                // 2018+
UnderscoreExpression = '_'
```

ra: LITERAL (`atom::literal`), PATH_EXPR (`path_expr`), PAREN_EXPR / TUPLE_EXPR (`tuple_expr`, by comma), ARRAY_EXPR
(`array_expr`), INDEX_EXPR, FIELD_EXPR (tuple index = NAME_REF over INT_NUMBER, `Parser::split_float` for `x.0.1`),
CALL_EXPR + ARG_LIST, METHOD_CALL_EXPR (+GENERIC_ARG_LIST), AWAIT_EXPR (`postfix_dot_expr`), UNDERSCORE_EXPR. rustc:
`ExprKind::Lit` (`parse_expr_lit`), `Path` (`parse_expr_path_start`), `Paren` / `Tup` (`parse_expr_tuple_parens`),
`Array` / `Repeat(e, AnonConst)` (`parse_expr_array_or_repeat`), `Index` (`parse_expr_index`), `Field`
(`parse_dot_suffix_expr`, floats via `break_up_float` / `parse_floating_field_access`), `Call`
(`parse_expr_fn_call`), `MethodCall(Box<MethodCall { seg, receiver, args }>)` (`parse_dot_suffix`), `Await`,
`Underscore`.

Discrepancies:
- Tuple indices: rustc's parser accepts any unsuffixed integer token and single-token floats after `.`: `x.0x1`,
  `x.1_0`, `x.0e1` rustc ✓ (rejected later); RA ✗val for `x.0x1`, `x.1_0`, `x.0u8` ("Tuple (struct) field access is
  only allowed through decimal integers with no underscores or suffix"), ✗ for `x.0e1`. `x.0u8` rustc ✗ ("suffixes
  on a tuple index are invalid"). The Reference's TUPLE_INDEX admits hex/octal/binary tokens and its prose then
  forbids them.
- R? `x.0.1` needs token splitting of FLOAT_NUMBER `0.1` (both do; `x. 0 .1` ✓).
- Method generics need a turbofish: `x.f<u8>()` rustc ✗ (chained comparison RECOVERY), RA ✓ as a comparison chain
  (DIFF); `x.f::<u8>` without call ✗ both (rustc "field expressions cannot have generic arguments").
- R⊂ postfix keyword forms: `x.match { _ => {} }` (postfix_match, `MatchKind::Postfix`), `x.use` (ergonomic_clones,
  `ExprKind::Use`), `x.yield` (yield_expr, `YieldKind::Postfix`) rustc ✓ RA ✗; `x.become` ✗ both. 2015: `x.await` is
  a field named `await` in both.
- `let x = _;` ✓ both (Reference prose restricts `_` to assignees). Destructuring assignment is expression syntax:
  `(_, a) = (1, 2)`, `[_, ..] = x`, `S(_, ..) = s`, `(a, b) += (1, 2)` ✓ both.
- `(#![a] 1)`, `[#![a] 1]` ✗ both (RA's ungrammar lists AnyAttr* there; only outer ones parse).

#### 9.5 Struct expressions

```
StructExpression = PathInExpression '{' (StructExprFields | StructBase)? '}'
StructExprFields = StructExprField (',' StructExprField)* (',' StructBase | ','?)
StructExprField  = OuterAttribute* (IDENT | (IDENT | INT_NUMBER) ':' Expression)
StructBase       = '..' Expression
```

ra: RECORD_EXPR (from `path_expr` when `{` follows and structs are allowed), RECORD_EXPR_FIELD_LIST /
RECORD_EXPR_FIELD (`record_expr_field_list`; the base is DOT2 + Expr?). rustc: `ExprKind::Struct(Box<StructExpr {
qself, path, fields: [ExprField], rest: StructRest::{Base(e), Rest(span), None} }>)` (`maybe_parse_struct_expr`,
`is_likely_struct_lit`, `parse_expr_struct`, `parse_struct_fields`).

Discrepancies:
- R⊂ (outdated) `S { .. }`, `S { a, .. }` without a base ✓ both (`StructRest::Rest`): required by destructuring
  assignment (`S { .. } = s`, stable 1.59) and default field values; the Reference's StructBase demands an
  Expression.
- R⊂ qualified paths `<S as T>::A { a: 1 }` ✓ both (StructExpr has `qself`); `<S> { a: 1 }` ✗.
- DIFF `S { 0 }`: rustc ✗ ("expected identifier, found `0`"), RA ✓ (field = bare expression `0`).
- `S { ..s, }`, `S { a: 1, ..s, b: 2 }` ✗ both (RECOVERY "cannot use a comma after the base struct").

#### 9.6 Closures

```
ClosureExpression = 'async'? 'move'? ('||' | '|' ClosureParameters? '|')
                    (Expression | '->' TypeNoBounds BlockExpression)
ClosureParameters = ClosureParam (',' ClosureParam)* ','?
ClosureParam      = OuterAttribute* PatternNoTopAlt (':' Type)?
```

ra: CLOSURE_EXPR (`closure_expr`, entered on `|`, `||`, `move`, `async`, `const`, `static`, `for <`), PARAM_LIST via
`param_list_closure` (PARAM with `pattern_single`), RET_TYPE. rustc: `ExprKind::Closure(Box<Closure { binder:
ClosureBinder, capture_clause: CaptureBy::{Value, Ref, Use}, constness, coroutine_marker, movability, fn_decl, body
}>)` (`parse_expr_closure`, `parse_capture_clause`, `parse_fn_block_decl`, `parse_fn_block_param`,
`parse_closure_block_body`).

Discrepancies:
- R⊂ the return type is a full Type in rustc (`parse_ret_ty(AllowPlus::Yes)`): `|| -> impl A + B { x }`,
  `|| -> dyn A + B { x }` ✓ both; `|| -> A + B { x }` rustc ✓, RA ✗ (DIFF, `type_no_bounds`); `|| -> &dyn A + B {}`
  ✗ both. A return type requires a block: `|| -> u8 1` ✗ both.
- R⊂ prefixes: `for<'a> |x: &'a u8| x` (closure_lifetime_binder), `const || 1` (const_closures), `static || 1`
  (coroutines) ✓ both; `use || x` (ergonomic_clones) rustc ✓ RA ✗; `async gen || 1` ✓ both, `gen || 1` ✗ both.
- Params are PatternNoTopAlt: `|A | B| 1` = param `A`, body `B | 1` ✓; `|(A | B)| 1` ✓.
- The body extends maximally: `move |x| x + 1 = 2` ✓ (body `x + 1 = 2`).
- DIFF no-struct restriction inside the body: in conditions rustc keeps NO_STRUCT_LITERAL in the closure body, RA
  resets it: `if || x {}`, `match || x { _ => {} }`, `for i in || x {}`, `while move || x {}`, `if let x = || y {}`
  rustc ✓ (body `x`), RA ✗ (body `x {}` = RECORD_EXPR).

#### 9.7 Blocks, loops, jumps

```
AsyncBlockExpression  = 'async' 'move'? BlockExpression            // 2018+
ConstBlockExpression  = 'const' BlockExpression
UnsafeBlockExpression = 'unsafe' BlockExpression
LoopExpression = LoopLabel? (InfiniteLoopExpression | PredicateLoopExpression
               | IteratorLoopExpression | LabelBlockExpression)
InfiniteLoopExpression  = 'loop' BlockExpression
PredicateLoopExpression = 'while' Conditions BlockExpression
IteratorLoopExpression  = 'for' Pattern 'in' Expression /*except StructExpression*/ BlockExpression
LabelBlockExpression    = BlockExpression
LoopLabel = LIFETIME_IDENT ':'       // LIFETIME_OR_LABEL: no 'static, no '_
BreakExpression = 'break' LIFETIME_IDENT? Expression?
ContinueExpression = 'continue' LIFETIME_IDENT?        ReturnExpression = 'return' Expression?
```

ra: BLOCK_EXPR with modifier tokens (UNSAFE_KW, CONST_KW, ASYNC_KW, GEN_KW, MOVE_KW, TRY_BLOCK_MODIFIER) or LABEL,
then STMT_LIST (`atom_expr`); LOOP_EXPR `loop_expr`, WHILE_EXPR `while_expr`, FOR_EXPR `for_expr`, LABEL `label`,
BREAK_EXPR `break_expr`, CONTINUE_EXPR, RETURN_EXPR. rustc: `ExprKind::Block(Block, Option<Label>)`
(`parse_expr_block`, `parse_simple_block`, `parse_expr_labeled`), `ConstBlock(AnonConst)` (`parse_const_block`,
mod.rs), `Gen(CaptureBy, Block, CoroutineKind::{Async, Gen, AsyncGen}, _)` (`parse_gen_block`), `TryBlock`
(`parse_try_block`), `Loop` (`parse_expr_loop`), `While` (`parse_expr_while`), `ForLoop(ForLoop { pat, iter, body,
label, kind: ForLoopKind::{For, ForAwait} })` (`parse_expr_for`, `parse_for_head`), `Break` / `Continue` / `Ret`
(`parse_expr_break`, `eat_label`, `parse_expr_continue`, `parse_expr_return`).

Discrepancies:
- DIFF keyword labels: `'static: loop {}`, `'_: loop {}`, `break '_` rustc ✗ ("labels cannot use keyword names",
  `tests/ui/label/label-static.rs`), RA ✓. Reference agrees with rustc. `'r#a:` ✓.
- Labels only before `loop`/`while`/`for`/`{`: `'a: unsafe {}`, `'a: async {}`, `'a: const {}`, `'a: if x {}`,
  `'a: match x {}` ✗ both (Reference agrees).
- R⊃ `break 'a: loop {}` is derivable (break + labeled-loop value); rustc ✗ RECOVERY ("parentheses are required …
  labeled break expression", `tests/ui/parser/lifetime_starts_expressions.rs`), RA ✗.
- R? `if break {}` ✓ both (break without value), but `if break x {}` / `if return x {}` ✗ both: neither parser
  propagates NO_STRUCT_LITERAL into jump operands (`x {}` becomes a struct literal).
- `for A | B in x {}` ✓ both (Pattern with alternatives).
- R⊂ `for await x in y {}` (async_for_loop) rustc ✓ RA ✗; `try {}`, `try bikeshed T {}` (try_blocks,
  try_blocks_heterogeneous), `gen {}`, `gen move {}`, `async gen {}` (gen_blocks) ✓ both.
- Editions: `async {}` (2015) and `gen {}` (≤ 2021) are struct literals in both parsers.

#### 9.8 `if`, `match`, conditions and let chains

```
IfExpression = 'if' Conditions BlockExpressionNoInnerAttributes
               ('else' (BlockExpressionNoInnerAttributes | IfExpression))?
Conditions   = Expression /*except StructExpression*/ | LetChain
LetChain     = LetChainCondition ('&&' LetChainCondition)*            // 2024+
LetChainCondition = Expression /*except ExcludedConditions*/
                  | OuterAttribute* 'let' Pattern '=' Scrutinee /*except ExcludedConditions*/
ExcludedConditions = StructExpression | LazyBooleanExpression | RangeExpr | RangeFromExpr
                   | RangeInclusiveExpr | AssignmentExpression | CompoundAssignmentExpression
MatchExpression = 'match' Scrutinee '{' InnerAttribute* MatchArms? '}'
Scrutinee  = Expression /*except StructExpression*/
MatchArms  = (MatchArm '=>' (ExpressionWithoutBlock ',' | ExpressionWithBlock ','?))*
             MatchArm '=>' Expression ','?
MatchArm   = OuterAttribute* Pattern MatchArmGuard?
MatchArmGuard = 'if' MatchConditions          MatchConditions = MatchGuardChain | Expression
MatchGuardChain = MatchGuardCondition ('&&' MatchGuardCondition)*
MatchGuardCondition = Expression /*except ExcludedMatchConditions*/
                    | OuterAttribute* 'let' Pattern '=' MatchGuardScrutinee
MatchGuardScrutinee = Expression /*except ExcludedMatchConditions*/
ExcludedMatchConditions = LazyBooleanExpression | RangeExpr | RangeFromExpr | RangeInclusiveExpr
                        | AssignmentExpression | CompoundAssignmentExpression
```

ra: IF_EXPR `if_expr` (condition `expr_no_struct`), LET_EXPR `let_expr` (an ordinary atom anywhere; scrutinee
`expr_let` at bp 5; placement checked by `validate_let_expr`: only under `&&`, parentheses and if/while/guard
conditions), MATCH_EXPR `match_expr`, MATCH_ARM_LIST `match_arm_list`, MATCH_ARM `match_arm` (body via `expr_stmt`),
MATCH_GUARD `match_guard` (plain `expr`). rustc: `ExprKind::If(cond, Block, Option<else>)` (`parse_expr_if` →
`parse_expr_cond(LetChainsPolicy)` → `parse_if_after_cond`, `parse_expr_else`),
`ExprKind::Let(Pat, e, _, Recovered)` (`parse_expr_let`, needs `Restrictions::ALLOW_LET`; scrutinee
`parse_expr_assoc(Excluded(LAnd))`; the `CondChecker` visitor rejects misplaced lets), `ExprKind::Match(e, [Arm {
attrs, pat, guard: Option<Guard>, body: Option<e> }], MatchKind)` (`parse_expr_match` → `parse_match_block` →
`parse_arm` → `parse_match_arm_guard` → `parse_match_guard_condition` with `ALLOW_LET | IN_IF_GUARD`).

Discrepancies:
- R⊃ "except StructExpression" is applied to every undelimited operand, not only the head node:
  `if x == S { a: 1 }.a {}`, `match S { a: 1 } { … }`, `for x in S { a: 1 } {}`, `if let S { a } = S { a: 1 } {}`,
  `if S::<u8> { a: 1 }.a {}` ✗ both (rustc "struct literals are not allowed here",
  `tests/ui/parser/struct-literals-in-invalid-places.rs`) although the Reference derives them. Delimiters and blocks
  re-enable struct literals: `if (S { a: 1 }).a {}`, `if f(S { a: 1 }) {}`, `if [S { a: 1 }][0].a {}`,
  `if x == { S { a: 1 } }.a {}`, `if match x { _ => S { a: 1 } }.a {}` ✓ both. Guards are unrestricted:
  `_ if S { a: 1 }.a =>` ✓.
- Without a literal the head is a path: `while S {} {}` (condition `S`, body, empty block statement) and
  `if x = S {} {}` ✓ both.
- Let scrutinee = operators above `&&`: `if let x = a + b {}`, `= a == b`, `= y as u8`, `= y?` ✓;
  `if let x = 1..2 {}`, `if let x = a = b {}` ✗ both (the `let` ends early and becomes an operand: rustc "expected
  expression, found `let` statement", RA ✗val). Prefix ranges are not excluded (Reference agrees):
  `if let x = ..5 {}`, `= .. {}` ✓, and `if let x = ..5 && y {}` is one `let` with scrutinee `..(5 && y)` (rustc AST
  `Range(None, Binary(And, 5, y))`, RA same shape).
- `||` with a `let`: `if let Some(x) = y || z {}`, `if a || let Some(x) = y {}`, guard `if let … || w` ✗ both (rustc
  "`||` operators are not supported in let chain conditions", RA ✗val).
- DIFF parenthesized `let`: `if (let Some(x) = y) {}`, `if (let Some(x) = y) && z {}`,
  `if a && (b && let c = d) {}`, `_ if (let y = z) =>` rustc ✗ ("expected expression, found `let` statement"), RA ✓
  (`validate_let_expr` looks through PAREN_EXPR). `let x = (let y = 1);`, `if !let x = y {}`,
  `let x = 1 + let y = 2;` ✗ both.
- DIFF editions: `if`/`while` let chains in 2021 rustc ✗ ("let chains are only allowed in Rust 2024 or later",
  `tests/ui/rfcs/rfc-2497-if-let-chains/edition-gate.rs`), RA ✓ in every edition. Guard chains
  `_ if let Some(y) = z && w =>` ✓ in 2021 in both (if-let guards stable 1.95; the Reference has no edition note for
  guards).
- `if #[a] let x = y {}` ✓ both; top-level or-patterns in the condition `if let A | B = x {}` ✓.
- DIFF arm separators follow rustc's `classify::expr_is_complete` = the Reference's ExpressionWithBlock:
  `_ => async {} _ => 2` and `_ => m!{} _ => 2` rustc ✗ ("expected `,` following `match` arm"), RA ✓ (`match_arm`
  uses the BlockLike of `expr_stmt`, which includes every BLOCK_EXPR and braced macro calls). `try {}`, `const {}`,
  `'a: {}`, `loop {}`, `unsafe {}` bodies need no comma in both (test `match_arms_commas`).
- A block-like arm body ends the arm even before an operator: `match x { _ => {} - 1 => {} }` ✓ both = two arms
  (`_ => {}`, `-1 => {}`); `_ => {}.f() _ => {}` ✗ both (the postfix continues, so a comma is needed).
  `match x { _ => {},, }`, `match x {,}` ✗ both.
- R⊂ `match x { ! }` arm without body (never_patterns, `Arm.body = None`) rustc ✓ RA ✗; inner attributes in the
  match body ✓ both (RA test `match_arms_inner_attribute`).

#### 9.9 Expression attributes

Reference prose: outer attributes only on statement expressions, elements of array/tuple/call and tuple-struct
arguments, and tail expressions; never on range or binary-operator expressions.
- Both parsers accept outer attributes before any operand reached through `parse_expr_res` / `expr_bp` (the
  `stmt_expr_attributes` gate comes later): `let x = #[a] 1 + 2;`, `1 + #[a] 2`, `if #[a] x {}`, `match #[a] x {}`,
  `return #[a] x`, `-#[a] 1`, `&#[a] 1`, `#[a] || 1`, `x[#[a] 1]`, `_ => #[a] 1`, `(#[a] x)`, `S { #[a] f: 1 }` ✓
  both.
- "Never on binary/range expressions" holds structurally: the attribute attaches to the leftmost operand.
  `#[a] 1 + 2` → rustc `Binary(Add, Lit(1){attr}, 2)`, RA BIN_EXPR(LITERAL(ATTR, `1`), `2`); `#[b] 1..2` →
  `Range(Lit(1){attr}, 2)`; `#[c] x = 1` → `Assign(Path(x){attr}, 1)`.
- DIFF before a prefix range: `let x = #[a] ..2;` rustc ✗ ("attributes are not allowed on range expressions starting
  with `..`", `parse_expr_prefix_range`), RA ✓.
- `1 as #[a] u8` ✗ both (attributes cannot be applied to types).

### 10. Macros

```
MacroInvocation     = SimplePath '!' DelimTokenTree
DelimTokenTree      = '(' TokenTree* ')' | '[' TokenTree* ']' | '{' TokenTree* '}'
TokenTree           = Token /*not a delimiter*/ | DelimTokenTree
MacroInvocationSemi = SimplePath '!' ('(' TokenTree* ')' ';' | '[' TokenTree* ']' ';' | '{' TokenTree* '}')
MacroRulesDefinition = 'macro_rules' '!' IDENT MacroRulesDef
MacroRulesDef = '(' MacroRules ')' ';' | '[' MacroRules ']' ';' | '{' MacroRules '}'
MacroRules    = MacroRule (';' MacroRule)* ';'?        MacroRule = MacroMatcher '=>' MacroTranscriber
MacroMatcher  = '(' MacroMatch* ')' | '[' MacroMatch* ']' | '{' MacroMatch* '}'
MacroMatch    = Token /*not '$', not a delimiter*/ | MacroMatcher
              | '$' (IDENT_OR_KEYWORD /*not crate*/ | RAW_IDENT) ':' MacroFragSpec
              | '$' '(' MacroMatch+ ')' MacroRepSep? MacroRepOp
MacroFragSpec = 'block' | 'expr' | 'expr_2021' | 'ident' | 'item' | 'lifetime' | 'literal'
              | 'meta' | 'pat' | 'pat_param' | 'path' | 'stmt' | 'tt' | 'ty' | 'vis'
MacroRepSep   = Token /*not a delimiter, not MacroRepOp*/     MacroRepOp = '*' | '+' | '?'
MacroTranscriber = DelimTokenTree
```

ra: MACRO_CALL (PATH, `!`, TOKEN_TREE) wrapped by context: MACRO_EXPR, MACRO_PAT, MACRO_TYPE, or directly as an item
/ assoc item / extern item; `items::macro_call`, `macro_call_after_excl` (returns `BlockLike::Block` for `{`),
`token_tree` (balanced delimiters only); MACRO_RULES (`items::macro_rules`), MACRO_DEF (`macro_def`); expansion
roots MACRO_ITEMS / MACRO_STMTS. Matchers are parsed outside the parser (`crates/mbe`). rustc: `MacCall { path,
args: DelimArgs { dspan, delim, tokens } }` as the `MacCall` variant of `ItemKind`, `AssocItemKind`,
`ForeignItemKind`, `StmtKind`, `ExprKind`, `PatKind` and `TyKind`; `parse_item_macro`, `parse_stmt_mac`,
`parse_expr_path_start`, `parse_pat_mac_invoc`, `parse_path_start_ty`, `parse_delim_args`, `parse_token_tree`
(mod.rs); `ItemKind::MacroDef(Ident, MacroDef { body: DelimArgs, macro_rules: true })` (`parse_item_macro_rules`,
`eat_semi_for_macro_if_needed`). Matchers are parsed when the definition is compiled
(`rustc_expand/src/mbe/quoted.rs::parse`, `macro_rules.rs::compile_declarative_macro`, `macro_check.rs`); fragment
names `NonterminalKind::from_symbol` (`rustc_ast/src/token.rs`).

Discrepancies:
- Item-position calls with `()`/`[]` need `;`: `m!() fn f() {}`, `m![] fn f() {}`, `macro_rules! m ()` ✗ both (rustc
  "macros that expand to items must be delimited with braces or followed by a semicolon",
  `tests/ui/parser/macro/macros-no-semicolon-items.rs`).
- The path is a SimplePath: `a::<b>::m!();` ✗ both. R⊂ rustc also takes `Self::m!();` (rustc ✓, RA ✗).
- Positions match the Reference: items, associated and extern items, statements, expressions, patterns
  (`let m!() = 1;`, `fn f(m!(): u8) {}` ✓), types (`type T = m!();` ✓); fields and variants ✗ both.
- R? `macro_rules!` bodies are opaque token trees to both parsers: zero rules (`macro_rules! m {}`), a rule without
  transcriber (`macro_rules! m { () }`), rules without `;` (`{ () => {} () => {} }`), unknown or missing fragment
  specifiers (`($x:foo)`, `($x)`) are all ✓ at parse time; MacroRules/MacroMatch are enforced by the macro compiler.
- R⊂ MacroFragSpec lacks `guard` (`$g:guard`, UNSTABLE macro_guard_matcher, `NonterminalKind::Guard`; parsed back by
  `eat_metavar_guard`); transcribers may use `$$` and `${count(x)}`-style metavariable expressions (UNSTABLE
  macro_metavar_expr[_concat]). `expr` vs `expr_2021` / `pat` vs `pat_param` are edition-dependent aliases
  (`inferred: true`).
- `macro_rules m {}` ✗ both; `macro_rules! r#m {}` ✓ both. `$crate` only arises from expansion (source
  `use $crate::a;` ✗ both); rustc represents substituted fragments as invisible-delimited groups
  (`eat_metavar_seq`), RA as the MACRO_ITEMS/MACRO_STMTS roots plus normal nodes.

### 11. Inline assembly

```
AsmArgs   = AsmAttrFormatString (',' AsmAttrFormatString)* (',' AsmAttrOperand)* ','?
FormatString = STRING | MacroInvocation            AsmAttrFormatString = OuterAttribute* FormatString
AsmOperand = ClobberAbi | AsmOptions | RegOperand  AsmAttrOperand = OuterAttribute* AsmOperand
ClobberAbi = 'clobber_abi' '(' Abi (',' Abi)* ','? ')'
AsmOptions = 'options' '(' (AsmOption (',' AsmOption)* ','?)? ')'
AsmOption  = 'pure' | 'nomem' | 'readonly' | 'preserves_flags' | 'noreturn' | 'nostack' | 'att_syntax' | 'raw'
RegOperand = (ParamName '=')? ( DirSpec '(' RegSpec ')' Expression
           | DualDirSpec '(' RegSpec ')' DualDirSpecExpression
           | 'sym' PathExpression | 'const' Expression | 'label' '{' Statements? '}' )
ParamName  = IDENT_OR_KEYWORD | RAW_IDENT
DualDirSpecExpression = Expression | Expression '=>' Expression
RegSpec    = RegisterClass | ExplicitRegister      RegisterClass = IDENT_OR_KEYWORD   ExplicitRegister = STRING_LITERAL
DirSpec    = 'in' | 'out' | 'lateout'              DualDirSpec = 'inout' | 'inlateout'
```

ra: a source `asm!(…)` is a plain MACRO_CALL. The parser understands only the builtin forms that RA's own
builtin-macro expansion produces, `k#asm(…)`, `k#global_asm(…)`, `k#naked_asm(…)` (and the legacy
`builtin # asm(…)`): ASM_EXPR (`atom::parse_asm_expr`; also an item for global_asm), ASM_OPERAND_NAMED,
ASM_REG_OPERAND, ASM_DIR_SPEC, ASM_REG_SPEC (`parse_reg`), ASM_OPERAND_EXPR, ASM_CONST, ASM_SYM, ASM_LABEL,
ASM_CLOBBER_ABI (`parse_clobber_abi`), ASM_OPTIONS / ASM_OPTION (`parse_options`). rustc: parsed only when the macro
is expanded: `rustc_builtin_macros/src/asm.rs` → `rustc_parse::parser::asm::parse_asm_args` → `parse_asm_operand`,
`parse_options`, `parse_clobber_abi`, `parse_reg`; AST `ExprKind::InlineAsm(Box<InlineAsm>)`, `ItemKind::GlobalAsm`,
`InlineAsmOperand::{In, Out, InOut, SplitInOut, Const, Sym, Label}`, `InlineAsmOptions`,
`InlineAsmRegOrRegClass::{Reg, RegClass}`, `InlineAsmTemplatePiece`. Since `rustc-dump` does not expand macros,
rustc claims below come from the code; RA claims were checked with `k#asm`.

Discrepancies:
- R⊂ option `may_unwind` (UNSTABLE asm_unwind) is accepted by both parsers but missing from AsmOption.
- R⊃ `_` operands: `out(reg) _`, `lateout(reg) _`, `inout(reg) x => _` are allowed (rustc stores `None`), but
  `in(reg) _` / `inout(reg) _` are errors in rustc (`AsmUnderscoreInput`); the Reference derives them
  (UnderscoreExpression). RA accepts all (`k#asm("a", in(reg) _)` RA ✓).
- `sym` takes an expression that must be a path (rustc `AsmSymNoPath`), so qualified paths work; RA parses
  `type_path`, also parenthesized (`sym (foo::bar)`, test `asm_sym_paren`).
- RegSpec: rustc requires a non-raw identifier token (keywords allowed) or a non-raw string literal; RA accepts
  IDENT/`self`/`super`/`crate`/`Self` or any STRING (raw included).
- Templates: rustc parses an expression and then requires a (raw) string literal or a macro call; RA accepts any
  expression as a template (`k#asm(1 + 2)` RA ✓).
- `clobber_abi()` (empty): rustc ✗ (`NonABI`), as in the Reference; RA ✓.
- Templates must precede operands in both (`allow_templates`): `k#asm("a", options(), "b")` and
  `k#asm("a", x = in(reg) 1, "b")` RA ✗ "expected asm operand"; rustc errors the same way.
- `global_asm!` / `naked_asm!` reject `in`/`out`/`lateout`/`inout`/`inlateout`/`label` operands at parse time
  (`eat_operand_keyword` → AsmUnsupportedOperand); RA does not distinguish the macros.
- Operand names may be keywords in both (`fn = const 0`, RA test `asm_keyword_name`).

### 12. Naming map

#### 12.1 Reference nonterminals

"—" = no node of its own (flattened into the parent, or tokens). RA kinds are `SyntaxKind`s (ungrammar node =
CamelCase of the kind). rustc names are `rustc_ast::ast` types/variants.

| Reference nonterminal | rust-analyzer | rustc AST | notes |
|---|---|---|---|
| Crate | SOURCE_FILE | `Crate` | RA also holds SHEBANG, FRONTMATTER tokens |
| Item, VisItem | — (item node with ATTR*, VISIBILITY?) | `Item { attrs, vis, kind: ItemKind }` | |
| MacroItem | MACRO_CALL, MACRO_RULES | `ItemKind::MacCall`, `ItemKind::MacroDef` | `macro` 2.0: MACRO_DEF / `MacroDef{macro_rules:false}` |
| Module | MODULE (+ITEM_LIST) | `ItemKind::Mod(Safety, Ident, ModKind)` | |
| ExternCrate, CrateRef, AsClause | EXTERN_CRATE, NAME_REF, RENAME | `ItemKind::ExternCrate(Option<Symbol>, Ident)` | with `as`: Ident = new name, Symbol = original |
| UseDeclaration, UseTree | USE, USE_TREE, USE_TREE_LIST | `ItemKind::Use(UseTree)`, `UseTreeKind::{Simple, Nested, Glob}` | `as _` → RENAME with `_` |
| Function | FN | `ItemKind::Fn(Box<Fn>)`, `FnSig` | |
| FunctionQualifiers, ItemSafety | — (CONST_KW, ASYNC_KW, GEN_KW, UNSAFE_KW, SAFE_KW tokens in FN) | `FnHeader { constness: Const, coroutine_marker, safety: Safety, ext: Extern }` | `Safety::{Unsafe, Safe, Default}` |
| Abi | ABI | `Extern::{None, Implicit, Explicit(StrLit)}` / `StrLit` | |
| FunctionParameters | PARAM_LIST | `FnDecl.inputs: Vec<Param>` | closures and fn pointers reuse PARAM_LIST |
| SelfParam, ShorthandSelf, TypedSelf | SELF_PARAM (NAME `self`) | `Param` with `self` pattern; `SelfKind::{Value, Region, Pinned, Explicit}` | rustc has no separate node |
| FunctionParam, FunctionParamPattern | PARAM | `Param { pat, ty }` (`TyKind::CVarArgs` for `...`) | |
| FunctionReturnType, BareFunctionReturnType | RET_TYPE | `FnRetTy::{Default, Ty}` | |
| TypeAlias | TYPE_ALIAS | `ItemKind::TyAlias`, `AssocItemKind::Type`, `ForeignItemKind::TyAlias` | |
| Struct, StructStruct, TupleStruct | STRUCT | `ItemKind::Struct(Ident, Generics, VariantData)` | `VariantData::{Struct, Tuple, Unit}` |
| StructFields, StructField | RECORD_FIELD_LIST, RECORD_FIELD | `VariantData::Struct { fields }`, `FieldDef { ident: Some }` | |
| TupleFields, TupleField | TUPLE_FIELD_LIST, TUPLE_FIELD | `VariantData::Tuple`, `FieldDef { ident: None }` | |
| Enumeration, EnumVariants | ENUM, VARIANT_LIST | `ItemKind::Enum(Ident, Generics, EnumDef)` | |
| EnumVariant, EnumVariantTuple, EnumVariantStruct | VARIANT (+TUPLE_FIELD_LIST / RECORD_FIELD_LIST) | `Variant { data: VariantData }` | |
| EnumVariantDiscriminant | CONST_ARG under VARIANT | `Variant.disr_expr: Option<AnonConst>` | |
| Union | UNION | `ItemKind::Union` | |
| ConstantItem | CONST | `ItemKind::Const(Box<ConstItem>)`, `AssocItemKind::Const` | |
| StaticItem | STATIC | `ItemKind::Static(Box<StaticItem>)`, `ForeignItemKind::Static` | |
| Trait | TRAIT (+ASSOC_ITEM_LIST) | `ItemKind::Trait(Box<Trait>)` | aliases: RA TRAIT with `=`, rustc `ItemKind::TraitAlias` |
| Implementation, InherentImpl, TraitImpl | IMPL (+ASSOC_ITEM_LIST) | `ItemKind::Impl(Impl { of_trait: Option<Box<TraitImplHeader>> })` | trait = `TraitImplHeader.trait_ref: TraitRef` |
| ExternBlock | EXTERN_BLOCK (+EXTERN_ITEM_LIST) | `ItemKind::ForeignMod(ForeignMod)` | |
| ExternalItem | FN / STATIC / TYPE_ALIAS / MACRO_CALL | `ForeignItem` = `Item<ForeignItemKind>` | RA allows any item kind |
| AssociatedItem | CONST / FN / TYPE_ALIAS / MACRO_CALL | `AssocItem` = `Item<AssocItemKind>` | RA allows any item kind |
| Visibility | VISIBILITY (+VISIBILITY_INNER) | `Visibility { kind: VisibilityKind::{Public, Restricted{path, shorthand}, Inherited} }` | |
| InnerAttribute, OuterAttribute | ATTR (with `!`) / ATTR; DOC_COMMENT | `Attribute { kind: AttrKind::{Normal, DocComment}, style: AttrStyle::{Inner, Outer} }` | |
| Attr | UNSAFE_META, PATH_META, KEY_VALUE_META, TOKEN_TREE_META | `AttrItem { unsafety, path, args }` | |
| AttrInput | TOKEN_TREE / `=` Expr inside the META node | `AttrArgs::{Empty, Delimited(DelimArgs), Eq{expr}}` | |
| MetaItem, MetaSeq, MetaItemInner | (not parsed; TOKEN_TREE) | `MetaItem`, `MetaItemKind::{Word, List, NameValue}`, `MetaItemInner::{MetaItem, Lit}` | built by attribute parsing, not the item parser |
| MetaWord, MetaNameValueStr, MetaListPaths, MetaListIdents, MetaListNameValueStr | (not parsed) | `MetaItem` shapes | semantic sub-grammars |
| InlineAttribute, OptimizeAttribute, CollapseDebuginfoAttribute, CollapseDebuginfoOption, ProcMacroDeriveAttribute, DeriveMacroName, DeriveMacroAttributes | (not parsed) | (`rustc_attr_parsing` structures) | per-attribute grammars |
| ConfigurationPredicate, ConfigurationOption | CFG_ATOM | (cfg-stripping: `MetaItemInner`) | RA: also `true`/`false` |
| ConfigurationAll, ConfigurationAny, ConfigurationNot, ConfigurationPredicateList | CFG_COMPOSITE | (cfg-stripping) | RA does not check the keyword |
| CfgAttribute | CFG_META | (token tree until cfg-stripping) | |
| CfgAttrAttribute, CfgAttrs | CFG_ATTR_META | (token tree until expansion) | |
| CfgSelect, CfgSelectArms, CfgSelectConfigurationPredicate | MACRO_CALL (TOKEN_TREE) | `parse_cfg_select` result (expansion) | |
| GenericParams | GENERIC_PARAM_LIST | `Generics.params: Vec<GenericParam>` | |
| GenericParam | — (one of the three kinds) | `GenericParam { kind: GenericParamKind }` | |
| LifetimeParam | LIFETIME_PARAM | `GenericParamKind::Lifetime` | |
| TypeParam | TYPE_PARAM | `GenericParamKind::Type { default }` | |
| ConstParam | CONST_PARAM (+CONST_ARG default) | `GenericParamKind::Const { ty, default: Option<AnonConst> }` | |
| WhereClause | WHERE_CLAUSE | `WhereClause` | |
| WhereClauseItem, LifetimeWhereClauseItem, TypeBoundWhereClauseItem | WHERE_PRED | `WherePredicate { kind: WherePredicateKind::{RegionPredicate, BoundPredicate} }` | |
| Bounds, LifetimeBounds | TYPE_BOUND_LIST | `GenericBounds` (= `Vec<GenericBound>`) | |
| Bound, TraitBound | TYPE_BOUND | `GenericBound::{Trait(PolyTraitRef), Outlives, Use}` | modifiers: `TraitBoundModifiers` |
| UseBound, UseBoundGenericArgs, UseBoundGenericArg | TYPE_BOUND, USE_BOUND_GENERIC_ARGS, LIFETIME / NAME_REF | `GenericBound::Use(Vec<PreciseCapturingArg>)` | |
| Lifetime | LIFETIME (NAME-like, token LIFETIME_IDENT) | `Lifetime` | |
| ForLifetimes | FOR_BINDER | `bound_generic_params` / `ClosureBinder::For` / `FnPtrTy.generic_params` | RA: FOR_TYPE wraps a type |
| SimplePath, SimplePathSegment | PATH, PATH_SEGMENT, NAME_REF | `Path`, `PathSegment` | |
| PathInExpression, PathExprSegment, PathIdentSegment | PATH, PATH_SEGMENT, NAME_REF | `Path`, `PathSegment` | parse mode Expr |
| TypePath, TypePathSegment | PATH (in PATH_TYPE), PATH_SEGMENT | `Path` (in `TyKind::Path`) | parse mode Type |
| QualifiedPathType | TYPE_ANCHOR (first PATH_SEGMENT) | `QSelf { ty, position }` | |
| QualifiedPathInExpression, QualifiedPathInType | PATH whose first segment is a TYPE_ANCHOR | `Option<QSelf>` + `Path` | |
| GenericArgs (`<…>`), GenericArgList | GENERIC_ARG_LIST | `GenericArgs::AngleBracketed(AngleBracketedArgs)` | |
| GenericArgs (`(…) -> T`), TypeList | PARENTHESIZED_ARG_LIST (+RET_TYPE) | `GenericArgs::Parenthesized(ParenthesizedArgs)` | `(..)` RTN: RETURN_TYPE_SYNTAX / `ParenthesizedElided` |
| GenericArg | TYPE_ARG / LIFETIME_ARG / CONST_ARG / ASSOC_TYPE_ARG | `AngleBracketedArg::{Arg(GenericArg), Constraint}` | |
| GenericArgsConst | CONST_ARG | `GenericArg::Const(AnonConst)` | bare `N` is a TYPE_ARG / `GenericArg::Type` |
| GenericArgsBinding, GenericArgsBounds | ASSOC_TYPE_ARG | `AssocItemConstraint { kind: Equality{term} / Bound{bounds} }` | |
| Type, TypeNoBounds | — (one of the type nodes) | `Ty { kind: TyKind }` | no-bounds = `AllowPlus::No` / `type_no_bounds` |
| ParenthesizedType | PAREN_TYPE | `TyKind::Paren` | |
| TupleType | TUPLE_TYPE | `TyKind::Tup` | |
| NeverType | NEVER_TYPE | `TyKind::Never` | |
| RawPointerType | PTR_TYPE | `TyKind::Ptr(MutTy)` | |
| ReferenceType | REF_TYPE | `TyKind::Ref(Option<Lifetime>, MutTy)` | `&pin`: `TyKind::PinnedRef` |
| ArrayType | ARRAY_TYPE (+CONST_ARG) | `TyKind::Array(Ty, AnonConst)` | |
| SliceType | SLICE_TYPE | `TyKind::Slice` | |
| InferredType | INFER_TYPE | `TyKind::Infer` | |
| BareFunctionType, FunctionTypeQualifiers | FN_PTR_TYPE (FOR_TYPE when `for<>`) | `TyKind::FnPtr(FnPtrTy { safety, ext, generic_params, decl })` | |
| FunctionParametersMaybeNamedVariadic, MaybeNamedFunctionParameters, MaybeNamedFunctionParametersVariadic | PARAM_LIST | `FnDecl.inputs` | |
| MaybeNamedParam | PARAM | `Param` | |
| ImplTraitType, ImplTraitTypeOneBound | IMPL_TRAIT_TYPE | `TyKind::ImplTrait(NodeId, GenericBounds)` | |
| TraitObjectType, TraitObjectTypeOneBound | DYN_TRAIT_TYPE | `TyKind::TraitObject(GenericBounds, TraitObjectSyntax::{Dyn, None})` | bare `T` alone is PATH_TYPE / `TyKind::Path` |
| Pattern | OR_PAT (when `\|` present) or the single pattern | `PatKind::Or` | |
| PatternNoTopAlt, PatternWithoutModernRange | — | `Pat` | |
| LiteralPattern | LITERAL_PAT (+LITERAL) | `PatKind::Expr(Lit / Unary(Neg, Lit))` | |
| IdentifierPattern | IDENT_PAT (NAME) | `PatKind::Ident(BindingMode, Ident, Option<Pat>)` | |
| WildcardPattern | WILDCARD_PAT | `PatKind::Wild` | |
| RestPattern, StructPatternEtCetera | REST_PAT | `PatKind::Rest` / `PatFieldsRest::Rest` | |
| ModernRangePattern, RangeExclusivePattern, RangeInclusivePattern, RangeFromPattern, RangeToExclusivePattern, RangeToInclusivePattern, ObsoleteRangePattern | RANGE_PAT | `PatKind::Range(Option<Expr>, Option<Expr>, RangeEnd::{Excluded, Included(DotDotEq / DotDotDot)})` | |
| RangePatternBound | LITERAL_PAT / IDENT_PAT / PATH_PAT under RANGE_PAT | `Expr` (`Lit`, `Unary(Neg)`, `Path`) | |
| ReferencePattern | REF_PAT | `PatKind::Ref(Pat, Pinnedness, Mutability)` | `&&` split into two |
| StructPattern, StructPatternElements | RECORD_PAT, RECORD_PAT_FIELD_LIST | `PatKind::Struct(QSelf?, Path, Vec<PatField>, PatFieldsRest)` | |
| StructPatternFields, StructPatternField | RECORD_PAT_FIELD | `PatField { ident, pat, is_shorthand }` | |
| TupleStructPattern, TupleStructItems | TUPLE_STRUCT_PAT | `PatKind::TupleStruct(QSelf?, Path, Vec<Pat>)` | |
| TuplePattern, TuplePatternItems | TUPLE_PAT | `PatKind::Tuple` | |
| GroupedPattern | PAREN_PAT | `PatKind::Paren` | |
| SlicePattern, SlicePatternItems | SLICE_PAT | `PatKind::Slice` | |
| PathPattern | PATH_PAT | `PatKind::Path(QSelf?, Path)` | |
| Statement | — (LET_STMT, EXPR_STMT, item, `;` token) | `Stmt { kind: StmtKind }` | `;` → `StmtKind::Empty` |
| LetStatement | LET_STMT (+LET_ELSE) | `StmtKind::Let(Local { kind: LocalKind })` | |
| ExpressionStatement | EXPR_STMT (or tail) | `StmtKind::Semi` / `StmtKind::Expr` | |
| Statements | STMT_LIST contents | `Block.stmts` | |
| Expression, ExpressionWithoutBlock, ExpressionWithoutBlockNoAttrs, ExpressionWithBlock, ExpressionWithBlockNoAttrs, OperatorExpression | — | `Expr { kind: ExprKind }` | block-likeness: `classify::expr_is_complete` / `BlockLike` |
| BlockExpression, BlockExpressionNoInnerAttributes | BLOCK_EXPR (+STMT_LIST) | `ExprKind::Block(Block, None)` / `Block` | |
| AsyncBlockExpression | BLOCK_EXPR with ASYNC_KW | `ExprKind::Gen(CaptureBy, Block, CoroutineKind::Async, _)` | |
| ConstBlockExpression | BLOCK_EXPR with CONST_KW | `ExprKind::ConstBlock(AnonConst)` | |
| UnsafeBlockExpression | BLOCK_EXPR with UNSAFE_KW | `Block { rules: BlockCheckMode::Unsafe }` | |
| LabelBlockExpression, LoopLabel | BLOCK_EXPR with LABEL | `ExprKind::Block(Block, Some(Label))`, `Label` | |
| LoopExpression, InfiniteLoopExpression | LOOP_EXPR | `ExprKind::Loop(Block, Option<Label>, _)` | |
| PredicateLoopExpression | WHILE_EXPR | `ExprKind::While(cond, Block, Option<Label>)` | |
| IteratorLoopExpression | FOR_EXPR | `ExprKind::ForLoop(Box<ForLoop>)` | |
| BreakExpression | BREAK_EXPR | `ExprKind::Break(Option<Label>, Option<Expr>)` | |
| ContinueExpression | CONTINUE_EXPR | `ExprKind::Continue(Option<Label>)` | |
| ReturnExpression | RETURN_EXPR | `ExprKind::Ret(Option<Expr>)` | |
| LiteralExpression | LITERAL | `ExprKind::Lit(token::Lit)` | |
| PathExpression | PATH_EXPR | `ExprKind::Path(Option<QSelf>, Path)` | |
| GroupedExpression | PAREN_EXPR | `ExprKind::Paren` | |
| TupleExpression, TupleElements | TUPLE_EXPR | `ExprKind::Tup` | |
| ArrayExpression, ArrayElements | ARRAY_EXPR | `ExprKind::Array` / `ExprKind::Repeat(Expr, AnonConst)` | |
| IndexExpression | INDEX_EXPR | `ExprKind::Index` | |
| TupleIndexingExpression, FieldExpression | FIELD_EXPR (NAME_REF over INT_NUMBER / IDENT) | `ExprKind::Field(Expr, Ident)` | |
| CallExpression, CallParams | CALL_EXPR, ARG_LIST | `ExprKind::Call(Expr, Vec<Expr>)` | |
| MethodCallExpression | METHOD_CALL_EXPR (+GENERIC_ARG_LIST, ARG_LIST) | `ExprKind::MethodCall(Box<MethodCall>)` | |
| AwaitExpression | AWAIT_EXPR | `ExprKind::Await` | |
| UnderscoreExpression | UNDERSCORE_EXPR | `ExprKind::Underscore` | |
| StructExpression, StructExprFields, StructBase | RECORD_EXPR, RECORD_EXPR_FIELD_LIST | `ExprKind::Struct(Box<StructExpr>)`, `StructRest` | |
| StructExprField | RECORD_EXPR_FIELD | `ExprField { ident, expr, is_shorthand }` | |
| ClosureExpression, ClosureParameters, ClosureParam | CLOSURE_EXPR, PARAM_LIST, PARAM | `ExprKind::Closure(Box<Closure>)`, `FnDecl`, `Param` | |
| BorrowExpression | REF_EXPR | `ExprKind::AddrOf(BorrowKind, Mutability, Expr)` | |
| DereferenceExpression, NegationExpression | PREFIX_EXPR | `ExprKind::Unary(UnOp::{Deref, Neg, Not}, Expr)` | |
| TryPropagationExpression | TRY_EXPR | `ExprKind::Try` | |
| ArithmeticOrLogicalExpression, ComparisonExpression, LazyBooleanExpression | BIN_EXPR | `ExprKind::Binary(BinOp, Expr, Expr)` | |
| AssignmentExpression | BIN_EXPR (`=`) | `ExprKind::Assign` | |
| CompoundAssignmentExpression | BIN_EXPR (`op=`) | `ExprKind::AssignOp(AssignOp, Expr, Expr)` | |
| TypeCastExpression | CAST_EXPR | `ExprKind::Cast(Expr, Ty)` | |
| RangeExpression, RangeExpr, RangeFromExpr, RangeToExpr, RangeFullExpr, RangeInclusiveExpr, RangeToInclusiveExpr | RANGE_EXPR | `ExprKind::Range(Option<Expr>, Option<Expr>, RangeLimits)` | |
| IfExpression | IF_EXPR | `ExprKind::If(Expr, Block, Option<Expr>)` | |
| Conditions, LetChain, LetChainCondition, MatchConditions, MatchGuardChain, MatchGuardCondition | — (BIN_EXPR `&&` over LET_EXPR) | `ExprKind::Binary(And, ..)` over `ExprKind::Let` | |
| Scrutinee, MatchGuardScrutinee, ExcludedConditions, ExcludedMatchConditions | — | — | restrictions, not nodes |
| MatchExpression, MatchArms | MATCH_EXPR, MATCH_ARM_LIST | `ExprKind::Match(Expr, Vec<Arm>, MatchKind)` | |
| MatchArm | MATCH_ARM | `Arm { attrs, pat, guard, body: Option<Expr> }` | |
| MatchArmGuard | MATCH_GUARD | `Guard { cond }` | |
| MacroInvocation | MACRO_CALL (in MACRO_EXPR / MACRO_PAT / MACRO_TYPE) | `MacCall { path, args: DelimArgs }` | |
| MacroInvocationSemi | MACRO_CALL (item) / EXPR_STMT(MACRO_EXPR) | `ItemKind::MacCall`, `StmtKind::MacCall(MacCallStmt { style })` | |
| DelimTokenTree, TokenTree | TOKEN_TREE | `DelimArgs`, `tokenstream::TokenTree` | |
| MacroRulesDefinition, MacroRulesDef | MACRO_RULES | `ItemKind::MacroDef(Ident, MacroDef { macro_rules: true })` | |
| MacroRules, MacroRule, MacroMatcher, MacroMatch, MacroFragSpec, MacroRepSep, MacroRepOp, MacroTranscriber | (TOKEN_TREE; `crates/mbe`) | (`mbe::quoted::TokenTree`, `NonterminalKind`) | parsed at definition time |
| AsmArgs | ASM_EXPR (only for `k#asm`) | `InlineAsm` | source `asm!` = MACRO_CALL |
| FormatString, AsmAttrFormatString | template Expr children of ASM_EXPR | `InlineAsm.template` / `template_strs` | |
| AsmOperand, AsmAttrOperand, RegOperand, ParamName | ASM_OPERAND_NAMED (NAME), ASM_REG_OPERAND / ASM_CONST / ASM_SYM / ASM_LABEL | `InlineAsmOperand::{In, Out, InOut, SplitInOut, Const, Sym, Label}` | |
| DirSpec, DualDirSpec | ASM_DIR_SPEC | operand variant + `late` flag | |
| RegSpec, RegisterClass, ExplicitRegister | ASM_REG_SPEC | `InlineAsmRegOrRegClass::{RegClass, Reg}` | |
| DualDirSpecExpression | ASM_OPERAND_EXPR | `InOut` / `SplitInOut { in_expr, out_expr }` | |
| ClobberAbi | ASM_CLOBBER_ABI | `InlineAsm.clobber_abis` | |
| AsmOptions, AsmOption | ASM_OPTIONS, ASM_OPTION | `InlineAsmOptions` (bitflags) | |

#### 12.2 rust-analyzer nodes without a Reference counterpart

| RA kind | meaning |
|---|---|
| NAME vs NAME_REF | NAME = a defined name (items, params, bindings, IDENT_PAT, `self` in SELF_PARAM, labels' lifetimes use LIFETIME); NAME_REF = a use (path segments, fields, method names, tuple indices); the Reference uses IDENTIFIER for both |
| STMT_LIST | the `{ … }` of every block, carrying inner attributes, statements and tail; BLOCK_EXPR adds modifiers/label |
| ITEM_LIST, ASSOC_ITEM_LIST, EXTERN_ITEM_LIST | brace bodies of `mod`, trait/impl, extern blocks |
| VARIANT_LIST, RECORD_FIELD_LIST, TUPLE_FIELD_LIST, RECORD_EXPR_FIELD_LIST, RECORD_PAT_FIELD_LIST, MATCH_ARM_LIST, USE_TREE_LIST, GENERIC_PARAM_LIST, GENERIC_ARG_LIST, PARAM_LIST, ARG_LIST, TYPE_BOUND_LIST | explicit list nodes |
| PARENTHESIZED_ARG_LIST, RETURN_TYPE_SYNTAX | `Fn(A) -> B` args; `(..)` return-type notation |
| TYPE_ANCHOR | the `<T as Tr>` head of a qualified path |
| RET_TYPE, ABI, RENAME, LABEL, LET_ELSE, VISIBILITY_INNER, FOR_BINDER, TRY_BLOCK_MODIFIER | small wrappers for `-> T`, `extern "C"`, `as x`, `'a:`, `else {}`, `(in path)`, `for<..>`, `try bikeshed T` |
| FOR_TYPE | a type preceded by `for<..>` (fn pointers, legacy `for<'a> Trait`) |
| MACRO_EXPR, MACRO_PAT, MACRO_TYPE | context wrappers around MACRO_CALL |
| MACRO_ITEMS, MACRO_STMTS | roots for parsing macro expansions (`entry::top::macro_items` / `macro_stmts`) |
| MACRO_DEF | `macro` 2.0 definition |
| LET_EXPR | `let P = e` as an expression (conditions), checked by validation |
| CFG_META, CFG_ATTR_META, CFG_ATOM, CFG_COMPOSITE, CFG_PRED_EXPR, CFG_PRED_PAT | structured `cfg`/`cfg_attr` and `k#cfg(..)` |
| PATH_META, KEY_VALUE_META, TOKEN_TREE_META, UNSAFE_META, DOC_COMMENT | attribute content kinds; doc comments as nodes |
| ASM_EXPR, ASM_OPERAND_NAMED, ASM_REG_OPERAND, ASM_DIR_SPEC, ASM_REG_SPEC, ASM_OPERAND_EXPR, ASM_CONST, ASM_SYM, ASM_LABEL, ASM_CLOBBER_ABI, ASM_OPTIONS, ASM_OPTION | `k#asm`/`k#global_asm`/`k#naked_asm` |
| FORMAT_ARGS_EXPR, FORMAT_ARGS_ARG, OFFSET_OF_EXPR, INCLUDE_BYTES_EXPR | `k#format_args(..)`, `k#offset_of(T, a.b)`, `k#include_bytes` (RA builtin-macro expansions) |
| OR_PAT, BOX_PAT, CONST_BLOCK_PAT, DEREF_PAT, NOT_NULL | `a \| b`; `box p` (removed in rustc); `const {}` patterns (removed in rustc); `k#deref(p)`; `!p` |
| PATTERN_TYPE | `k#pattern_type(T is P)` |
| BECOME_EXPR, YIELD_EXPR, YEET_EXPR | `become e`, `yield e`, `do yeet e` |
| IMPL_RESTRICTION, MUT_RESTRICTION | `impl(crate) trait`, `mut(crate) field` |
| CONST_ARG | wrapper for const generic args, array lengths, discriminants, const param defaults, field defaults |
| LIFETIME_ARG, TYPE_ARG, ASSOC_TYPE_ARG | generic argument kinds |

#### 12.3 Syntax parsed by rustc (and/or RA) that the Reference does not describe

All examples rustc ✓ (`rustc-dump check`, i.e. accepted by the parser; the feature gate comes later).

| syntax | example | rustc AST | RA | status |
|---|---|---|---|---|
| try blocks | `try { 1 }`, `try bikeshed T { 1 }` | `ExprKind::TryBlock(Block, Option<Ty>)` | ✓ BLOCK_EXPR + TRY_BLOCK_MODIFIER | try_blocks, try_blocks_heterogeneous |
| yeet | `do yeet 1` | `ExprKind::Yeet` | ✓ YEET_EXPR | yeet_expr |
| tail calls | `become g()` | `ExprKind::Become` | ✓ BECOME_EXPR | explicit_tail_calls |
| yield | `yield 1`, `x.yield` | `ExprKind::Yield(YieldKind::{Prefix, Postfix})` | prefix ✓, postfix ✗ | coroutines / yield_expr |
| gen blocks/fns | `gen {}`, `async gen {}`, `gen move {}`, `gen fn f() {}` | `ExprKind::Gen(.., CoroutineKind::{Gen, AsyncGen})` | ✓ | gen_blocks (2024; `gen` reserved) |
| coroutine closures | `static \|\| 1`, `static move \|\| {}` | `Closure.movability` | ✓ | coroutines |
| closure binders | `for<'a> \|x: &'a u8\| x` | `ClosureBinder::For` | ✓ | closure_lifetime_binder |
| const closures | `const \|\| 1` | `Closure.constness` | ✓ | const_closures |
| use closures, `.use` | `use \|\| x`, `x.use` | `CaptureBy::Use`, `ExprKind::Use` | ✗ | ergonomic_clones |
| move expressions | `move(x)` | `ExprKind::Move(Expr, Span)` | ✗ | move_expr |
| postfix match | `x.match { _ => {} }` | `ExprKind::Match(.., MatchKind::Postfix)` | ✗ | postfix_match |
| async for | `for await x in y {}` | `ForLoopKind::ForAwait` | ✗ | async_for_loop |
| super let | `super let x = 1;` | `Local::super_` | ✓ | super_let |
| guard patterns | `(y if y > 0)` | `PatKind::Guard` | ✗ | guard_patterns |
| never patterns | `match x { ! }` | `PatKind::Never`, `Arm.body = None` | ✗ (NOT_NULL node) | never_patterns |
| deref patterns | `let k#deref(x) = y;` | `PatKind::Deref` | ✓ DEREF_PAT | deref_patterns |
| `mut ref` bindings | `mut ref y` | `BindingMode(ByRef::Yes, Mut)` | ✗ | mut_ref |
| pinned refs | `&pin mut x`, `&pin const T`, `&pin mut self`, `ref pin mut z` | `BorrowKind::Pin`, `TyKind::PinnedRef`, `SelfKind::Pinned`, `ByRef::Yes(Pinned, _)` | ✗ | pin_ergonomics |
| pattern types | `k#pattern_type(u32 is 1..)` | `TyKind::Pat(Ty, TyPat)` (`TyPatKind::{Range, NotNull, Or}`) | ✓ PATTERN_TYPE | pattern types |
| unsafe binders | `unsafe<'a> &'a u8`, `k#wrap_binder(x)`, `k#unwrap_binder(x)` | `TyKind::UnsafeBinder`, `ExprKind::UnsafeBinderCast` | ✗ | unsafe_binders |
| field/view types | `k#field_of(S, a)`, `k#view_type(S.{a, b})` | `TyKind::FieldOf`, `TyKind::View` | ✗ | field_projections, view types |
| forced keywords | `k#offset_of(S, a)`, `k#type_ascribe(x, u8)` | `ExprKind::OffsetOf`, `ExprKind::Type` | `k#offset_of` ✓ (OFFSET_OF_EXPR), `k#type_ascribe` ✗ | forced_keywords (2021+); `builtin #` removed (rustc ✗, RA ✓) |
| default field values | `struct S { x: u8 = 1 }`, `struct S(u8 = 1);`, `S { .. }` | `FieldDefExtras.default`, `StructRest::Rest` | record ✓, tuple ✗ | default_field_values |
| unsafe fields | `struct S { unsafe x: u8 }` | `FieldDefExtras.safety` | ✓ | unsafe_fields |
| unnamed variants | `enum E { _ }` | `Variant.ident = _` | ✓ | unnamed_enum_variants |
| impl/mut restrictions | `pub impl(crate) trait T {}`, `struct S { mut(self) x: u8 }` | `Trait.impl_restriction`, `FieldDefExtras.mut_restriction` | ✓ | impl_restriction, mut_restriction |
| delegation | `reuse a::f;`, `reuse T::{f, g};`, `reuse T::*;`, `reuse <S as T>::f { self.0 }` | `ItemKind::Delegation`, `ItemKind::DelegationMac` | ✗ | fn_delegation |
| const block items | `const { assert!(true); }` (module level) | `ItemKind::ConstBlock` | ✗ | const_block_items |
| const traits/impls | `const trait T {}`, `const impl T for S {}`, `T: [const] A`, `~const`, `const A` | `Trait.constness`, `Impl.constness`, `BoundConstness` | ✓ (RA also old `impl const T`) | const_trait_impl |
| async bounds | `T: async Fn()` | `BoundAsyncness::Async` | ✓ | async_trait_bounds |
| negative bounds | `T: !Sized` | `BoundPolarity::Negative` | ✗ | negative_bounds (internal) |
| non-lifetime binders | `for<T> fn(T)`, `where for<T> T: Copy` | `bound_generic_params` | ✓ | non_lifetime_binders |
| return type notation | `T::method(..): Send` | `GenericArgs::ParenthesizedElided` | ✓ RETURN_TYPE_SYNTAX | return_type_notation |
| assoc const equality | `Foo<N = 3>` | `Term::Const` | ✓ | gca_min_const_items |
| generic const items | `const C<T>: u8 = 1 where T: Copy;` | `ConstItem.generics` | ✓ | generic_const_items |
| `type const` | `type const C: u8 = 1;` | — (rustc ✗) | ✓ CONST + TYPE_KW | RA-only |
| auto traits, trait aliases | `auto trait T {}`, `trait T = A + B;` | `IsAuto::Yes`, `ItemKind::TraitAlias` | ✓ | auto_traits, trait_alias |
| specialization, final | `default fn`, `default impl`, `final fn` | `Defaultness::{Default, Final}` | ✓ | specialization / min_specialization |
| decl macros | `macro m() {}`, `pub macro m { () => {} }` | `MacroDef { macro_rules: false }` | ✓ MACRO_DEF | decl_macro |
| extern types | `extern { type T; }` | `ForeignItemKind::TyAlias` | ✓ | extern_types |
| where-predicate attributes | `where #[cfg(a)] T: Copy` | `WherePredicate.attrs` | ✗ | where_clause_attrs |
| contracts | `fn f() -> u8 contract_requires { .. } contract_ensures e { .. }` | `Fn.contract: FnContract` | ✗ | contracts_internals |
| negative impls | `impl !T for S {}` | `ImplPolarity::Negative` | ✓ | negative_impls (TraitImpl `!` is in the Reference) |
| guard fragment | `macro_rules! m { ($g:guard) => {} }` | `NonterminalKind::Guard` | (tt) | macro_guard_matcher |
| frontmatter | `---\n…\n---` at file start | (lexer) | ✓ FRONTMATTER token | frontmatter |
| removed syntax | `box p` patterns, `const { }` patterns, `builtin #`, `impl const T` | rustc ✗ (RECOVERY) | RA ✓ | box_patterns (removed 1.100), inline_const_pat (removed 1.88) |
| internal | `test_binder_constraints!` bodies, `gca!(..)` | `ItemKind::TestBinderConstraints`, `ExprKind/TyKind::GcaMacro` | — | test_binder_constraints, gca_* (macro-produced) |
