#!/bin/sh

# C++
go run ../cmd/textmapper generate -o cpp/json/ cpp/json/json.tm
go run ../cmd/textmapper generate -o cpp/json_flex/ cpp/json_flex/json.tm
clang-format -i --style=google cpp/json/json_lexer* cpp/json/json_parser* cpp/markup/markup* cpp/json_flex/json_lexer*
buildifier cpp/json/BUILD cpp/json_flex/BUILD cpp/markup/BUILD ./BUILD

# TypeScript
go run ../cmd/textmapper generate -o ts/json/ ts/json/json.tm
go run ../cmd/textmapper generate -o ts/stream/ ts/stream/stream.tm
buildifier ts/BUILD ts/json/BUILD ts/markup/BUILD ts/stream/BUILD

# Rust
go run ../cmd/textmapper generate -o rust/json/src/ rust/json/json.tm
go run ../cmd/textmapper generate -o rust/calc/src/ rust/calc/calc.tm
go run ../cmd/textmapper generate -o rust/rust/src/ rust/rust/rust.tm
go run ./rust/rust/gentests
