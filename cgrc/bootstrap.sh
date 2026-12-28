#!/bin/sh
# bootstrap.sh builds the compiler written in cgr (cgrc.cgr) without Go, from the release in bootstrap.txt:
#
#	cgrc/bootstrap.sh [output]       # default: cgrc/cgrc (cgrc.exe on Windows)
#
# 1. cgrc of that release (downloaded once into the work folder, its SHA-256 checked) builds cgrc.cgr: stage 1.
# 2. Stage 1 builds cgrc.cgr again: stage 2, the result. Stage 2 has the standard library of this checkout embedded
#    and its fixes; stage 1 was compiled with those of the release.
# 3. Stage 1 and stage 2 must write the same C for cgrc.cgr (the fixed point): a stage 2 that does not means a
#    compiler that does not compile itself right.
#
# On Windows stage 2 is linked with the icon of cgr (logo/cgrc.rc, compiled with windres).
#
# CGRC0=<path of a cgrc> uses that compiler for stage 1 instead of the release (for a system without a release, such
# as macOS, or offline). CGR_BOOTSTRAP_DIR is the work folder (default: cgr-bootstrap-<version> in $TMPDIR or /tmp).
# On Windows it runs in the bash of MSYS2 (or Git for Windows) with the C compiler in PATH.
set -eu
# A relative output is relative to the folder this is run from (the script works in its own folder).
case "${1:-}" in
"" | /* | [A-Za-z]:*) ;;
*) set -- "$(pwd)/$1" ;;
esac
here=$(cd "$(dirname "$0")" && pwd)
cd "$here"
version=$(awk '$1 == "version" { print $2 }' bootstrap.txt)
case "$(uname -s)" in
Linux) sys=linux-x86_64 ext=tar.gz exe= ;;
MINGW* | MSYS* | CYGWIN*) sys=windows-x86_64 ext=zip exe=.exe ;;
*) sys= ext= exe= ;;
esac
out=${1:-$here/cgrc$exe}
if [ -d "$out" ]; then # (a folder: the compiler goes into it)
	out=$out/cgrc$exe
fi
work=${CGR_BOOTSTRAP_DIR:-${TMPDIR:-/tmp}/cgr-bootstrap-$version}
mkdir -p "$work" "$(dirname "$out")"
# On Windows the paths are given in the form of Windows (D:/a/...), which the native cgrc.exe and the tools of MSYS2
# read alike: a path of MSYS2 such as /tmp/... (of mktemp in release/makebundle.sh) is translated for cgrc.exe only
# where MSYS2 recognises it as one, and the C of the check below was not found afterwards.
if [ -n "$exe" ] && command -v cygpath >/dev/null 2>&1; then
	work=$(cygpath -m "$work")
	out=$(cygpath -m "$out")
fi
unset CGR_ROOT # the compilers use the files embedded in them

if [ -n "${CGRC0:-}" ]; then
	stage0=$CGRC0
else
	if [ -z "$sys" ]; then
		echo "bootstrap: cgr $version has no release for $(uname -s); set CGRC0 to a cgrc of version $version or newer" >&2
		exit 1
	fi
	name=cgr-$version-$sys
	stage0=$work/$name/cgrc$exe
	if [ ! -x "$stage0" ]; then
		want=$(awk -v s="$sys" '$1 == s { print $2 }' bootstrap.txt)
		echo "bootstrap: downloading cgr $version ($sys)"
		curl -fsSL -o "$work/$name.$ext" "https://github.com/AiseBouma/cgr/releases/download/v$version/$name.$ext"
		got=$(sha256sum "$work/$name.$ext" | awk '{ print $1 }')
		if [ "$got" != "$want" ]; then
			echo "bootstrap: $name.$ext has SHA-256 $got, not $want (bootstrap.txt)" >&2
			rm -f "$work/$name.$ext"
			exit 1
		fi
		case $ext in
		zip) (cd "$work" && unzip -qo "$name.$ext") ;;
		*) tar -xzf "$work/$name.$ext" -C "$work" ;;
		esac
	fi
fi

echo "bootstrap: stage 1 (cgrc.cgr built by $("$stage0" version | head -1))"
"$stage0" -incremental -o "$work/stage1$exe" cgrc.cgr
# On Windows cgrc.exe gets the icon of cgr (logo/cgrc.rc), compiled by windres and linked into stage 2.
icon=
if [ -n "$exe" ]; then
	if command -v windres >/dev/null 2>&1; then
		(cd ../logo && windres -O coff -i cgrc.rc -o "$work/cgrc_res.o")
		icon="-ldflags $work/cgrc_res.o"
	else
		echo "bootstrap: windres not found (it comes with MinGW-w64, next to gcc): cgrc.exe gets no icon" >&2
	fi
fi
echo "bootstrap: stage 2 (cgrc.cgr built by stage 1)"
"$work/stage1$exe" -incremental $icon -o "$out" cgrc.cgr
echo "bootstrap: checking that stage 1 and stage 2 write the same C for cgrc.cgr"
"$work/stage1$exe" -S -o "$work/cgrc.c" cgrc.cgr
mv "$work/cgrc.c" "$work/cgrc1.c"
"$out" -S -o "$work/cgrc.c" cgrc.cgr
if ! cmp -s "$work/cgrc1.c" "$work/cgrc.c"; then
	echo "bootstrap: stage 1 and stage 2 write different C for cgrc.cgr (compare $work/cgrc1.c and $work/cgrc.c)" >&2
	ls -l "$work" >&2 || true
	diff "$work/cgrc1.c" "$work/cgrc.c" | head -60 >&2 || true
	exit 1
fi
rm -f "$work/cgrc1.c" "$work/cgrc.c"
echo "bootstrap: $out ($("$out" version | head -1))"
