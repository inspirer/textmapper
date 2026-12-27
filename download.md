---
layout: default
title: Textmapper &middot; Download
kind: download
---

# Download & Install

## Installing the CLI

With the [Go toolchain](https://go.dev/doc/install) installed, build and install the latest version directly from `main`:

```sh
go install github.com/inspirer/textmapper/cmd/textmapper@main
```

Verify the installation:

```sh
textmapper version
textmapper help
```

## VS Code Extension

Install the official VS Code extension for syntax highlighting, continuous diagnostics (including LALR conflict reporting), and go-to-definition via the built-in language server (`textmapper ls`):

```sh
code --install-extension inspirer.textmapper-support
```

You can also search for **Textmapper** in the VS Code Marketplace. Once installed, point `Textmapper: Path` to your installed binary in `settings.json`:

```json
{
    "textmapper.path": "/path/to/go/bin/textmapper"
}
```

## Building from Source

Clone the repository, run the Go test suite, and install the binary:

```sh
git clone https://github.com/inspirer/textmapper.git
cd textmapper
go test ./...
go install ./cmd/textmapper
```

Regenerate the built-in Go parsers in `parsers/` (JavaScript/TypeScript, Rust, JSON, Textmapper, and the test grammars). The script reinstalls `textmapper`, formats the output with `goimports` (install it with `go install golang.org/x/tools/cmd/goimports@latest`), and reruns the Go test suite:

```sh
./regen.sh
```

## Multi-Language Examples & Tests

The `testing/` directory contains example grammars and test suites for **C++**, **TypeScript**, and **Rust**.

Regenerate all multi-language test grammars. The script also formats the generated C++ code and Bazel files, so it expects `clang-format` and `buildifier` on your `PATH`:

```sh
cd testing
./gen.sh
```

Run C++ and TypeScript tests with Bazel:

```sh
cd testing
bazel test //...
```

Run TypeScript tests directly with pnpm/Jest:

```sh
cd testing/ts
pnpm install
pnpm test
```

Run Rust tests with Cargo:

```sh
cd testing/rust
cargo test
```
