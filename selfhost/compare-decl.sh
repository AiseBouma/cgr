#!/bin/sh
# compare-decl.sh builds decldump (the loader and the declaring phases of the checker in cgr) and godecl (those of
# cgrc) and compares what they declare, and the errors, for every .cgr file in the repository taken as the main file
# of a program, or for the files given. It prints the files that differ and a count; cgrc and go must be in PATH.
set -e
dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$dir/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
(cd "$dir" && cgrc -o "$tmp/decldump" decldump.cgr)
(cd "$root" && go build -o "$tmp/godecl" ./selfhost/godecl)
cd "$root"
if [ $# -eq 0 ]; then
	set -- $(git ls-files '*.cgr')
fi
n=0
differ=0
for f in "$@"; do
	n=$((n + 1))
	"$tmp/godecl" "$f" >"$tmp/go.out" 2>&1 || true
	"$tmp/decldump" "$f" "$root/internal/std" >"$tmp/cgr.out" 2>&1 || true
	if ! cmp -s "$tmp/go.out" "$tmp/cgr.out"; then
		differ=$((differ + 1))
		echo "differs: $f"
	fi
done
echo "$n files: $((n - differ)) the same, $differ different"
