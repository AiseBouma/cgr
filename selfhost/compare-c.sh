#!/bin/sh
# compare-c.sh builds cgen (the code generator in cgr, after the checker in cgr) and gocgen (that of cgrc) and compares
# the C they write per function and per section (see cmpc.py), for every .cgr file in the repository taken as the main
# file of a program, or for the files given. Functions with a construct that the port does not have yet are skipped.
# It prints what differs and the totals; cgrc, go and python3 must be in PATH. With CGEN and GOCGEN set, the programs
# are taken from there instead of built.
set -e
dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$dir/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cgen=${CGEN:-$tmp/cgen}
gocgen=${GOCGEN:-$tmp/gocgen}
[ -n "$CGEN" ] || (cd "$dir" && cgrc -o "$cgen" cgen.cgr)
[ -n "$GOCGEN" ] || (cd "$root" && go build -o "$gocgen" ./selfhost/gocgen)
cd "$root"
if [ $# -eq 0 ]; then
	set -- $(git ls-files '*.cgr')
fi
for f in "$@"; do
	"$gocgen" "$f" >"$tmp/go.c" 2>&1 || true
	"$cgen" "$f" "$root/internal/std" >"$tmp/cgr.c" 2>&1 || true
	python3 "$dir/cmpc.py" "$tmp/go.c" "$tmp/cgr.c" "$f"
done >"$tmp/report"
grep -v '^COUNT' "$tmp/report" || true
grep '^COUNT' "$tmp/report" | python3 -c '
import collections, sys
n = same = differ = skipped = 0
reasons = collections.Counter()
for line in sys.stdin:
    parts = line.rstrip("\n").split(" ", 4)
    n += 1
    same += int(parts[1]); differ += int(parts[2]); skipped += int(parts[3])
    for r in filter(None, parts[4].split("|") if len(parts) > 4 else []):
        k, v = r.rsplit("=", 1)
        reasons[k] += int(v)
print(f"{n} files: {same} functions and sections the same, {differ} different, {skipped} skipped (unsupported)")
for r, c in reasons.most_common():
    print(f"  {c:6d} {r}")
'
