#!/bin/sh
# compare-split.sh compares what cgrc and the port make of the C of a program to build it: the C with #line
# directives, the build settings, and the parts of a build in parts. For every .cgr file in the repository taken as the
# main file of a program (or the files given), gocgen writes the C, and gosplit (Go) and csplit (cgr) read it. It
# prints the programs whose results differ and the totals; cgrc, go and cmp must be in PATH. With CSPLIT, GOSPLIT and
# GOCGEN set, the programs are taken from there instead of built.
set -e
dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$dir/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
csplit=${CSPLIT:-$tmp/csplit}
gosplit=${GOSPLIT:-$tmp/gosplit}
gocgen=${GOCGEN:-$tmp/gocgen}
[ -n "$CSPLIT" ] || (cd "$dir" && cgrc -o "$csplit" csplit.cgr)
[ -n "$GOSPLIT" ] || (cd "$root" && go build -o "$gosplit" ./selfhost/gosplit)
[ -n "$GOCGEN" ] || (cd "$root" && go build -o "$gocgen" ./selfhost/gocgen)
cd "$root"
if [ $# -eq 0 ]; then
	set -- $(git ls-files '*.cgr')
fi
n=0
same=0
for f in "$@"; do
	n=$((n + 1))
	"$gocgen" "$f" >"$tmp/raw.c" 2>&1 || true
	"$gosplit" "$tmp/raw.c" >"$tmp/go.out" 2>&1 || true
	"$csplit" "$tmp/raw.c" >"$tmp/cgr.out" 2>&1 || true
	if cmp -s "$tmp/go.out" "$tmp/cgr.out"; then
		same=$((same + 1))
	else
		echo "differs: $f"
	fi
done
echo "$n files: $same the same, $((n - same)) different"
