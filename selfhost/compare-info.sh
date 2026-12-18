#!/bin/sh
# compare-info.sh builds infodump (the checker in cgr with the information for an editor) and goinfo (that of cgrc)
# and compares the names they record, and the errors, for every .cgr file in the repository, or for the files given.
# A file with a function main is checked as a program, another one as a module on its own (as the language server
# does). It prints the files that differ and a count; cgrc and go must be in PATH. INFODUMP and GOINFO may name
# binaries built already.
set -e
dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$dir/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
infodump=${INFODUMP:-$tmp/infodump}
goinfo=${GOINFO:-$tmp/goinfo}
[ -n "$INFODUMP" ] || (cd "$dir" && cgrc -o "$infodump" infodump.cgr)
[ -n "$GOINFO" ] || (cd "$root" && go build -o "$goinfo" ./selfhost/goinfo)
cd "$root"
if [ $# -eq 0 ]; then
	set -- $(git ls-files '*.cgr')
fi
n=0
differ=0
for f in "$@"; do
	n=$((n + 1))
	lib=-lib
	if grep -q '^func[[:space:]][[:space:]]*main[[:space:]]*(' "$f"; then
		lib=
	fi
	"$goinfo" $lib "$f" >"$tmp/go.out" 2>&1 || true
	"$infodump" $lib "$f" "$root/internal/std" >"$tmp/cgr.out" 2>&1 || true
	if ! cmp -s "$tmp/go.out" "$tmp/cgr.out"; then
		differ=$((differ + 1))
		echo "differs: $f"
		if [ -n "$KEEP" ]; then
			mkdir -p "$KEEP"
			k=$(echo "$f" | tr / _)
			cp "$tmp/go.out" "$KEEP/$k.go"
			cp "$tmp/cgr.out" "$KEEP/$k.cgr"
		fi
	fi
done
echo "$n files: $((n - differ)) the same, $differ different"
