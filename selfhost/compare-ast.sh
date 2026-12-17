#!/bin/sh
# compare-ast.sh builds astdump (the parser in cgr) and godump (the parser of cgrc) and compares the syntax trees and
# errors they give for every .cgr file in the repository, or for the files given. It prints the files that differ and
# a count; cgrc and go must be in PATH.
set -e
dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$dir/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
(cd "$dir" && cgrc -o "$tmp/astdump" astdump.cgr)
(cd "$root" && go build -o "$tmp/godump" ./selfhost/godump)
cd "$root"
if [ $# -eq 0 ]; then
	set -- $(git ls-files '*.cgr')
fi
n=0
differ=0
for f in "$@"; do
	n=$((n + 1))
	"$tmp/godump" "$f" >"$tmp/go.out" 2>&1 || true
	"$tmp/astdump" "$f" >"$tmp/cgr.out" 2>&1 || true
	if ! cmp -s "$tmp/go.out" "$tmp/cgr.out"; then
		differ=$((differ + 1))
		echo "differs: $f"
	fi
done
echo "$n files: $((n - differ)) the same, $differ different"
