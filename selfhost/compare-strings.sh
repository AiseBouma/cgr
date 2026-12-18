#!/bin/sh
# compare-strings.sh compares the warnings about translations and the tables of -strings of the cgrc written in cgr
# with those of cgrc: -check, -translations and -strings for several languages, on the programs with translation tables
# (testdata/translations, examples/i18n, the login example of the Designer) and the programs given. cgrc must be in
# PATH; SCGRC names a cgrc built from cgrc.cgr (otherwise it is built).
set -e
dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$dir/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [ -z "$SCGRC" ]; then
	(cd "$dir" && cgrc -o "$tmp/scgrc" cgrc.cgr)
	SCGRC="$tmp/scgrc"
fi
n=0
same=0
# check <program> <flags>
check() {
	p=$1
	shift
	n=$((n + 1))
	(cd "$(dirname "$p")" && cgrc "$@" "$(basename "$p")" >"$tmp/go.out" 2>&1; echo "exit $?" >>"$tmp/go.out") || true
	(cd "$(dirname "$p")" && "$SCGRC" "$@" "$(basename "$p")" >"$tmp/cgr.out" 2>&1; echo "exit $?" >>"$tmp/cgr.out") || true
	if cmp -s "$tmp/go.out" "$tmp/cgr.out"; then
		same=$((same + 1))
	else
		echo "differs: cgrc $* $p"
		diff "$tmp/go.out" "$tmp/cgr.out" | head -20
	fi
}
for p in "$dir/testdata/translations/main.cgr" "$root/examples/i18n/main.cgr" "$root/designer/examples/login/main.cgr" "$@"; do
	check "$p" -check
	check "$p" -translations -S -o "$tmp/p.c"
	for lang in nl de en fr; do
		check "$p" -strings "$lang"
	done
done
echo "$n runs: $same the same, $((n - same)) different"
[ "$same" -eq "$n" ]
