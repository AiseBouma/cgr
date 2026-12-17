#!/bin/sh
# compare.sh builds cgrfmt and compares its output (and exit status) with that of cgrc fmt on every .cgr file in the
# repository. It prints the files that differ and a count; cgrc must be in PATH.
set -e
dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$dir/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
(cd "$dir" && cgrc -o "$tmp/cgrfmt" main.cgr)
cd "$root"
n=0
same=0
differ=0
for f in $(git ls-files '*.cgr'); do
	n=$((n + 1))
	set +e
	cgrc fmt "$f" >"$tmp/go.out" 2>"$tmp/go.err"
	g=$?
	"$tmp/cgrfmt" "$f" >"$tmp/cgr.out" 2>"$tmp/cgr.err"
	c=$?
	set -e
	if [ $g -eq $c ] && cmp -s "$tmp/go.out" "$tmp/cgr.out" && cmp -s "$tmp/go.err" "$tmp/cgr.err"; then
		same=$((same + 1))
	else
		differ=$((differ + 1))
		echo "differs: $f (cgrc fmt: $(head -c 200 "$tmp/go.err"))"
	fi
done
echo "$n files: $same the same, $differ different"
