#!/bin/sh
# compare-doc.sh compares cgrc doc and cgrc bindings of the cgrc in cgr (scgrc) with those of cgrc: standard output,
# standard error and the exit code of many queries (every module of the standard library and every declaration in
# it, modules and files of the repository, flags, mistakes), and the bindings of every program that uses w.bindAll.
#
#	CGRC=cgrc SCGRC=scgrc ./compare-doc.sh
set -u
CGRC=${CGRC:-cgrc}
SCGRC=${SCGRC:-scgrc}
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
same=0
diff=0

# one dir args...: runs cgrc and scgrc in dir and compares what they write.
one() {
	dir=$1
	shift
	(cd "$dir" && "$CGRC" "$@" >"$tmp/go.out" 2>"$tmp/go.err"; echo "exit $?" >>"$tmp/go.err")
	(cd "$dir" && "$SCGRC" "$@" >"$tmp/cgr.out" 2>"$tmp/cgr.err"; echo "exit $?" >>"$tmp/cgr.err")
	if cmp -s "$tmp/go.out" "$tmp/cgr.out" && cmp -s "$tmp/go.err" "$tmp/cgr.err"; then
		same=$((same + 1))
	else
		diff=$((diff + 1))
		echo "DIFFERENT: (cd $dir && cgrc $*)"
		if [ $diff -le 5 ]; then
			diff "$tmp/go.out" "$tmp/cgr.out" | head -10
			diff "$tmp/go.err" "$tmp/cgr.err" | head -10
		fi
	fi
}

# The standard library: the list, every module (also -all, -u, -src), and every declaration in it.
one "$root" doc
one "$root" doc -json
one "$root" doc builtin
for m in $(cd "$root/internal/std/lib" && find . -name '*.cgr' | sed 's|^\./||; s|\.cgr$||' | sort); do
	one "$root" doc "$m"
	one "$root" doc -all "$m"
	one "$root" doc -all -u "$m"
	one "$root" doc -src "$m"
	one "$root" doc -raw "$m"
	one "$root" doc -json "$m"
	"$CGRC" doc -json "$m" | python3 -c '
import json, sys
for m in json.load(sys.stdin).values():
    for e in m["entries"] or []:
        print(e["recv"] + "." + e["name"] if e.get("recv") else e["name"])
' | sort -u >"$tmp/names"
	while read -r n; do
		one "$root" doc "$m.$n"
		one "$root" doc -src "$m" "$n"
	done <"$tmp/names"
done

# Names without a module, case, private, mistakes and suggestions.
for q in split Split readLine Conn.readLine len Value sort sortWith printf sscanf encode decode file \
	strings.Split strings.splt strings.nosuch os.File.nosuch json.Value.get net.conn.readline nosuch no.such.thing \
	strings.split.more testing.T.errorf testing.T fmt.sprintf embed.dir; do
	one "$root" doc "$q"
	one "$root" doc -u "$q"
	one "$root" doc -src "$q"
done
one "$root" doc -raw nosuch
one "$root" doc -raw std/strings.cgr
one "$root" doc -raw
one "$root" doc -json nosuch
one "$root" doc a b c
one "$root" doc -h
one "$root" doc -nosuchflag

# Modules and files of the repository: files, folder modules, a file and a name, the .cgr files of a directory.
for f in $(cd "$root" && ls examples/*.cgr designer/*.cgr selfhost/*.cgr selfhost/check/*.cgr | head -400); do
	one "$root" doc "$f"
	one "$root" doc -all -u "$f"
	one "$root" doc -src "$f"
done
for d in selfhost/check selfhost/codegen selfhost/lsp designer/codegen designer/project; do
	one "$root" doc "$d"
	one "$root" doc -all "$d"
	one "$root" doc -src "$d"
	one "$root" doc -json "$d"
done
for q in check.checkInfo check.Checker.try lsp.serve codegen.splitC; do
	one "$root/selfhost" doc "$q"
	one "$root/selfhost" doc -u "$q"
done
for q in main load.load doc.read Doc.main nosuch read similar; do
	one "$root/selfhost" doc "$q"
	one "$root/selfhost" doc -u "$q"
	one "$root/selfhost" doc cgrc.cgr "$q"
	one "$root/selfhost" doc -u tools.cgr "$q"
done

# cgrc bindings: every program that binds a struct with w.bindAll, as JavaScript and as TypeScript.
for f in $(cd "$root" && grep -rl --include='*.cgr' 'bindAll' examples designer tests cmd 2>/dev/null | grep -v _test.cgr | sort); do
	one "$root" bindings -o - "$f"
	one "$root" bindings -ts -o - "$f"
done
one "$root" bindings -o - examples/arrays.cgr
one "$root" bindings
one "$root" bindings -h
# (Not compared: a program that does not exist. The message is that of the loader, which words it as cgr's os does.)

echo "doc and bindings: $same the same, $diff different"
[ $diff -eq 0 ]
