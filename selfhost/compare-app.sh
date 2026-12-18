#!/bin/sh
# compare-app.sh compares cgrc fmt and cgrc app of the cgrc in cgr (scgrc) with those of cgrc.
#
#	CGRC=cgrc SCGRC=scgrc ./compare-app.sh [-dev | -dev-only]
#
# cgrc fmt: every .cgr file and directory of the repository (formatted, -l, -d), standard input, -w on a copy of the
# examples, a file with a syntax error and a missing one. cgrc app: new (both templates, -title, wrong names, a
# directory that exists), the projects it makes (every file; the icon by its pixels), build (for Linux and, with a
# MinGW-w64 cross compiler, for Windows: the files in build/ and the resources of the program), doctor, and the usage.
# With -dev also cgrc app dev on a display (Xvfb): the first build, a change in a .cgr file (a new build and a restart),
# a change in frontend/ (a new version for the page), an error and its fix, and that the app stops with the command.
set -u
mode=${1:-}
CGRC=${CGRC:-cgrc}
SCGRC=${SCGRC:-scgrc}
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
same=0
diff=0

# result name ok: counts a comparison.
result() {
	if [ "$2" = ok ]; then
		same=$((same + 1))
	else
		diff=$((diff + 1))
		echo "DIFFERENT: $1"
	fi
}

# one dir args...: runs cgrc and scgrc in dir (with the standard input of $tmp/in, if there is one) and compares what
# they write and their exit codes. $tmp/go and $tmp/cgr hold standard output afterwards.
one() {
	dir=$1
	shift
	[ -f "$tmp/in" ] || : >"$tmp/in"
	(cd "$dir" && "$CGRC" "$@" <"$tmp/in" >"$tmp/go" 2>"$tmp/go.err"; echo "exit $?" >>"$tmp/go.err")
	(cd "$dir" && "$SCGRC" "$@" <"$tmp/in" >"$tmp/cgr" 2>"$tmp/cgr.err"; echo "exit $?" >>"$tmp/cgr.err")
	sed -i 's|/cgrc-parts[0-9]*/|/cgrc-parts/|g' "$tmp/go.err" "$tmp/cgr.err" # (temporary folders)
	if cmp -s "$tmp/go" "$tmp/cgr" && cmp -s "$tmp/go.err" "$tmp/cgr.err"; then
		result "$*" ok
	else
		result "(cd $dir && cgrc $*)" no
		if [ $diff -le 5 ]; then
			diff "$tmp/go" "$tmp/cgr" | head -10
			diff "$tmp/go.err" "$tmp/cgr.err" | head -10
		fi
	fi
}

# ---------- cgrc fmt ----------

if [ "$mode" != -dev-only ]; then

for f in $(cd "$root" && git ls-files '*.cgr' | grep -v '^tests/lang/testdata/fuzz'); do
	one "$root" fmt "$f"
	one "$root" fmt -l "$f"
	one "$root" fmt -d "$f"
	cp "$root/$f" "$tmp/in"
	one "$root" fmt
	rm "$tmp/in"
done
for d in examples designer tests selfhost internal/std/lib .; do
	one "$root" fmt -l "$d"
done
mkdir "$tmp/w1" "$tmp/w2"
cp -r "$root/examples" "$tmp/w1/"
cp -r "$root/examples" "$tmp/w2/"
printf 'func main( ) {\n  println( "x" )\n}\n' >"$tmp/w1/examples/unformatted.cgr"
cp "$tmp/w1/examples/unformatted.cgr" "$tmp/w2/examples/unformatted.cgr"
printf 'func main( {\n' >"$tmp/w1/examples/broken.cgr"
cp "$tmp/w1/examples/broken.cgr" "$tmp/w2/examples/broken.cgr"
(cd "$tmp/w1" && "$CGRC" fmt -l -w examples >"$tmp/go" 2>"$tmp/go.err"; echo "exit $?" >>"$tmp/go.err")
(cd "$tmp/w2" && "$SCGRC" fmt -l -w examples >"$tmp/cgr" 2>"$tmp/cgr.err"; echo "exit $?" >>"$tmp/cgr.err")
if cmp -s "$tmp/go" "$tmp/cgr" && cmp -s "$tmp/go.err" "$tmp/cgr.err" && diff -r "$tmp/w1" "$tmp/w2" >/dev/null; then
	result "fmt -l -w" ok
else
	result "fmt -l -w" no
fi
one "$tmp/w1" fmt examples/broken.cgr
one "$tmp/w1" fmt -l examples
one "$tmp/w1" fmt -h
one "$tmp/w1" fmt -x

fi

# ---------- cgrc app ----------

# The icons of two projects: the same pixels?
samePixels() {
	python3 -c '
import sys
from PIL import Image
a, b = (Image.open(p).convert("RGBA") for p in sys.argv[1:3])
sys.exit(0 if a.size == b.size and a.tobytes() == b.tobytes() else 1)
' "$1" "$2"
}

# sameProject a b: the same files (appicon.png by its pixels)?
sameProject() {
	(cd "$1" && find . -type f ! -name appicon.png | sort) >"$tmp/files.a"
	(cd "$2" && find . -type f ! -name appicon.png | sort) >"$tmp/files.b"
	cmp -s "$tmp/files.a" "$tmp/files.b" || return 1
	while read -r f; do
		cmp -s "$1/$f" "$2/$f" || { echo "  $f differs"; return 1; }
	done <"$tmp/files.a"
	[ ! -f "$1/appicon.png" ] || samePixels "$1/appicon.png" "$2/appicon.png"
}

mkdir -p "$tmp/a" "$tmp/b"
for args in "hello" "-title Hello_World my-app" "-template vite viteapp" "-template plain -title T plain_2" "x"; do
	set -- $args
	(cd "$tmp/a" && "$CGRC" app new "$@" >"$tmp/go.out" 2>&1; echo "exit $?" >>"$tmp/go.out")
	(cd "$tmp/b" && "$SCGRC" app new "$@" >"$tmp/cgr.out" 2>&1; echo "exit $?" >>"$tmp/cgr.out")
	eval last=\${$#}
	if cmp -s "$tmp/go.out" "$tmp/cgr.out" && sameProject "$tmp/a/$last" "$tmp/b/$last"; then
		result "app new $args" ok
	else
		result "app new $args" no
		diff "$tmp/go.out" "$tmp/cgr.out" | head -10
	fi
done
mkdir -p "$tmp/c"
for args in "hello" "bad.name" "-template nosuch z" "" "a b" "-h" "-title"; do
	one "$tmp/a" app new $args
done
one "$tmp/a" app
one "$tmp/a" app nosuch
one "$tmp/a" app build -h
one "$tmp/a" app build nosuch
one "$tmp/a" app dev nosuch
one "$tmp/a" app doctor
one "$tmp/a" app doctor -cc nosuch-cc
if command -v x86_64-w64-mingw32-gcc >/dev/null; then
	one "$tmp/a" app doctor -cc x86_64-w64-mingw32-gcc
fi

# app build: the files in build/ (the program itself is compiled from the same C, but with the paths of its own
# temporary directory in it), and the program runs (-version is not there: it only has to start; without a display
# it says so).
for p in hello my-app; do
	(cd "$tmp/a/$p" && "$CGRC" app build >"$tmp/go.out" 2>&1; echo "exit $?" >>"$tmp/go.out")
	(cd "$tmp/b/$p" && "$SCGRC" app build >"$tmp/cgr.out" 2>&1; echo "exit $?" >>"$tmp/cgr.out")
	sed "s|$tmp/a|<dir>|g" "$tmp/a/$p/build/$p.desktop" >"$tmp/d.a"
	sed "s|$tmp/b|<dir>|g" "$tmp/b/$p/build/$p.desktop" >"$tmp/d.b"
	sed -i 's/[0-9.]* MB)/<size> MB)/' "$tmp/go.out" "$tmp/cgr.out"
	ls "$tmp/a/$p/build" >"$tmp/ls.a"
	ls "$tmp/b/$p/build" >"$tmp/ls.b"
	if cmp -s "$tmp/go.out" "$tmp/cgr.out" && cmp -s "$tmp/d.a" "$tmp/d.b" && cmp -s "$tmp/ls.a" "$tmp/ls.b" &&
		samePixels "$tmp/a/$p/build/$p.png" "$tmp/b/$p/build/$p.png"; then
		result "app build $p" ok
	else
		result "app build $p" no
		diff "$tmp/go.out" "$tmp/cgr.out" | head
		diff "$tmp/d.a" "$tmp/d.b" | head
	fi
done
# a Vite project: npm install and the build of the frontend first (the lines of cgrc, and the files it made).
if command -v npm >/dev/null; then
	(cd "$tmp/a/viteapp" && "$CGRC" app build >"$tmp/go.out" 2>&1; echo "exit $?" >>"$tmp/go.out")
	(cd "$tmp/b/viteapp" && "$SCGRC" app build >"$tmp/cgr.out" 2>&1; echo "exit $?" >>"$tmp/cgr.out")
	grep '^cgrc\|^built\|^exit' "$tmp/go.out" | sed 's/[0-9.]* MB)/<size> MB)/; s|'"$tmp"'/a|<dir>|g' >"$tmp/l.a"
	grep '^cgrc\|^built\|^exit' "$tmp/cgr.out" | sed 's/[0-9.]* MB)/<size> MB)/; s|'"$tmp"'/b|<dir>|g' >"$tmp/l.b"
	if cmp -s "$tmp/l.a" "$tmp/l.b" && diff -r "$tmp/a/viteapp/frontend/dist" "$tmp/b/viteapp/frontend/dist" >/dev/null &&
		[ -x "$tmp/b/viteapp/build/viteapp" ]; then
		result "app build viteapp" ok
	else
		result "app build viteapp" no
		diff "$tmp/l.a" "$tmp/l.b" | head
	fi
fi
# for Windows: the version information, the manifest and the icons in the resources of the program.
if command -v x86_64-w64-mingw32-gcc >/dev/null; then
	for p in hello my-app; do
		(cd "$tmp/a/$p" && "$CGRC" app build -cc x86_64-w64-mingw32-gcc -o win >"$tmp/go.out" 2>&1; echo "exit $?" >>"$tmp/go.out")
		(cd "$tmp/b/$p" && "$SCGRC" app build -cc x86_64-w64-mingw32-gcc -o win >"$tmp/cgr.out" 2>&1; echo "exit $?" >>"$tmp/cgr.out")
		sed -i 's/[0-9.]* MB)/<size> MB)/' "$tmp/go.out" "$tmp/cgr.out"
		python3 "$here/peresources.py" "$tmp/a/$p/win/$p.exe" >"$tmp/r.a" 2>&1
		python3 "$here/peresources.py" "$tmp/b/$p/win/$p.exe" >"$tmp/r.b" 2>&1
		if cmp -s "$tmp/go.out" "$tmp/cgr.out" && cmp -s "$tmp/r.a" "$tmp/r.b"; then
			result "app build -cc mingw $p" ok
		else
			result "app build -cc mingw $p" no
			diff "$tmp/go.out" "$tmp/cgr.out" | head
			diff "$tmp/r.a" "$tmp/r.b" | head
		fi
	done
fi

# ---------- the hints of a failed build ----------

# A compiler that is not there, and a program with OpenSSL and zlib built with a MinGW-w64 cross compiler that has
# neither (the hints for Windows with MSYS2 are in cbuild_test.cgr).
if [ "$mode" != -dev-only ]; then
	mkdir -p "$tmp/hint"
	printf 'func main() {\n\tr := http.get("https://example.com") else e {\n\t\tprintln(e)\n\t\treturn\n\t}\n\tprintln(r.status, gzip.compress([]byte("x")).len())\n}\n' >"$tmp/hint/main.cgr"
	one "$tmp/hint" -cc nosuch-cc main.cgr
	if command -v x86_64-w64-mingw32-gcc >/dev/null; then
		one "$tmp/hint" -cc x86_64-w64-mingw32-gcc main.cgr
		one "$tmp/hint" -cc x86_64-w64-mingw32-gcc -g main.cgr
	fi
fi

# ---------- cgrc app dev ----------

# dev compiler dir: runs cgrc app dev on the project in dir under Xvfb and changes the project meanwhile; the log is
# dir/dev.log, without the times of the builds and the messages of GTK.
dev() {
	c=$1
	d=$2
	(cd "$d" && xvfb-run -a "$c" app dev >dev.raw 2>&1) &
	pid=$!
	until_count() { # until_count n text: until the log has n lines with text (at most 60 s)
		i=0
		while [ "$(grep -c "$2" "$d/dev.raw" 2>/dev/null)" -lt "$1" ] && [ $i -lt 600 ]; do sleep 0.1; i=$((i + 1)); done
		sleep 2
	}
	until_count 1 "watching"
	cp "$d/main.cgr" "$tmp/main.saved"
	printf '\n// a change\n' >>"$d/main.cgr"
	until_count 2 "built in"
	printf '/* a change */\n' >>"$d/frontend/style.css"
	until_count 1 "reloading the page"
	printf 'func broken( {\n' >>"$d/main.cgr"
	until_count 2 "a .cgr file changed"
	cp "$tmp/main.saved" "$d/main.cgr"
	until_count 3 "built in"
	# stop it as Ctrl+C would (Go catches the signal and stops the app; in the port, the shell around the app stops it
	# when cgrc has gone). (SIGTERM: a background job of a script ignores SIGINT.)
	pkill -TERM -f "^$c app dev"
	wait $pid
	sleep 2
	if pgrep -f "cgrc-dev.*/app[0-9]" >/dev/null; then
		echo "the app still runs" >>"$d/dev.raw"
		pkill -f "cgrc-dev.*/app[0-9]"
	fi
	# (Go says "stopped" when it catches the signal; the port cannot, and the shell of xvfb-run says "Terminated".)
	sed 's/built in [0-9.]*s/built in <time>/; s/([0-9]* of [0-9]* parts compiled)/(<n> parts compiled)/' "$d/dev.raw" |
		sed "s|$d|<dir>|" | grep -v '^$' | grep -v '^cgrc app dev: stopped$' | grep -v '^Terminated$' | grep -v 'Gtk-\|libEGL\|MESA\|dbus\|AT-SPI\|WebKit\|GLib' >"$d/dev.log"
}

if [ "$mode" = -dev ] || [ "$mode" = -dev-only ]; then
	dev "$CGRC" "$tmp/a/hello"
	dev "$SCGRC" "$tmp/b/hello"
	if cmp -s "$tmp/a/hello/dev.log" "$tmp/b/hello/dev.log"; then
		result "app dev" ok
	else
		result "app dev" no
		diff "$tmp/a/hello/dev.log" "$tmp/b/hello/dev.log"
	fi
	[ "${KEEP:-}" = "" ] || { cp "$tmp/a/hello/dev.log" "$KEEP/dev-go.log"; cp "$tmp/b/hello/dev.log" "$KEEP/dev-cgr.log"; }
fi

echo "fmt and app: $same the same, $diff different"
[ $diff -eq 0 ]
