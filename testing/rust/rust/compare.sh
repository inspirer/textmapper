#!/bin/sh
# Compares the syntax trees that the Go parser (parsers/rust) and the Rust parser generated from
# rust.tm build for lists of Rust files. Each list has lines of the form "EDITION PATH". Prints
# the files whose dumps differ; diff the outputs of the two dump programs on them for details.
#
#   testing/rust/rust/compare.sh LIST...

set -e
root=$(cd "$(dirname "$0")/../../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

(cd "$root" && go build -o "$tmp/godump" ./testing/rust/rust/dump)
(cd "$root/testing/rust" && cargo build --release --quiet -p rust --bin dump)
rsdump="$root/testing/rust/target/release/dump"

status=0
for list in "$@"; do
	"$tmp/godump" --hash --list "$list" >"$tmp/go.txt"
	"$rsdump" --hash --list "$list" >"$tmp/rust.txt"
	if cmp -s "$tmp/go.txt" "$tmp/rust.txt"; then
		echo "$list: $(wc -l <"$tmp/go.txt" | tr -d ' ') files, identical trees"
	else
		echo "$list: different trees for"
		diff "$tmp/go.txt" "$tmp/rust.txt" | sed -n 's/^> [0-9a-f]* //p' | head -20
		status=1
	fi
done
exit $status
