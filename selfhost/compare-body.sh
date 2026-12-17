#!/bin/sh
# compare-body.sh builds bodydump (the checker in cgr, up to the bodies of functions) and gobody (that of cgrc) and
# compares their traces (the type of every expression, and the errors) per function and constant, for every .cgr file
# in the repository taken as the main file of a program, or for the files given. Functions with a construct that the
# port does not have yet are skipped (see cmptrace.py). It prints what differs and the totals; cgrc, go and python3
# must be in PATH.
set -e
dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$dir/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
(cd "$dir" && cgrc -o "$tmp/bodydump" bodydump.cgr)
(cd "$root" && go build -o "$tmp/gobody" ./selfhost/gobody)
cd "$root"
if [ $# -eq 0 ]; then
	set -- $(git ls-files '*.cgr')
fi
for f in "$@"; do
	"$tmp/gobody" "$f" >"$tmp/go.out" 2>&1 || true
	"$tmp/bodydump" "$f" "$root/internal/std" >"$tmp/cgr.out" 2>&1 || true
	python3 "$dir/cmptrace.py" "$tmp/go.out" "$tmp/cgr.out" "$f"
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
print(f"{n} files: {same} functions and constants the same, {differ} different, {skipped} skipped (unsupported)")
for r, c in reasons.most_common():
    print(f"  {c:6d} {r}")
'
