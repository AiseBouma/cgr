#!/bin/sh
# compare-test.sh compares cgrc test of the cgrc written in cgr with that of cgrc: on the test files of testdata/cgrtest
# (tests that pass, fail, panic, exit, are skipped or time out; a main program, a module, a folder module, a test file on
# its own; wrong tests, compile errors, no tests), with several flags, and on the directories given as arguments (such
# as ../tests/lang). The times are left out. cgrc must be in PATH; SCGRC names a cgrc built from cgrc.cgr (otherwise it
# is built).
set -e
dir=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [ -z "$SCGRC" ]; then
	(cd "$dir" && cgrc -o "$tmp/scgrc" cgrc.cgr)
	SCGRC="$tmp/scgrc"
fi
n=0
same=0
# check <directory> <arguments of cgrc test>
check() {
	d=$1
	shift
	n=$((n + 1))
	(cd "$d" && cgrc test "$@" >"$tmp/go.out" 2>&1; echo "exit $?" >>"$tmp/go.out") || true
	(cd "$d" && "$SCGRC" test "$@" >"$tmp/cgr.out" 2>&1; echo "exit $?" >>"$tmp/cgr.out") || true
	for f in "$tmp/go.out" "$tmp/cgr.out"; do
		sed -i -E 's/[0-9]+\.[0-9]+s/<t>s/g; s|/tmp/cgrtest[^/ ]*/|<tmp>/|g' "$f"
	done
	if cmp -s "$tmp/go.out" "$tmp/cgr.out"; then
		same=$((same + 1))
	else
		echo "differs: cgrc test $* (in $d)"
		diff "$tmp/go.out" "$tmp/cgr.out" | head -20
	fi
}
t="$dir/testdata/cgrtest"
check "$t" -timeout 2s
check "$t" -v -timeout 2s .
check "$t" -timeout 1500ms ./...
check "$t" -run 'Add|Skip' calc_test.cgr
check "$t" -v -run Lone lone_test.cgr
check "$t" -run Nothing calc_test.cgr shapes
check "$t" -v shapes/shapes_test.cgr sub/...
check "$t" main.cgr
check "$t" nothing/
check "$t/sub" .
for d in "$@"; do
	check "$d" .
done
echo "$n runs: $same the same, $((n - same)) different"
[ "$same" -eq "$n" ]
