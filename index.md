---
layout: default
title: Textmapper &middot; Home
kind: home
---

### What is Textmapper?

Textmapper is a lexer and LALR parser generator built for real-world programming languages. Feed it a single declarative `.tm` grammar and it generates a Unicode-aware DFA lexer, a table-driven bottom-up parser, and optional AST infrastructure.

Textmapper generates code for **Go**, **C++**, **TypeScript**, and **Rust**. Go, TypeScript, and Rust outputs have zero runtime dependencies; C++ targets C++17 with Abseil (and optionally pairs with Flex).

### Why Textmapper?

Bottom-up parsing handles left recursion, large expression grammars, and subtle syntactic ambiguities cleanly. People often reach for top-down tools anyway because classic LALR generators leave too much manual plumbing behind. Textmapper fills that gap:

* **Declarative grammars**: EBNF extensions (`?`, `+`, `*`, separators), parameterized grammar templates (`%flag`, `%lookahead flag`), computed token sets (`set(...)`), and `extend` rules keep grammars concise and readable.
* **Practical disambiguation**: per-rule `%shift`/`%reduce` markers, operator precedence, `.greedy` state markers, optional IELR(1) (`ielr = true`), and parser-powered lookaheads (`(?= ...)`) handle constructs that plain LALR(1) cannot, with compile-time conflict reporting.
* **Built-in error recovery**: `error` productions and `.recoveryScope` markers produce clean partial trees on broken input, which is essential for IDEs and linters.
* **Clean AST generation**: annotate rules with arrow notation (`->`) and `%inject` to stream post-order AST events without embedding target-language code, or write Bison-style semantic actions when you want full control.
* **Fast, compact output**: displacement table compression (`optimizeTables`), LR state minimization (`minimizeDFA`), and lexer accelerators that skip over runs of characters keep tables small and throughput high.

### Proven on real languages

The [Textmapper repository](https://github.com/inspirer/textmapper) ships with full, continuously tested grammars, including **JavaScript & TypeScript** (ES2026, TypeScript 5.x, JSX/TSX), **Rust** (trees that compare node by node with `rust-analyzer`), **JSON**, and **Textmapper itself**.

### Tooling

Textmapper ships as a single command-line binary (`textmapper`) with code generation (`generate`), grammar/table inspection (`debug`), and a built-in Language Server (`ls`). The official **Visual Studio Code extension** hooks directly into the language server for syntax highlighting, live diagnostics (including grammar conflicts), and go-to-definition.

### License

Textmapper is distributed under the [MIT License](https://github.com/inspirer/textmapper/blob/main/LICENSE).
