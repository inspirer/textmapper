---
layout: default
title: Textmapper &middot; Documentation
kind: documentation
---

# Language Reference

## Introduction

A Textmapper grammar file describes a lexer, a parser, and the options that control code generation. Files use UTF-8 encoding and the `.tm` extension by convention.

A grammar file has up to five parts, in this order:

1. A header naming the grammar and target language.
2. Generation options.
3. A `:: lexer` section declaring tokens and lexical rules.
4. A `:: parser` section declaring production rules and directives.
5. An optional `%%` section with Go `text/template` overrides for generated code.

Omit `:: parser` (or set `genParser = false`) to generate a standalone lexer and token enum. To pair a generated parser with a handwritten or Flex lexer, keep `:: lexer` to declare your tokens without regular expressions.

Whitespace and line breaks act only as separators. Single-line comments start with `#` or `//`. Block comments use `/* ... */`.

Identifiers are case-sensitive sequences of letters, digits, and underscores that do not start with a digit. Dashes are allowed in the middle of an identifier (for example, `no-eoi`), matching many reference grammars. Terminal symbols can also be written in single quotes (`'if'`, `'+'`) or double quotes (`"=="`), which keeps keywords and punctuation readable.

## Options

Every grammar starts with a `language` header declaring the grammar name and target language (`go`, `cc`, `ts`, or `rust`). Semantic actions and symbol types are written in that target language. Zero or more generation options follow the header.

```
language js(go);     // A JavaScript/TypeScript parser in Go.

package = "github.com/example/js"
eventBased = true
tokenStream = true
optimizeTables = true

# ... lexer specification
# ... parser specification
```

Option names are case-sensitive, and each option can be set only once. Values are validated at compile time and can be booleans, integers, strings, or string arrays (trailing commas are allowed).

See [Target languages](#target-languages) below for the full reference of common and language-specific options.

---

# Lexer

## Lexer rules

A lexer breaks an input string into a stream of tokens. The `:: lexer` section consists of rules mapping regular expressions to terminal symbols, with optional priorities, attributes, and semantic actions.

```
# <token> [(<id>)] [{<type>}]: /<regexp>/ [<priority>] [(<attr>)] [{<code>}]
IntegerConstant:  /0|[1-9][0-9]*/   { reportInteger(l.Text()) }
```

The generated lexer scans left to right and always picks the longest match (so `/==/` beats `/=/`). When a rule with an action matches, its code executes before the token is returned.

By default, lexers decode UTF-8 code points and skip a leading UTF-8 byte order mark (`skipByteOrderMark = true`). Set `scanBytes = true` to generate an 8-bit byte-oriented DFA instead, or `caseInsensitive = true` to fold case across all rules.

### Token IDs and space tokens

Textmapper derives each terminal's generated enum name automatically from its grammar name. To choose a specific generated identifier, add it in parentheses right after the token name:

```
'@' (at): /@/     // generates AT instead of the default name
```

Tokens marked with `(space)` are skipped by the lexer and excluded from the parser's input stream:

```
WhiteSpace: /[\n\r\t ]+/    (space)
Comment:    /#[^\r\n]*/     (space)
```

`(space)` is a property of the terminal itself, not of an individual rule. You cannot declare the same terminal as both space and non-space, and you can attach `(space)` to a pattern-less terminal declaration (`Comment: (space)`). When a space rule has no semantic action and always matches a single ASCII character (such as `/[\t ]/`), the lexer skips whole runs of such characters without stepping the DFA. Rules with repetition, like `/[\n\r\t ]+/` above, are scanned by the DFA as usual.

### Predefined and pattern-less tokens

Two terminals are predefined:

* `eoi`: end of input. Returned automatically at the end of the stream. You can also bind custom patterns to it:

  ```
  # Treat Ctrl-Z as end-of-input.
  eoi: /\x1a/
  ```

* `invalid_token`: emitted when no rule matches the input. See [Backtracking and invalid tokens](#backtracking-and-invalid-tokens).

Extract reusable sub-expressions into named patterns:

```
digit = /[0-9]/
IntegerConstant: /{digit}+/
```

Omit the pattern to declare a terminal without a lexer rule. For example, declaring `error:` provides the terminal used by [error recovery](#error-recovery) rules in the parser, and declaring `TYPE:` lets lexer code reclassify tokens dynamically (the classic [lexer hack](https://en.wikipedia.org/wiki/The_lexer_hack)):

```
error:
TYPE:
ID: /[a-zA-Z][a-zA-Z_0-9]*/
  {
    if isType(l.Text()) {
      tok = token.TYPE
    }
  }
```

Inside a lexer action, `tok` holds the matched token and `space` is a boolean that skips the token when set to `true`.

## Associated values

Any terminal or nonterminal can carry a semantic value during parsing. Declare its type in braces right after the symbol name:

```
IntegerConstant {int}: /[0-9]+/
```

To compute a terminal's value in Go, assign to `$$` in its lexer action (`$$` expands to `l.value`):

```
IntegerConstant {int}: /[0-9]+/ { $$ = mustParseInt(l.Text()) }
ID {string}:           /[a-z]+/ { $$ = l.Text() }
```

In C++ and Rust, a parser rule without a semantic action forwards the associated value of its first right-hand side symbol to the left-hand side (converting or moving it as appropriate). Go does not forward values: the left-hand side value stays `nil` unless an action assigns `$$`.

How symbol values are stored and populated depends on the target language:

* **Go** stores values as `interface{}` (`any`), populated from `l.Value()` on shift.
* **C++** stores nonterminal values in a typed `std::variant` (default) or `union` on the parser stack.
* **Rust** stores both terminal and nonterminal values in a generated `StackValue` enum and converts typed terminals from `&str` via the `TokenValue<'a>` trait (with built-in implementations for `&'a str` and `String`).
* **TypeScript** focuses on event-based parsing and AST construction rather than embedded parser semantic actions.

See [Target languages](#target-languages) for the details of each target.

## Lexer conflicts

When two rules match the exact same string, Textmapper reports a conflict. Rewriting regular expressions to exclude keywords quickly becomes unreadable, so Textmapper provides two ways to resolve conflicts.

The preferred mechanism is the `(class)` attribute. Use it on a general pattern (such as identifiers) when other rules match fixed strings (keywords) that are subsets of it:

```
# 'keyword' wins over identifier because it is a constant specialization.
identifier: /[a-zA-Z]+/   (class)
'keyword':  /keyword/
```

For every constant pattern, Textmapper checks whether it matches a `(class)` rule. Each constant can specialize only one class rule, so class rules must not overlap. Specializations must be active in the exact same set of start conditions as their class rule, and every class rule must have at least one specialization.

Under the hood, class specializations compile into a fast lookup switch instead of bloating the lexer DFA.

The second mechanism is numerical priorities. Higher numbers win; the default priority is `0`:

```
# 'void' matches kw_void because -1 < 0.
identifier: /[a-zA-Z]+/   -1
kw_void:    /void/
```

Use priorities sparingly. They resolve conflicts silently and can mask overlapping rules as your grammar grows.

## Start conditions

Heterogeneous languages often need different lexical rules in different contexts (strings, comments, JSX, template literals). Start conditions split the lexer into states.

The lexer is in one start condition at a time and starts in the predefined `initial` state. Lexer actions switch states by updating the lexer's state field:

```
commentStart: /\/\*/ (space) { l.State = StateInComment }
```

Prefix a rule with `<...>` to restrict it to specific start conditions:

```
<initial, inComment> space: /[\t\x20]+/ (space)
```

Declare start conditions with `%s` (inclusive) or `%x` (exclusive). Rules without a `<...>` prefix are active in all inclusive start conditions. By default `initial` is inclusive, though you can re-declare it under `%x`.

```
%s initial, afterComma;
%x inComment, inStringLiteral;

identifier: /[a-zA-Z_]+/       # active in initial and afterComma
<initial> ',': /,/             { l.State = StateAfterComma }
```

Use `<*>` to activate a rule in every inclusive and exclusive start condition:

```
<*> space: /[\t\x20]+/ (space)
```

At the end of the input, the lexer returns `eoi` in every start condition, including exclusive ones without an `eoi` rule. To run code at that point (for example, to report an unterminated construct and reset the state), add an explicit `/{eoi}/` rule:

```
<inStringLiteral> eoi: /{eoi}/   { reportUnterminatedString(); l.State = StateInitial }
```

Group rules that share start conditions into a scope block. Scopes can nest, and inner rules can override the inherited conditions:

```
<inComment, inJavadoc> {
  commentText: /\*|[^*@]+/ (space)
  commentEnd:  /\*\//      (space) { l.State = StateInitial }
  eoi:         /{eoi}/             { reportUnclosedComment(); l.State = StateInitial }

  <inComment> atSign: /@/ (space)

  <inJavadoc> {
    javadocTag: /@[a-zA-Z]*/ (space)
  }
}
```

The same character sequence can produce different tokens in different states:

```
<newLine> TAB:        /\t/
<initial> ignoredTab: /\t/ (space)
```

## Backtracking and invalid tokens

When the lexer cannot match any rule, it emits `invalid_token` covering the rejected input. Invalid tokens are skipped by the parser (unless injected into the AST with `%inject`).

```
# Unterminated string literals become invalid_token up to the line break.
StringLiteral: /"[^"\n\r]*"/
```

Because lexers find the longest match, a DFA may consume characters optimistically and backtrack when a longer match fails. On broken input, backtracking can split an unfinished construct into unrelated tokens. For example, an unclosed `/* ...` comment would backtrack and emit `'/'` followed by `'*'`:

```
commentChars = /([^*]|\*+[^*\/])*\**/
MultiLineComment: /\/\*{commentChars}\*\//

'*': /\*/
'/': /\//
```

Add an explicit `invalid_token` rule to capture the incomplete prefix and eliminate backtracking:

```
# Captures unclosed multiline comments instead of backtracking to '/', '*'.
invalid_token: /\/\*{commentChars}/
```

The same pattern applies to three-dot operators:

```
'.':           /\./
invalid_token: /\.\./
'...':         /\.\.\./
```

Most real-world lexers need no backtracking at all. Set `nonBacktracking = true` in your options to enforce this at compile time:

```
nonBacktracking = true
```

When enabled, Textmapper fails compilation whenever any rule requires backtracking and prints the exact regex states that caused it, so you can either adjust the rules or add explicit `invalid_token` patterns. Legitimate uses of backtracking (such as identifiers containing dashes or escaped Unicode sequences) are rare.

## Regular expressions

Textmapper regular expressions are close to Flex/POSIX with Unicode support. Capturing groups, lookbehind assertions, and non-greedy quantifiers are not supported because they have no place in DFA-based lexing.

### Characters and escapes

```
c              matches the character 'c'
.              any character except '\n'
\a             alert (bell, '\x07')
\f             form-feed ('\x0c')
\n             newline ('\x0a')
\r             carriage-return ('\x0d')
\t             tab ('\x09')
\v             vertical tab ('\x0b')
\ooo           character with 3-digit octal value (up to \377)
\xhh           character with 2-digit hex value
\x{h...}       character with hex value
\uhhhh         character with 4-digit hex value
\u{h...}       character with hex value
\Uhhhhhhhh     character with 8-digit hex value
\U{h...}       character with hex value
\Q...\E        match enclosed characters literally (no escaping needed)
\              escape the following non-alphabetic character (including _)
\\             literal backslash
```

### Character classes and set subtraction

```
[abc]          a, b, or c
[_a-zA-Z]      underscore, a-z, or A-Z
[^abc]         any character except a, b, or c (includes '\n' unless excluded)
[a-z-[aeiou]]  set difference: a-z minus vowels
[\p{L}-\p{Lu}] set difference using character class escapes
\d             digit: [0-9]
\D             non-digit: [^0-9]
\s             whitespace: [ \t\n\v\f\r]
\S             non-whitespace: [^\s]
\w             word character: [a-zA-Z_0-9]
\W             non-word character: [^\w]
\p{prop}       any character matching Unicode category, script, or property
\P{prop}       negation of \p{prop} (also \p{^prop})
\pL, \PL       single-letter Unicode category shortcut
```

`[^a-z]` matches `\n`. Add `\n` explicitly (`[^a-z\n]`) to stop at line endings.
{:.alert .alert-info}

`\p{...}` supports all Unicode general categories (`Lu`, `Ll`, `L`, `Nd`, `Zs`, etc.), Unicode scripts (`Latin`, `Greek`, `Cyrillic`, ...), Unicode properties (`Other_ID_Start`, `Other_ID_Continue`, `Pattern_Syntax`, `Pattern_White_Space`, `White_Space`, ...), plus `Any` and `Ascii`.

For example, Unicode Default Identifier Syntax (UAX #31) can be written directly:

```
IDStart  = /[_\p{L}\p{Nl}\p{Other_ID_Start}-\p{Pattern_Syntax}-\p{Pattern_White_Space}]/
IDFollow = /{IDStart}|[\p{Mn}\p{Mc}\p{Nd}\p{Pc}\p{Other_ID_Continue}-\p{Pattern_Syntax}-\p{Pattern_White_Space}]/
```

In `scanBytes = true` mode, character classes are restricted to `0x00..0xff` (only `\p{Any}` and `\p{Ascii}` are allowed), while standalone non-ASCII literals and Unicode escapes expand into their UTF-8 byte sequences.

### Operators, flags, and quantifiers

```
RS             concatenation
R|S            union
(R)            grouping
(?i)           enable case-insensitive matching for the rest of the group/pattern
(?-i)          disable case-insensitive matching
(?i:R)         match R case-insensitively
(?-i:R)        match R case-sensitively
R?             zero or one
R*             zero or more
R+             one or more
R{n}           exactly n times
R{n,}          at least n times
R{n,m}         between n and m times
{name}         expand named pattern 'name'
{eoi}          end-of-input (allowed at the end of a pattern only)
```

`bar*` parses as `ba(r*)`. Use parentheses for `(bar)*`.
{:.alert .alert-info}

### Common Unicode categories

```
L              Letter (Lu | Ll | Lt | Lm | Lo)
Lu, Ll, Lt     Letter: uppercase, lowercase, titlecase
Lm, Lo         Letter: modifier, other
M              Mark (Mn | Mc | Me)
N              Number (Nd decimal digit, Nl letter, No other)
P              Punctuation (Pc connector, Pd dash, Ps open, Pe close, Pi/Pf quotes, Po other)
S              Symbol (Sm math, Sc currency, Sk modifier, So other)
Z              Separator (Zs space, Zl line, Zp paragraph)
C              Other (Cc control, Cf format, Cs surrogate, Co private use, Cn unassigned)
```

---

# Parser

## Production rules

The `:: parser` section defines EBNF-like production rules that rewrite tokens bottom-up to one or more start symbols. By default, the start symbol is named `input`:

```
input : %empty ;
```

Separate alternatives for a nonterminal with `|`:

```
input : Identifier | IntegerConstant ;
```

Use `%input` to choose custom start symbols or define multiple entry points. Each non-synthetic entry point gets its own parse method in the generated code:

```
%input start, expr;
start : Identifier '=' expr ;
expr  : IntegerConstant ;
```

### Empty rules (`%empty`)

An empty alternative can be written empty (`/* empty */`) or marked explicitly with `%empty`. Setting `noEmptyRules = true` (which is **enabled by default in C++**) makes `%empty` mandatory on every empty alternative, catching accidental empty branches early:

```
OptSemi :
    ';'
  | %empty
;
```

### Extending nonterminals

Use `extend` to append new alternatives to a nonterminal declared earlier in the file. This keeps large grammars modular, for instance by separating language extensions from a base specification:

```
PrimaryExpr -> Expr :
    Identifier
  | Literal
;

extend PrimaryExpr -> Expr :
    JsxElement
;
```

### Optional suffix (`opt`)

Appending `opt` to a symbol reference (for example, `Identifieropt`) automatically synthesizes an optional nonterminal matching either that symbol or empty:

```
# Implicitly creates: Identifieropt : Identifier | %empty ;
input : Identifieropt ;
```

The suffix defaults to `"opt"` and can be changed via `optInstantiationSuffix` (for example, `optInstantiationSuffix = "_opt"`), or set to `""` to disable automatic optional instantiation. If a symbol ending in that suffix is explicitly declared in the grammar, that declaration is used as-is.

## Rule syntax extensions

Textmapper supports EBNF extensions directly on the right-hand side of rules: grouping, optionals, inline alternations, and lists. Textmapper expands them into plain context-free productions before generating LALR tables.

### Grouping, optionals, and alternation

Parentheses group sequences, `?` makes a symbol or group optional, and `|` allows inline alternation. Each `?` or inline alternation expands into separate rules covering all combinations:

```
javaImport : 'import' 'static'? qualifiedID ('.' '*')? ';' ;

# Expands to 4 rules:
#   javaImport : 'import' qualifiedID ';'
#              | 'import' qualifiedID '.' '*' ';'
#              | 'import' 'static' qualifiedID ';'
#              | 'import' 'static' qualifiedID '.' '*' ';'
```

Unlike the `opt` suffix, `?` does not introduce a new nonterminal. That avoids extra reductions and often eliminates LR conflicts, at the cost of expanding more rules.

```
# Matches "block ID code" or "block ID semicolon".
element : 'block' ID ('code' | 'semicolon') ;
```

### Lists and separators

Use `+` (one or more) or `*` (zero or more) to define repeated elements without writing manual recursive rules. For delimited lists, use the `separator` keyword inside parentheses (separators must be terminals):

```
# One or more methods.
input : method+ ;

# Zero or more comma-separated parameters.
methodHeader : Identifier '(' (parameter separator ',')* ')' ;
```

Like `opt` vs `?`, `elem*` creates a nullable list nonterminal, while `elem+?` inlines the empty case on the caller side. Inlining produces more rules but avoids LR conflicts in tight contexts.

In **C++** and **Rust**, syntax extensions integrate automatically with associated values: `?` and `opt` wrap typed symbols in `std::optional<T>` / `Option<T>`, and `+` / `*` (including separated lists) automatically construct `std::vector<T>` / `Vec<T>`.

### Expansion limits and syntax restrictions

Deeply nested `?` and inline choices can multiply rules exponentially. Two options guard against runaway expansion:

* `expansionWarn` (default `256`): logs a warning when expanding a single rule yields more than this many productions.
* `expansionLimit` (default `65536`): fails compilation if a single rule exceeds this limit.

To keep a grammar restricted to a simpler subset (for instance, for portability or team style rules), pass expression kinds to `disableSyntax`:

```
disableSyntax = ["Lookahead", "Templates", "NestedChoice", "Arrow"]
```

Supported names include `Templates`, `NestedChoice`, `Optional`, `List`, `Set`, `Lookahead`, `Arrow`, `StateMarker`, `Command`, `Conditional`, `Prec`, `Shift`, `Reduce`, `Assign`, and `Append`.

## Semantic actions

Semantic actions are blocks of target-language code `{ ... }` executed when the parser reduces a rule (or reaches a mid-rule action). End-of-rule actions typically assign the rule's result to `$$`.

### Referencing symbols and aliases

Symbols on the right-hand side can be referenced by position or by name. When the same symbol appears more than once in a rule, or to give a group or list a clean name, attach an alias in square brackets (`symbol[alias]`):

```
expr {int} :
    expr[left] '+' expr[right]   { $$ = $left + $right; }
  | ID '(' argumentsopt ')'      { $$ = call($ID, $argumentsopt); }
;
```

You can also alias parenthesized groups or lists:

```
stmt : ('let' | 'var')[kw] ID '=' expr ;
call : ID '(' (expr separator ',')*[args] ')' ;
```

When an alias spans multiple symbols, its combined location is available, while accessing its value is an error.

Bracket aliases (`symbol[alias]`) are for semantic actions. Prefix roles (`left=expr`, `list+=item`) are for event-based AST fields (see [Arrow notation](#arrow-notation)).
{:.alert .alert-info}

By default, an auto-instantiated optional symbol `Fooopt` is referenced as `$Fooopt`. Set `aliasIncludesOptSuffix = false` to reference it as `$Foo`.

### Target-language conventions

Semantic action placeholders follow the conventions of the target language:

* **Go** uses 0-based positional indices (`$0`, `$1`, ...), named references (`$name`), `$$` for writing the LHS value, `${left()}` for reading the typed LHS value, `${first()}` / `${last()}` for the first and last RHS symbols, and properties `.offset`, `.endoffset`, and `.sym` (for example, `${ID.offset}`, `${expr.endoffset}`, `${ID.sym}`). Missing optional symbols evaluate to `nil` (for values/symbols) or `-1` (for offsets).
* **C++ and Rust** use Bison-style 1-based positional indices (`$1`, `$2`, ...), named references (`$name`), `$$` for the typed LHS value, and `@1`, `@name`, `@$` for symbol locations. Symbols under `?` or inline alternations are automatically wrapped in `std::optional<T>` (C++) or `Option<T>` (Rust). Setting `maxRuleSizeForOrdinalRef` (default `16`) disables positional `$N`/`@N` references in long rules to encourage explicit aliases.

See [Target languages](#target-languages) for complete examples in Go, C++, and Rust.

### Mid-rule actions

Actions can also appear in the middle of a rule. Only symbols to the left of the action are in scope, and `$$` is forbidden.

```
expr :
    expr { fieldAccess($expr); } '.' ID
  | expr { methodAccess($expr); } '.' ID '(' arguments ')'
;
```

Each mid-rule action introduces an auxiliary empty nonterminal, so it can cause LALR conflicts (as in the example above, where LALR(1) cannot decide which action to run before seeing `'('`). In Rust, mid-rule actions receive borrowed references (`&T`) to preceding symbols, while end-of-rule actions move owned values (`T`). Mixing mid-rule actions with state markers in the same rule is not supported.

If no symbols can follow an action after expansion, it becomes a regular end-of-rule action. Multiple end-of-rule actions execute left to right when the rule is reduced:

```
# Runs aParsed() when "read a" is reduced.
input : 'read' ('a' { aParsed(); } | 'b' | 'c') ;

# Both actions run in order when "minus expr" is reduced.
input : ('minus' { handleMinus(); })? expr { handleExpr(); } ;
```

## Symbol locations

The generated lexer and parser track byte offsets for every token and nonterminal in the source text. A nonterminal's range starts at its first right-hand side symbol and ends at its last. An empty rule gets a zero-length range at the start offset of the next non-whitespace token.

```
# Go example: pass byte offsets into the AST constructor.
assignment {*Assignment} :
    ID '=' expr
      { $$ = &Assignment{Name: $ID, Val: $expr, Start: ${ID.offset}, End: ${expr.endoffset} } }
;
```

In C++ and Rust, read locations with `@name`, `@1`, and `@$`:

```
# Rust example:
JSONMember {Member<'a>} :
    JSONString ':' JSONValue
      { $$ = Member { key: $JSONString, loc: @JSONString, value: $JSONValue }; }
;
```

If a nonterminal ends with a nullable nonterminal that matched empty, its end offset stretches to the start of the next token (absorbing trailing whitespace and comments):

```
# For "( prefix  )", the range of clause reaches the ')'.
clause : prefix suffixopt ;

# Expanding with '?' avoids the trailing nullable symbol.
clause : prefix suffix? ;
```

For event-based parsers in Go, TypeScript, and Rust, you can also enable `fixWhitespace = true`, which trims trailing whitespace from reported node ranges automatically.

The lexer also tracks 1-based line numbers by default (`tokenLine = true`). Enable `tokenColumn = true` for 1-based byte columns and `tokenLineOffset = true` to record the byte offset of the current line start.

## Token sets

Textmapper computes which tokens can appear at the start, end, interior, or boundaries of any nonterminal and exposes them directly in the grammar via `set(...)`. Placed on the right-hand side of a rule, `set(<expr>)` matches any single terminal in that set.

```
<term>                 that single terminal
<nonterm>              all terminals that can appear anywhere inside nonterm
first <nonterm>        terminals that can start nonterm
last <nonterm>         terminals that can end nonterm
follow <nonterm>       terminals that can follow nonterm (may include eoi)
precede <nonterm>      terminals that can precede nonterm
<named_set>            another set declared with %generate
<set> | <set>          union
<set> & <set>          intersection
~<set>                 complement (may include eoi)
(<set>)                grouping
```

Both `follow` and `~` can include `eoi`. Subtract it explicitly when needed:

```
set(follow X & ~eoi)
set(~(first X | eoi))
```

Token sets are great for matching opaque blocks or keeping lookahead rules short:

```
BracesContent :
    '{' BracesContent+? '}'
  | set(~(eoi | '{' | '}'))
;

# Confirm a type cast after checking one token past ')'.
StartOfCast : '(' Type ')' set(first Primary) ;
```

Use `%generate` to export a computed token set into generated code (for use in custom lexers, token streams, or tests), and to reuse named sets inside other `set(...)` expressions or `%shift`/`%reduce` markers:

```
%generate Literals = set(first JSONValue);
%generate NonLiterals = set(~(Literals | eoi));
```

Named sets may reference other sets declared later in the file and can even be self-referential (for example, `%generate list = set(list | ',');`). Token sets are resolved across all `%input` entry points.

In Go, generated sets are emitted as typed arrays (for example, `var Literals = [...]token.Type{ ... }`). The name `afterErr` is reserved: when error recovery is enabled, Textmapper automatically generates `afterErr = set(follow error)`.

## Prefix parsing

Sometimes you want to parse only a prefix of the input and leave the rest untouched (for example, embedded expressions or sub-parsers). Mark the start symbol with `no-eoi` in `%input`:

```
%input Stmt no-eoi;
Stmt : Expr ';' ;
```

The parser stops as soon as `Stmt` is reduced (and still returns its associated value if typed).

The one requirement is that the accepting state after the last terminal must be an LR(0) state: it cannot need a lookahead token to decide whether to stop. A rule like `file : declaration* ;` always inspects the next token to see if another declaration follows, so it cannot be `no-eoi`. Nonterminals that end with an explicit terminator (such as `';'` or `')'`) satisfy this requirement naturally.

## Parser algorithm and table optimization

Textmapper generates deterministic [shift-reduce](https://en.wikipedia.org/wiki/Shift-reduce_parser) LALR(1) parsers. The parser scans tokens left to right, pushing shifted tokens and reduced nonterminals onto a parsing stack together with their states, locations, and optional values.

At every step the parser performs one of two core actions:

* **Shift** pushes the next token onto the stack and transitions to a new state via the *goto* table.
* **Reduce** pops the N right-hand side symbols of a production, executes its semantic action or reports its AST node, and pushes the left-hand side nonterminal onto the stack.

Trace for `int i = 5 + 3;`:

{:.table .table-bordered}
| Stack | Remaining input | Action |
|---|---|---|
| `<empty>` | `int i = 5 + 3;` | Shift |
| `int` | `i = 5 + 3;` | Reduce (`type : int`) |
| `type` | `i = 5 + 3;` | Shift |
| `type ID(i)` | `= 5 + 3;` | Shift (2 times) |
| `type ID = INT(5)` | `+ 3;` | Reduce (`expr : INT`) |
| `type ID = expr` | `+ 3;` | Shift (2 times) |
| `type ID = expr + INT(3)` | `;` | Reduce (`expr : INT`) |
| `type ID = expr + expr` | `;` | Reduce (`expr : expr + expr`) |
| `type ID = expr` | `;` | Shift |
| `type ID = expr ;` | | Reduce (`var_decl : type ID = expr ;`) |
| `var_decl` | | Reduce (`input : var_decl`) |
| `input` | | `<success>` |

If no shift or reduce applies, the parser triggers an **Error** action (reporting a syntax error and optionally running error recovery). If a production uses a parser-powered lookahead, the parser runs the lookahead sub-parser to choose the next transition.

### IELR(1) mode (`ielr = true`)

By default, Textmapper generates LALR(1) tables, merging all parser contexts that share an LR(0) core into a single state. That keeps tables small, but mixing contexts has two edge cases on grammars that are valid LR(1) but not LALR(1):

* **Spurious reduce/reduce conflicts**: two rules only conflict because LALR(1) forgets which prefix led into the state:

  ```
  S : 'a' E 'a' | 'b' E 'b' | 'a' F 'b' | 'b' F 'a' ;
  E : 'e' ;
  F : 'e' ;
  ```

* **Silent rejection of valid inputs**: when a rule wins over a shift via precedence or `%reduce`, LALR(1) applies that reduction even in contexts where the rule cannot legally reduce (for example, `S : 'a' A 'a' | 'b' A 'b' ; A : 'a' %reduce 'a' | 'a' 'a' ;` rejects `baab`).

Setting `ielr = true` enables IELR(1): Textmapper splits only the states where different contexts require different actions. The generated parser accepts all canonical LR(1) grammars at a tiny fraction of canonical LR(1) state count (for example, the Rust grammar goes from 4,841 to 4,843 states compared to 88,052 in canonical LR(1)).

Two limits apply:

* Context splitting can grow exponentially on pathological grammars; Textmapper reports an error if more than 65,536 pre-merge state copies are needed.
* Contexts are compared by single-token lookahead. With `lalr(2)` and up, states are split only when `lalr(k)` cannot resolve a conflict without splitting.

### Table compression and Bison export

By default, Textmapper emits straightforward action/goto tables. For production parsers, three optimization options shrink table size and speed up parsing:

* `optimizeTables = true`: packs action and goto rows with displacement compression for O(1) lookups instead of binary search.
* `minimizeDFA = true`: merges equivalent LR states before the tables are compressed, reducing the state count and table size.
* `defaultReduce = true`: Bison-style default reductions in non-LR(0) states for even tighter displacement packing (takes effect when `optimizeTables = true`).

Set `writeBison = true` to also emit the expanded grammar in Bison format (`<name>.y`) for inspection or comparison with Bison.

## Grammar ambiguities

Because LALR parsers are deterministic, every valid input must have a single parse tree. Textmapper rejects ambiguous grammars at compile time by reporting conflicts:

* **Shift/Reduce**: the parser can either shift the lookahead token or reduce a completed rule on the stack.
* **Reduce/Reduce**: two different rules can reduce the top of the stack on the same lookahead token.

The classic shift/reduce conflict is the [Dangling Else](https://en.wikipedia.org/wiki/Dangling_else):

```
:: parser

expr : num | id | pred | ifexpr ;
pred : id '==' num ;

ifexpr :
    'if' pred expr               # rule 1
  | 'if' pred expr 'else' expr   # rule 2
;
```

Compiling this grammar reports:

```
input: 'if' pred expr
shift/reduce conflict (next: 'else')
    ifexpr : 'if' pred expr
```

The message shows an example stack leading to the conflict (`'if' pred expr`), the offending lookahead token (`'else'`), and the rule ready to reduce (`ifexpr : 'if' pred expr`).

For `if a==1 if b==2 3 else 4`, the parser cannot tell whether `else 4` belongs to the outer `if` (reduce rule 1 now) or the inner `if` (shift `'else'` for rule 2).

Textmapper offers several tools to resolve or inspect conflicts:

1. **Per-rule `%shift` and `%reduce` markers**: resolve shift/reduce conflicts for specific lookahead tokens or token sets without touching operator precedence.
2. **Operator precedence (`%left`, `%right`, `%nonassoc`, `%prec`)**: resolves expression operator ambiguities cleanly.
3. **IELR(1) (`ielr = true`)**: splits LALR states where contexts differ, eliminating spurious reduce/reduce conflicts and context-merging bugs in LR(1) grammars.
4. **Parser-powered lookaheads (`(?= ...)`)**: disambiguates constructs requiring arbitrary lookahead.
5. **`.greedy` state marker**: resolves shift/reduce and reduce/reduce conflicts locally by keeping only marked items in a state.
6. **Grammar templates (`%flag`, `%lookahead flag`)**: splits nonterminals statically to exclude ambiguous productions in specific contexts.
7. **Expected conflict counts (`%expect`, `%expect-rr`)**: assert an exact number of shift/reduce or reduce/reduce conflicts (for Bison compatibility):

   ```
   %expect 2;
   %expect-rr 0;
   ```

8. **Experimental LALR(k) (`:: parser lalr(k)`)**: when targeting Go with `optimizeTables = false`, you can declare `:: parser lalr(2)` (up to `lalr(8)`) to resolve reduce/reduce conflicts automatically using up to *k* lookahead tokens.

To inspect parser states, lookahead sets, and conflicts in detail, run `textmapper debug -tables -conflicts` or pass `-verbose` to `textmapper generate`.

## Associativity and precedence

Expression grammars with infix operators are naturally ambiguous without precedence rules. For example:

```
expr :
    IntegerConstant
  | expr '+' expr
  | expr '-' expr
  | expr '*' expr
  | expr '^' expr
;
```

You could stratify this into `add_expr`, `mul_expr`, `pow_expr`, and so on, but that bloats the grammar and adds extra reductions for every literal. Instead, declare operator associativity and precedence in `:: parser` using `%left`, `%right`, and `%nonassoc`:

```
%left '+' '-';
%left '*' '/' '%';
%right '^';
%nonassoc '..';
```

* Terminals in each directive are **space-separated** and terminated by `;`.
* **Associativity** determines how equal-precedence operators group: `%left` groups left-to-right (`(1 - 2) - 3`), `%right` groups right-to-left (`2 ^ (3 ^ 2)`), and `%nonassoc` rejects chaining (`1 .. 2 .. 3` becomes a syntax error).
* **Precedence** increases downward: directives declared earlier have lower precedence; directives declared later bind tighter.

Each rule inherits the precedence of its last terminal by default. Override it with `%prec <terminal>` anywhere in the rule (before an optional `->` arrow).

When a shift/reduce conflict occurs and both the rule and the lookahead token have precedence:

* **Shift** if the lookahead has higher precedence, or equal precedence with `%right`.
* **Reduce** if the rule has higher precedence, or equal precedence with `%left`.
* **Error** if both have equal precedence with `%nonassoc`.

### Unary minus

Unary `'-'` binds tighter than binary `'-'` and `'*'`. Introduce a pattern-less terminal solely for precedence and attach it with `%prec`:

```
:: lexer
UMINUS:

:: parser
%left '+' '-';
%left '*';
%nonassoc UMINUS;

expr :
    IntegerConstant
  | expr '+' expr
  | expr '-' expr
  | expr '*' expr
  | '-' expr %prec UMINUS
;
```

Without `%prec UMINUS`, the unary rule would inherit the precedence of `'-'`, its last terminal. No conflict would be reported, but `-1 * 2` would silently parse as `-(1 * 2)` instead of `(-1) * 2`.

## Per-rule conflict resolution (`%shift` and `%reduce`)

Operator precedence works well for expressions, but using dummy lowest-precedence tokens (like `%prec resolveShift`) for non-operator conflicts pollutes the precedence table and can silently resolve conflicts on unrelated tokens.

Instead, attach `%shift` or `%reduce` directly to a rule to resolve shift/reduce conflicts **only** for the listed lookahead tokens, leaving conflicts on every other token reported as errors.

### Resolving Dangling Else

To make `'else'` bind to the inner `if`, shift `'else'` instead of reducing the short `if` rule:

```
expr : num | id | pred | ifexpr ;
pred : id '==' num ;

ifexpr :
    'if' pred expr %shift 'else'
  | 'if' pred expr 'else' expr
;
```

No dummy tokens or precedence directives are needed, and any conflict on a token other than `'else'` is still caught at compile time.

### Targets and validation rules

`%shift` and `%reduce` each take one argument: a single terminal, a named token set declared with `%generate`, or an inline `set(...)` expression:

```
expr :
    'if' pred expr %shift 'else'
  | primary %shift set('(' | '[' | '.')
  | item %shift OperandStart %reduce ';'
;
```

Key rules and compile-time checks:

* **Placement**: allowed on top-level rules only (not inside parenthesized groups). Markers must follow all symbols of the rule (and precede any `->` arrow); they can be combined with `%prec` and semantic actions.
* **Priority**: `%shift` and `%reduce` take precedence over `%prec` and operator precedence directives.
* **One of each**: a rule can have at most one `%shift` and one `%reduce`. Both may appear on the same rule as long as their token sets do not overlap.
* **No effect on `eoi` or `(space)`**: like `%prec`, neither marker ever resolves conflicts on `eoi` or `(space)` tokens. Passing an empty set, or one containing only `eoi` and `(space)` tokens, is a compile-time error.
* **Unused-marker check**: a `%shift` or `%reduce` marker that does not resolve at least one conflict (across all expanded or templated copies of its rule) fails compilation, preventing stale markers from masking future conflicts.
* **Bison export**: Bison has no equivalent, so `writeBison = true` preserves `%shift` and `%reduce` as comments in `.y` output.

## Grammar templates

Nonterminals can be parameterized with boolean flags to enable or disable productions statically at compile time. Textmapper instantiates only the combinations actually reached from `%input`.

```
%flag withComma;

list<withComma> :
    elem
  | [withComma]  list ',' elem
  | [!withComma] list elem
;

file :
    list<withComma: true>
  | '[' list<withComma: false> ']'
;
```

Use `+` and `~` as shorthand for `true` and `false`:

```
file :
    list<+withComma>
  | '[' list<~withComma> ']'
;
```

Grammar-level `%flag` parameters propagate automatically from a caller into any referenced nonterminal that declares the same parameter (both recursive `list` references above inherit `withComma`). You can also give a flag a default value or declare a local flag inline on a nonterminal:

```
%flag a;
%flag b = true;

nt<a, b> : '(' nt ')' | elem ;
file     : nt<+a> ;              # b defaults to true

localNt<flag foo = false> :
    [foo] 'x' | 'y' ;
```

Predicates support `!`, `&&`, and `||`:

```
nt<a, b, c> :
    '(' ')'
  | [a && b || c] '(' nt<a: b> ')'
;
```

### Lookahead flags

Regular flags must be listed on every intermediate nonterminal between the caller and the predicate. **Lookahead flags** (`%lookahead flag`) do not need to be listed on nonterminals at all; they propagate automatically down the **left-most** nonterminal of every rule. This makes excluding constructs at the start of a statement effortless (as in JavaScript):

```
%lookahead flag NoFuncClass = false;

PrimaryExpression :
    Identifier
  | [!NoFuncClass] ClassExpression
;

ExpressionStatement<Yield, Await> -> ExprStmt :
    Expression<+NoFuncClass> ';' ;
```

If a lookahead flag argument does not reach any predicate inside the nonterminal it is applied to, Textmapper reports a compile-time error. Lookahead flags also cannot propagate through a nonterminal that has an empty alternative or a rule starting with an optional clause (`?` or `*`); Textmapper reports those cases as errors too.

## Parser-powered lookaheads

Some ambiguities cannot be solved by LALR(1) or precedence, for instance distinguishing `(a, b) => ...` (a lambda) from `(a, b)` (a parenthesized expression) or `(Type) expr` (a cast). Textmapper lets you express these declaratively with lookahead predicates `(?= ...)`.

```
Lambda        : (?= StartOfLambda) '(' Parameters ')' '->' LambdaBody ;
Parenthesized : (?= !StartOfLambda) '(' Expression ')' ;

StartOfLambda : '(' Parameters ')' '->' ;
```

A lookahead predicate lists one or more nonterminals (optionally negated with `!` and joined with `&`). Lookahead predicates only accept nonterminals, not terminals.

Under the hood, each lookahead compiles into an empty nonterminal. Where there is no conflict, it is a cheap empty reduction. Where two or more lookahead nonterminals compete in the same state, Textmapper builds a minimal decision tree at compile time and verifies that all conflicting predicates are mutually exclusive.

At runtime, when the parser reaches the ambiguous state, it clones the lexer (or token stream) and runs a lightweight prefix sub-parser for `StartOfLambda` to decide which branch to take.

Disambiguating N alternatives requires N - 1 sub-parsers, evaluated in the order listed in the predicates. Below, `CastStart` runs first; `LambdaStart` runs only if `CastStart` fails:

```
Expr :
    (?= !CastStart & !LambdaStart) '(' Expr ')'
  | (?= CastStart & !LambdaStart)  '(' Type ')' Expr
  | (?= LambdaStart)               '(' Parameters ')' '->' LambdaBody
;
```

### Controlling lookahead complexity

Two options protect against slow parsing on pathological inputs like `((((((1))))))`:

* `recursiveLookaheads = true`: enables lookahead memoization when a lookahead sub-parser itself invokes lookaheads (supported in Go, C++, and TypeScript). This prevents exponential backtracking.
* `maxLookahead = N`: validates at compile time that every lookahead nonterminal matches at most `N` tokens (rejecting recursive or unbounded lookaheads), guaranteeing linear-time parsing.

Lookahead sub-parsers never execute semantic actions or emit AST events.
{:.alert .alert-info}

## State markers

Place `.markerName` anywhere on the right-hand side of a rule to mark the parser states at that position.

```
ReturnStatement :
    'return' ';'
  | 'return' .noLineBreak Expression ';'
;
```

A marker can appear in multiple rules; Textmapper collects every parser state containing at least one marked position and exposes it to generated code: in Go, a `noLineBreakState` constant when a single state is marked or a `noLineBreakStates` map otherwise; `IsInnoLineBreakState()` in C++; `is_no_line_break_state(state)` in Rust. Custom hooks can inspect the current state at runtime, for instance to decide whether a line break triggers automatic semicolon insertion.

### Built-in state markers

Three marker names have special meaning to Textmapper:

* `.recoveryScope`: confines error recovery to the enclosing rule (see [Error recovery](#error-recovery)).
* `.greedy`: compile-time conflict resolver. Whenever a parser state's core contains at least one item at `.greedy`, all non-greedy items are dropped from that state. This resolves both shift/reduce and reduce/reduce conflicts cleanly without emitting any runtime table:

  ```
  # Prefer the longer production and prefer shift over reduce.
  N : a | a '+' N | a '+' .greedy a '+' N ;
  elem : a | a .greedy b | b ;
  ```

* `.lr0`: compile-time assertion. Fails compilation if the parser state at `.lr0` is not an LR(0) state (i.e., if it requires a lookahead token). Useful for guaranteeing zero-lookahead invariants before lexer state switches or prefix boundaries. Emits no runtime table.

## Error recovery

By default, a generated parser stops at the first syntax error. For editors, IDEs, and linters, you usually want to keep parsing broken code and build a partial AST.

Declaring the predefined `error:` terminal in `:: lexer` and using it in parser rules activates error recovery:

```
:: lexer
error:

:: parser
statement :
    expr_statement ';'
  | error ';'          # skip broken input up to the next semicolon
;
```

When a syntax error occurs:

1. The parser calls the configured error handler (`ErrorHandler` in Go/TypeScript, error callback in C++, `Listener::syntax_error` in Rust). Returning `false` aborts immediately (Go and TypeScript provide `StopOnFirstError` for this).
2. Otherwise, the parser unwinds the stack until it finds a state that can shift `error`, skips as few input tokens as possible until the next token can be accepted after `error`, shifts a synthetic `error` token covering the skipped range, and resumes parsing.
3. The parser stays in recovery mode until 3 consecutive tokens are shifted successfully, suppressing cascading duplicate error reports.

When error recovery is active, Textmapper automatically generates `afterErr = set(follow error)`.

### Confining recovery with `.recoveryScope`

Without boundaries, error recovery may unwind out of a nested block and match an unexpected closing delimiter against an outer construct. Place `.recoveryScope` after an opening delimiter to confine recovery inside that rule:

```
# Input:
#   delay(func() {
#       foo)       // unexpected ')' is contained inside Block
#   })
Block :
    '{' .recoveryScope Statement* '}' ;
```

In C++ and Rust, you can also set `trackReduces = true` to record the states reduced since the last shift, enabling richer syntax error diagnostics.

---

# AST

Textmapper supports two ways to produce an AST:

1. **Semantic actions**: assemble AST structs directly in `{ ... }` blocks and return the root from `Parse(...)`:

   ```
   expr {Expression} :
       id             { $$ = IdExpr{$id} }
     | '(' expr ')'   { $$ = Parenthesized{$expr} }
   ;

   input {Expression} : expr ;
   ```

2. **Event-based parsing (`eventBased = true`)**: keep the grammar free of target-language code and annotate rules with **arrow notation** (`->`).

## Arrow notation

Enable event-based mode with:

```
eventBased = true
```

Arrow notation instructs the parser to emit a `(NodeType, [NodeFlags,] startOffset, endOffset)` event whenever a rule (or part of a rule) reduces. Events arrive in strict post-order (children before parents, properly nested and non-overlapping), which uniquely defines the syntax tree.

Attach a default node type to a nonterminal, override it on individual rules, or wrap a parenthesized sub-range:

```
IfStatement -> IfStatement :
    'if' expr block
  | 'if' expr block 'else' block     -> IfElseStatement
;

Call :
    ID '(' (Args ','? -> ArgList) ')' ;
```

You can also emit zero-length nodes in the middle of a rule (useful for marking missing constructs), though empty ranges at the very end of a rule are forbidden:

```
Func : 'fn' (%empty -> EmptyParams) '->' Type ;
```

Arrow notation can be combined with semantic actions and `%prec`, and must appear last in the rule or nonterminal header:

```
Foo {int} -> Foo :
    IntegerConstant { $$ = $IntegerConstant } %prec IntegerConstant -> IntFoo ;
```

## Node flags

Attach one or more flags after a slash (`/`) on any arrow clause or `%inject` directive:

```
Expression -> BinaryExpr/Infix,Pure :
    Expression '+' Expression ;

%inject MultiLineComment -> Comment/Block,Doc;
```

When any flag is used in the grammar, Textmapper generates a `NodeFlags` type and passes it to the listener on every node event. C++, TypeScript, and Rust also generate a constant for every flag name. In Go, declare the constants yourself in a handwritten file of the same package. They share the package namespace with node types, so pick flag names that differ from node names:

```
const (
	Infix NodeFlags = 1 << iota
	Pure
	Block
	Doc
)
```

## Interfaces and field roles

Use `%interface` to declare an abstract node category covering a set of concrete node types. Interface nodes are never emitted as events; instead, they generate selectors and typed Go interfaces, and verify at compile time that every production produces a matching child:

```
%interface Statement;

Statement -> Statement :
    IfStatement
  | WhileStatement
  | ';'              -> EmptyStatement
;
```

Combine a concrete node and an interface with `as`:

```
CtorCall -> CtorCall as Statement :
    'this' '(' args ')' ';' ;
```

Assign field roles with `name=` (single field or list) and `name+=` (append into a merged list field) so generated AST accessors have clear method names:

```
BinaryExpr -> BinaryExpr :
    left=expr '+' right=expr ;

CtorBody -> Body :
    '{' stmt+=CtorCall? stmt+=Statement* '}' ;
```

## Injecting tokens (`%inject`)

Use `%inject` in `:: parser` to emit individual tokens as AST events, including `(space)` tokens like comments and `invalid_token`:

```
%inject Comment -> Comment;
%inject MultiLineComment -> Comment/Block;
%inject Identifier -> Identifier;
%inject invalid_token -> InvalidToken;
```

When a `(space)` token is injected, the lexer stops discarding it and passes it to the parser (or `TokenStream`), which buffers it and emits it in the right place in the event stream without affecting grammar matching.

## AST options and `TokenStream`

Several options build on `eventBased = true`:

* `eventAST = true` (Go, TypeScript): generates an untyped CST/AST `Tree`, `Node`, and `Parse(...)` builder reconstructing the tree from listener events.
* `eventFields = true` (Go): enforces AST structural checks (lists must have a single type or interface; repeated child types must have field roles) and, paired with `eventAST = true`, generates strongly typed AST wrapper structs (`ast/ast.go`, `ast/factory.go`).
* `genSelector = true` (Go, TypeScript): generates node type/category selectors even without `eventFields = true`.
* `fileNode = "File"`: suppresses emitting the root node on rule reduction so the AST builder (or caller) emits a single root node spanning `[0, len(input)]`, capturing leading and trailing comments.
* `nodePrefix = "Ast"`: prepends a prefix to generated node type names.
* `extraTypes = ["InsertedSemicolon", "CustomExpr -> Expr"]`: declares synthetic node types (optionally implementing `%interface` categories via `->`) emitted from custom code.
* `fixWhitespace = true` (Go, TypeScript, Rust): trims trailing whitespace from reported node ranges when rules end with nullable nonterminals.
* `tokenStream = true` (Go, TypeScript, Rust): generates a `TokenStream` adapter between `Lexer` and `Parser`. It handles injected token buffering, lookahead copying, and provides clean hooks for context-sensitive token rewriting (such as JavaScript semicolon insertion or Rust token splitting).

---

# Target languages

Textmapper generates self-contained, production-grade lexers and parsers for four target languages: **Go** (`go`), **C++** (`cc`), **TypeScript** (`ts`), and **Rust** (`rust`).

All targets share the same grammar syntax, lexer DFA compiler, LALR(1) engine, displacement table compressor, and template override system, but each target generates idiomatic code tailored to its language's memory model, error handling, and ecosystem.

## Target comparison

{:.table .table-bordered}
| Feature | Go (`go`) | C++ (`cc`) | TypeScript (`ts`) | Rust (`rust`) |
|---|---|---|---|---|
| Runtime dependencies | None (stdlib) | C++17 + Abseil | None | None (`std`) |
| Lexer DFA & Unicode | Yes | Yes (or Flex) | Yes | Yes |
| Event-based (`eventBased`) | Yes | Yes | Yes (required) | Yes |
| Generated AST (`eventAST`) | Yes (+ typed `eventFields`) | No | Yes (untyped `Tree`) | No |
| Selectors (`genSelector`) | Yes | No | Yes | No |
| `TokenStream` | Yes | No | Yes | Yes |
| `fixWhitespace` | Yes | No | Yes | Yes |
| Parser semantic actions | 0-based (`$0`, `${a.offset}`) | 1-based (`$1`, `@1`, `absl::Status`) | Not emitted | 1-based (`$1`, `@1`, `Result`) |
| Auto `Option`/`Vec` for `?`/`+`/`*` | No | Yes (`std::optional`/`std::vector`) | No | Yes (`Option`/`Vec`) |
| `recursiveLookaheads` | Yes | Yes | Yes | No |
| `lalr(k)` (experimental) | Yes (unoptimized) | No | No | No |
| Context cancellation | Yes (`cancellable`) | No | No | No |

## Customizing generated code

### Inline templates (`%%`) and external overrides

Generated files are rendered with Go's `text/template` engine. Append a `%%` delimiter at the bottom of a `.tm` file to override built-in template blocks, for example to add fields to `Lexer`, `Parser`, or `TokenStream`, inject custom imports, or run logic after every token:

{% raw %}
```
%%

{{define "stateVars"}}
	inString bool
{{end}}

{{define "initStateVars"}}
	l.inString = false
{{end}}

{{define "onAfterNext"}}
	if tok == token.QUOTE {
		l.inString = !l.inString
	}
{{end}}
```
{% endraw %}

For larger customizations shared across grammars, place `.go.tmpl` files in a directory and pass `-i dir1,dir2` to `textmapper generate` (use `-x` to disable built-in templates completely).

### Handwritten overrides (`customImpl`)

When a generated method needs complex custom logic (such as automatic semicolon insertion or custom error recovery), list its name in `customImpl`. Textmapper omits generating that method or struct so you can implement it cleanly in a separate handwritten file alongside the generated code:

```
customImpl = ["fetchNext", "recoverFromError", "skipBrokenCode"]
```

## Common generation options

These options are accepted across targets (target restrictions are noted where applicable).

### Lexer options

{:.table .table-bordered}
| Option | Type | Default | Description |
|---|---|---|---|
| `scanBytes` | `bool` | `false` | Generate an 8-bit byte-oriented DFA instead of decoding Unicode code points. |
| `caseInsensitive` | `bool` | `false` | Fold case across all lexer regular expressions. |
| `tokenLine` | `bool` | `true` | Track 1-based line numbers in the lexer. |
| `tokenLineOffset` | `bool` | `false` | Track the byte offset of the start of the current line. |
| `tokenColumn` | `bool` | `false` | Track 1-based byte column offsets for tokens. |
| `nonBacktracking` | `bool` | `false` | Fail compilation if any lexer rule requires backtracking. |
| `skipByteOrderMark` | `bool` | `true` | Skip a leading UTF-8 BOM (`\xef\xbb\xbf`) at the start of input. |

### Parser and optimization options

{:.table .table-bordered}
| Option | Type | Default | Description |
|---|---|---|---|
| `genParser` | `bool` | `true` | Generate parser code. Set to `false` for lexer-only generation. |
| `ielr` | `bool` | `false` | Enable IELR(1) state splitting so all LR(1) grammars are accepted. |
| `optimizeTables` | `bool` | `false` | Emit displacement-compressed O(1) action/goto tables. |
| `minimizeDFA` | `bool` | `false` | Merge equivalent LR states to shrink tables. |
| `defaultReduce` | `bool` | `false` | Use Bison-style default reductions in non-LR(0) states (with `optimizeTables = true`). |
| `noEmptyRules` | `bool` | `false` (`true` in `cc`) | Require explicit `%empty` on every empty alternative. |
| `recursiveLookaheads` | `bool` | `false` | Memoize nested runtime lookaheads (Go, C++, TypeScript). |
| `maxLookahead` | `int` | `0` | Maximum allowed token length for lookahead nonterminals (`0` = unlimited). |
| `optInstantiationSuffix` | `string` | `"opt"` | Suffix for auto-instantiated optional nonterminals (`""` disables). |
| `aliasIncludesOptSuffix` | `bool` | `true` | Include the optional suffix in default semantic action symbol names. |
| `expansionLimit` | `int` | `65536` | Error if expanding a single rule produces more than N rules. |
| `expansionWarn` | `int` | `256` | Warn if expanding a single rule produces more than N rules. |
| `disableSyntax` | `[]string` | `[]` | Forbid listed grammar expression kinds (e.g., `["Lookahead", "Templates"]`). |
| `maxRuleSizeForOrdinalRef` | `int` | `16` | Disable positional `$N`/`@N` references in C++/Rust rules longer than N symbols. |
| `debugParser` | `bool` | `false` | Emit runtime shift/reduce debug tracing. |
| `writeBison` | `bool` | `false` | Also write the expanded grammar in Bison format (`<name>.y`). |
| `customImpl` | `[]string` | `[]` | Omit listed methods/types so you can provide handwritten implementations. |

### Event-based parsing and AST options

{:.table .table-bordered}
| Option | Type | Default | Targets | Description |
|---|---|---|---|---|
| `eventBased` | `bool` | `false` | All | Emit node events from arrow notation and `%inject` directives. |
| `tokenStream` | `bool` | `false` | `go`, `ts`, `rust` | Generate a `TokenStream` adapter between lexer and parser. |
| `fixWhitespace` | `bool` | `false` | `go`, `ts`, `rust` | Trim trailing whitespace from reported node ranges. |
| `eventAST` | `bool` | `false` | `go`, `ts` | Generate untyped `Tree`/`Node` AST reconstruction from events. |
| `genSelector` | `bool` | `false` | `go`, `ts` | Generate node type and `%interface` selectors. |
| `eventFields` | `bool` | `false` | `go` | Validate AST field shapes and generate typed AST wrapper structs. |
| `fileNode` | `string` | `""` | All | Root node type omitted on rule reduction so the builder/caller emits it over `[0, len(input)]`. |
| `nodePrefix` | `string` | `""` | All | Prefix prepended to generated node type names. |
| `extraTypes` | `[]string` | `[]` | All | Additional node types (e.g. `["Foo", "Bar -> Expr"]`). |

---

## Go (`go`)

Go is Textmapper's flagship target and supports the complete feature set, including full typed AST generation, `TokenStream`, context cancellation, and experimental `lalr(k)`. Generated code has **zero external runtime dependencies**, uses only the Go standard library, and is formatted automatically with `go/format` and import extraction.

### Approach and generated files

Go organizes generated code into clean sub-packages under the import path given by `package`:

* `token/token.go`: `token.Type` enum and token string names.
* `lexer.go`, `lexer_tables.go`: `Lexer` struct (`Init`, `Next`, `Pos`, `Line`, `Column`, `Text`, `Value`, `Copy`, plus an unexported `rewind` for lexer actions) and fixed-size DFA arrays.
* `parser.go`, `parser_tables.go`: `Parser` struct (`Init`, `Parse` or `Parse<Input>`), `SyntaxError`, state markers, named token sets (`[...]token.Type` arrays), and, when error recovery is enabled, `ErrorHandler` and `StopOnFirstError`.
* `stream.go`: `TokenStream` (when `tokenStream = true`).
* `listener.go`: `NodeType`, `NodeFlags` (if flags are used), and `Listener` callback type (when `eventBased = true`).
* `selector/selector.go`: `Selector` predicates and `OneOf` (when `genSelector = true` or `eventFields = true`).
* `ast/tree.go`, `ast/parse.go`: untyped CST `Tree`, `Node`, and `ast.Parse(...)` builder (when `eventAST = true`).
* `ast/ast.go`, `ast/factory.go`: typed AST wrapper structs, `%interface` Go interfaces, and role accessor methods (when both `eventFields = true` and `eventAST = true`).

### Semantic actions in Go

Go actions use **0-based** positional references (`$0`, `$1`) and named references (`$ID`, `$alias`). Values on the stack are stored as `interface{}` and type-asserted automatically into local variables when a symbol has a declared type:

```
language calc(go);
package = "example.com/calc"

:: lexer
WhiteSpace: /[ \t\r\n]+/ (space)

Num {int}: /[0-9]+/ { $$ = mustAtoi(l.Text()) }
'+': /\+/

:: parser
%input expr;
%left '+';

expr {int} :
    Num                        { $$ = $Num }
  | expr[l] '+' expr[r]        { $$ = $l + $r }
;
```

Available placeholders: `$0`..`$N`, `$name`, `$$` (raw LHS write), `${left()}` (typed LHS read), `${first()}`, `${last()}`, `${name.offset}`, `${name.endoffset}`, `${name.sym}`.

Go does not forward values automatically: a rule without an action leaves the left-hand side value `nil`, so assign `$$` explicitly (as in `{ $$ = $Num }` above).

### Go-specific options

{:.table .table-bordered}
| Option | Type | Default | Description |
|---|---|---|---|
| `package` | `string` | `""` | Full Go import path of the target package (e.g. `"github.com/org/pkg"`). Required for multi-package imports (`token`, `selector`, `ast`). |
| `cancellable` | `bool` | `false` | Add a `context.Context` parameter to `Parse` and check periodically for cancellation. |
| `cancellableFetch` | `bool` | `false` | Also pass `ctx` into `fetchNext` / `TokenStream.next`, including during lookaheads (requires `cancellable = true`). |
| `eventFields` | `bool` | `false` | Enforce AST field roles and generate typed AST structs (`ast/ast.go`, `ast/factory.go`) when paired with `eventAST = true`. |

**Common customization blocks**: `stateVars`, `initStateVars`, `sharedStateVars`, `onBeforeNext`, `onAfterNext`, `onBeforeLexer`, `onAfterLexer`, `streamStateVars`, `initStreamStateVars`, `onBeforeStream`, `onAfterStream`, `parserVars`, `initParserVars`, `onAfterShift`, `onAfterParser`, `onLookaheadKey`, `onAfterLookahead`, `customReportNext`, `node_id`.

---

## C++ (`cc`)

The C++ target generates C++17 code designed for high-throughput parsers and smooth migration from Bison and Flex. It uses **Abseil** (`absl::string_view`, `absl::Status`, `absl::FunctionRef`, `absl::Span`, `absl::Log`) and supports both Bison-style value-building grammars and event-based listeners.

### Approach and generated files

Files are written into a single directory with an optional `filenamePrefix` (for example, `json_`):

* `<prefix>token.h`: `enum class Token`, `tokenName`, and stream formatting.
* `<prefix>lexer.h`, `<prefix>lexer.cc`: `Lexer` class (`Next`, `Text`, `LastTokenLocation`, `LastTokenLine`, `LastTokenColumn`, `set_state`/`state`) and `Lexer::Location` (`begin`, `end` byte offsets). Omitted in `flexMode = true`.
* `<prefix>token_codes.inc`: Bison/Flex-compatible token integer codes (`YYEOF = 0`, `YYerror = 256`, `YYUNDEF = 257`, ASCII literals, then `258+`). Generated only when `flexMode = true`.
* `<prefix>parser.h`, `<prefix>parser.cc`: `Parser` class (`Parse` returning `absl::Status`), `stackEntry`, optional `NodeType`/`NodeFlags` enums, state marker predicates `IsIn<Marker>State()`, and named token sets.

Key behavioral differences in C++:

* **`noEmptyRules` defaults to `true`**: every empty alternative must include `%empty`.
* **Typed stack entries**: by default (`variantStackEntry = true`), `stackEntry::value` is a `std::variant<..., std::monostate>` covering all nonterminal value types (each type must be default-constructible). Setting `variantStackEntry = false` switches to a plain `union` where each type declaration includes a field name (e.g., `Expr {int val}`).
* **Automatic `std::optional` and `std::vector`**: optional symbols (`?`, `opt`) and lists (`+`, `*`, separated lists) synthesize `std::optional<T>` and `std::vector<T>` automatically for semantic actions.
* **Nonterminal values only**: built-in `stackEntry` value types come from nonterminals; retrieve terminal text via `lexer.Text()` or customize `fetchNext` / `stackEntry` via templates.
* **Flex integration (`flexMode = true`)**: disables Textmapper's lexer DFA generator, restricts `:: lexer` to token declarations (plus optional single printable ASCII character literals like `',': /,/`), emits `<prefix>token_codes.inc` for Flex, and generates a token translation table in `parser.cc`.

### Semantic actions in C++

C++ uses Bison-style **1-based** references (`$1`, `$2`, `$alias`) and `@` for locations (`@1`, `@alias`, `@$`). Each semantic action compiles into a dedicated `absl::Status`-returning member function with `#line` directives pointing back to the `.tm` file, and has direct access to `parseParams` fields:

```
language json(cc);

namespace = "json"
filenamePrefix = "json_"
parseParams = ["int max_depth"]
optimizeTables = true
eventBased = true

:: lexer

WhiteSpace: /[\t\r\n ]+/ (space)

'{': /\{/
'}': /\}/
'[': /\[/
']': /\]/
':': /:/
',': /,/

JSONString: /"([^"\\]|\\.)*"/
JSONNumber: /-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?/
'null':  /null/
'true':  /true/
'false': /false/

:: parser

%input JSONText;

# Every value computes its nesting depth.
JSONText {int} -> JSONText :
    JSONValue ;

JSONValue {int} -> JSONValue :
    ('null' | 'true' | 'false' | JSONString | JSONNumber)   { $$ = 0; }
  | Container
      {
        if ($1 > max_depth) {
          return absl::InvalidArgumentError(
              absl::StrFormat("nesting is too deep at offset %d", @1.begin));
        }
        $$ = $1;
      }
;

Container {int} :
    '{' (JSONMember separator ',')*[members] '}'
      { $$ = 1; for (int d : $members) if (d >= $$) $$ = d + 1; }   -> JSONObject
  | '[' (JSONValue separator ',')*[elements] ']'
      { $$ = 1; for (int d : $elements) if (d >= $$) $$ = d + 1; }  -> JSONArray
;

JSONMember {int} -> JSONMember :
    JSONString ':' JSONValue                                 { $$ = $JSONValue; } ;
```

### C++-specific options

{:.table .table-bordered}
| Option | Type | Default | Description |
|---|---|---|---|
| `namespace` | `string` | `""` | C++ namespace wrapping all generated declarations. |
| `includeGuardPrefix` | `string` | `""` | Prefix for `#ifndef` header include guards (e.g., `"MYPROJ_JSON_"`). |
| `filenamePrefix` | `string` | `""` | Prefix for generated file names (e.g., `"json_"` -> `json_parser.h`). |
| `dirIncludePrefix` | `string` | `""` | Directory prefix for `#include` paths between generated headers. |
| `abseilIncludePrefix` | `string` | `"absl"` | Include path prefix for Abseil headers. |
| `flexMode` | `bool` | `false` | Pair the generated parser with an external Flex lexer (generates `token_codes.inc`, omits `lexer.h`/`lexer.cc`). |
| `parseParams` | `[]string` | `[]` | Extra parser member fields initialized via `Parser`'s constructor (e.g. `["int a", "bool b"]`). |
| `variantStackEntry` | `bool` | `true` | Use `std::variant` for `stackEntry::value`. Set to `false` to emit a C++ `union` (types must include field names). |
| `trackReduces` | `bool` | `false` | Maintain `reduced_states` since the last shift for richer syntax error reporting. |

**Common customization blocks**: `lexerHeaderIncludes`, `lexerIncludes`, `parserHeaderIncludes`, `parserIncludes`, `tokenHeaderIncludes`, `Location`, `LocationFromOffsets`, `LexerClass`, `LocationClass`, `CreateLocationFromRHS`, `parserPublicDecls`, `parserPrivateDecls`, `stateVars`, `sharedStateVars`, `onBeforeNext`, `onAfterNext`, `fetchImpl`, `onAfterFetchNext`, `onAfterShift`, `captureParserErr`, `returnParserErr`, `node_id`.

---

## TypeScript (`ts`)

The TypeScript target generates **zero-dependency**, modular TypeScript designed for browser and Node.js tools. It follows the Go target's event-based architecture, including `TokenStream`, `Selector`, and automatic untyped AST construction (`Tree` and `Node`).

### Approach and generated files

Files are emitted into the output directory as ES modules:

* `token.ts`: `TokenType` enum.
* `lexer.ts`, `lexer_tables.ts`: `Lexer` class (`next`, `text`, `pos`, `line`, `column`, `copy`, `value`, plus a private `rewind` for lexer actions) and DFA tables.
* `common.ts`: `Symbol` and `StackEntry` types (when `eventBased = true`).
* `listener.ts`: `NodeType`, `NodeFlags`, and `Listener` callback type (when `eventBased = true`).
* `selector.ts`: `Selector` predicates for node types and `%interface` categories (when `genSelector = true`).
* `parser.ts`, `parser_tables.ts`: `Parser` class (`parse` / `parse<Input>`), `SyntaxError`, `ErrorHandler`, `StopOnFirstError`, state markers, and named token sets.
* `stream.ts`: `TokenStream` (when `tokenStream = true`).
* `tree.ts`, `builder.ts`: `Tree` and `Node` interfaces plus the event-driven tree builder (`offset`, `endOffset`, `text`, `lineColumn`, `child`, `children`, `nextAll`, etc.) when `eventAST = true`.

Key behavioral differences in TypeScript:

* **Event-based parsers**: TypeScript parsers are always event-based, so set `eventBased = true` whenever the grammar has a `:: parser` section. Parser semantic action blocks (`{ ... }` in `:: parser`) are ignored; build the tree with arrow notation, `%inject`, `eventAST = true`, and `genSelector = true` instead. Lexer actions in `:: lexer` are supported.
* **Untyped AST**: `eventAST = true` generates the untyped `Tree`/`Node` API and `Selector` queries; `eventFields` (typed wrapper classes) is Go-only.
* **Unicode handling**: the generated lexer decodes UTF-8 code points and handles BOM skipping (`skipByteOrderMark`) out of the box, with `scanBytes = true` available for byte scanning.

### Supported options for TypeScript

TypeScript has no target-exclusive options. In addition to all common lexer, parser, and optimization options (`optimizeTables`, `minimizeDFA`, `defaultReduce`, `recursiveLookaheads`, `nonBacktracking`, `scanBytes`, `caseInsensitive`, etc.), it supports:

* `eventBased`, `eventAST`, `genSelector`, `tokenStream`, `fixWhitespace`, `fileNode`, `nodePrefix`, `extraTypes`, `customImpl`.

**Common customization blocks**: `stateVars`, `initStateVars`, `sharedStateVars`, `lexerExtras`, `onAfterNext`, `onBeforeLexer`, `onAfterLexer`, `streamStateVars`, `initStreamStateVars`, `onBeforeStream`, `onAfterStream`, `additionalSelectors`, `customReportNext`, `node_id`.

---

## Rust (`rust`)

The Rust target generates **zero-dependency** Rust (pure `std`, rustfmt- and Clippy-clean) supporting both Bison-style value-building grammars and event-based listeners with `TokenStream`. It is built for zero-copy parsing: lexers and semantic values can borrow `&'a str` slices straight from the input buffer.

### Approach and generated files

Files are emitted as Rust modules with an optional `filenamePrefix`:

* `<prefix>token.rs`: `Token` enum (`as_str`, `from_i32`, `NUM_TOKENS`).
* `<prefix>lexer.rs`: `Lexer<'a>` (`new`, `init`, `next`, `location`, `text`, `line`, `column`, `rewind`, `Clone`), `Location { begin, end }`, `STATE_*` constants, and DFA tables.
* `<prefix>parser.rs`: `Parser` struct (`new`, `parse` or `parse_<input>`), `SyntaxError`, `Error` type, `StackValue<'a>` enum (when typed symbols exist), `TokenValue<'a>` trait (when typed terminals exist), state marker helpers `is_<name>_state`, and named token sets.
* `<prefix>stream.rs`: `TokenStream<'a>` (when `tokenStream = true`).
* `<prefix>listener.rs`: `NodeType`, `NodeFlags` (with `contains` and `|`), and the `Listener` trait (when `eventBased = true`).

Key design features in Rust:

* **Zero-copy lifetimes (`'a`)**: when a grammar has typed symbols (or `parseParams` referencing `'a`), `Parser<'a, ...>` ties semantic values to the input slice's lifetime `'a`, so AST nodes can hold `&'a str` without copying. Other lifetimes in `parseParams` are automatically hoisted onto `Parser`.
* **Strongly typed `StackValue` & `TokenValue<'a>`**: Textmapper generates a closed `StackValue` enum with one variant per distinct value type. Typed terminals convert their matched `&'a str` via `TokenValue<'a>::from_token`, with built-in impls for `&'a str` and `String`; implement `TokenValue<'a>` for custom types like `f64`.
* **Ownership in actions**: end-of-rule actions move referenced RHS values out of the stack into local variables (`Option<T>` for optional references, `Vec<T>` for lists), while mid-rule actions receive immutable references (`&T`) so values remain available for the final action. Because the left-hand side starts out as `Default::default()`, nonterminal value types must implement `Default`.
* **Ergonomic errors (`?`)**: parse methods and semantic actions return `Result<T, Error>`, so actions can use `?` directly. Override the `parseError` template block to use a custom error type (which must implement `From<SyntaxError>`).
* **Closure-friendly `Listener` trait**: `Listener` has a blanket implementation for any `FnMut(NodeType, [NodeFlags,] Location)` closure, or you can implement the trait on a struct to also handle `syntax_error(&mut self, err: &SyntaxError) -> bool`.
* **Buffer reuse**: `Parser` owns its internal stacks and reuses their allocations across repeated `parse(...)` calls.
* **Current limitations**: `eventAST`, `eventFields`, `genSelector`, and `recursiveLookaheads` are not yet supported in the Rust templates.

### Semantic actions in Rust

Rust uses Bison-style **1-based** references (`$1`, `$alias`, `$$`) and `@` for `Location` (`@1`, `@alias`, `@$`). Parse parameters are accessed via `self`:

{% raw %}
```
language calc(rust);

eventBased = true
tokenStream = true

:: lexer

WhiteSpace: /[ \t\r\n]+/ (space)

Number {f64}:   /[0-9]+(\.[0-9]+)?/
Name {&'a str}: /[a-zA-Z_][a-zA-Z_0-9]*/

'+': /\+/
'-': /-/
'(': /\(/
')': /\)/
',': /,/
';': /;/

UMINUS:

error:

:: parser

%input Program, Expr, Stmt no-eoi;

%left '+' '-';
%nonassoc UMINUS;

Program {Vec<Stmt<'a>>} -> Program :
    Stmt* ;

Stmt {Stmt<'a>} -> Stmt :
    Expr ';'                                { $$ = Stmt::Expr($Expr); }
  | error ';'                               { $$ = Stmt::Error(@error); }
;

Expr {Expr<'a>} -> Expr :
    Expr '+' Expr                           { $$ = Expr::binary('+', $1, $3); }
  | Expr '-' Expr                           { $$ = Expr::binary('-', $1, $3); }
  | '-' Expr %prec UMINUS                   { $$ = Expr::Neg(Box::new($2)); }
  | Number                                  { $$ = Expr::Number($Number); }
  | Name                                    { $$ = Expr::Var($Name); }
  | Name '(' (Expr separator ',')*[args] ')'
                                            { $$ = Expr::Call($Name, $args); }
;

%%

{{define "parserUses"}}
use super::lexer::Location;
use super::listener::*;
use super::stream::TokenStream;
use super::token::{NUM_TOKENS, Token};
use crate::{Expr, Stmt};
{{end}}
```
{% endraw %}

`Expr` and `Stmt` are ordinary Rust types defined in the surrounding crate; see [`testing/rust/calc`](https://github.com/inspirer/textmapper/tree/main/testing/rust/calc) for the complete program.

### Rust-specific options

{:.table .table-bordered}
| Option | Type | Default | Description |
|---|---|---|---|
| `filenamePrefix` | `string` | `""` | Prefix for generated `.rs` filenames and internal module references (e.g. `"json_"`). |
| `parseParams` | `[]string` | `[]` | Extra fields on `Parser` passed to `Parser::new(...)`, using Rust `name: Type` syntax (e.g. `["opts: &'o Options", "out: &'w mut Vec<Warn>"]`). |
| `trackReduces` | `bool` | `false` | Populate `parser.reduced_states` with states reduced since the last shift. |

Rust also supports `tokenStream`, `fixWhitespace`, `eventBased`, `fileNode`, `nodePrefix`, `extraTypes`, `customImpl`, and all common lexer/parser/optimization options (`optimizeTables`, `minimizeDFA`, `defaultReduce`, `scanBytes`, `caseInsensitive`, `nonBacktracking`, `noEmptyRules`, `maxLookahead`, etc.).

**Common customization blocks**: `lexerUses`, `parserUses`, `streamUses`, `parseError`, `LexerType`, `Location`, `createLocationFromRHS`, `tokenValueTrait`, `Listener`, `stateVars`, `initStateVars`, `onAfterNext`, `streamStateVars`, `initStreamStateVars`, `streamMethods`, `parserVars`, `initParserVars`, `parserMethods`, `fetchImpl`, `onAfterFetchNext`, `onAfterShift`, `returnParserErr`, `customReportNext`, `node_id`.

---

# Command-line interface

```
textmapper generate [flags] [grammars...]   # compile grammars (default: *.tm in cwd)
  -o dir         output directory
  -i dirs        comma-separated template override directories
  -x             do not use built-in templates
  -diff          print diff against files on disk instead of writing
  -verbose       verbose explanations of grammar conflicts
  -cpuprofile f  write a CPU profile

textmapper debug [flags] [grammars...]      # inspect grammar without generating code
  -stats         print lexer and parser table size/optimization statistics
  -tables        dump all parser states and actions in human-readable form
  -conflicts     dump all conflicts (including expected ones)

textmapper ls                               # start the LSP language server (stdin/stdout)
textmapper version                          # print version
```
