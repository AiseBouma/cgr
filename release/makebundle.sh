#!/bin/sh
# makebundle.sh: builds a release bundle of cgr from the cgr tree this script is in: cgrc, the cgr GUI Designer, the
# VS Code extension, the cgr Programmer's Manual, the cgr GUI Designer Manual and cgr Getting Started.
#
#   release/makebundle.sh docs <directory>                   the PDFs and the .vsix (on Linux; see below)
#   release/makebundle.sh linux <docs directory> <directory>   cgr-<version>-linux-x86_64.tar.gz (on Linux x86-64)
#   release/makebundle.sh windows <docs directory> <directory> cgr-<version>-windows-x86_64.zip (in the MSYS2 UCRT64
#                                                              shell on Windows)
#
# The version is that of the language (internal/lang), or that of the tag in a release. cgrc is the compiler in cgr,
# built without Go from the previous release by selfhost/bootstrap.sh (which downloads it; CGRC=<path of a cgrc> uses
# that compiler instead, for a bundle built by hand). docs needs Python with markdown, pypdf, pillow and playwright
# (CHROMIUM may name the Chromium to use), pdftotext, and Node.js with npm; the bundles need a C compiler with what
# desktop apps need (cgrc app doctor), and Node.js with npm for the designer's frontend.
# .github/workflows/release.yml runs this for a tag v<version>.
set -e
usage() {
	echo "usage: release/makebundle.sh docs <directory> | linux|windows <docs directory> <directory>" >&2
	exit 2
}
R=$(cd "$(dirname "$0")/.." && pwd)
V=$(sed -n 's/^const Version = "\(.*\)"$/\1/p' "$R/internal/lang/lang.go")
[ -n "$V" ] || { echo "makebundle.sh: no version in internal/lang/lang.go" >&2; exit 1; }
# For a tag v<version> (in release.yml) the bundles have the version of the tag, as the release does: v0.9.1 gives
# cgr-0.9.1-..., and v0.9.0 gives cgr-0.9-... (a release of the language version itself).
if [ "${GITHUB_REF_TYPE:-}" = tag ]; then
	V=${GITHUB_REF_NAME#v}
	V=${V%.0}
fi
what=$1
case "$what" in
docs) [ $# -eq 2 ] || usage; OUT=$2 ;;
linux | windows) [ $# -eq 3 ] || usage; DOCS=$(cd "$2" && pwd); OUT=$3 ;;
*) usage ;;
esac
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
cd "$R"

# cgrc for this machine, on the PATH for the steps below (the manual's API reference, the designer), and the cgrc of
# the bundle: the compiler in cgr (on Windows, as every program built with MinGW-w64, without DLLs of MSYS2)
exe=
[ "$what" = windows ] && exe=.exe
mkdir -p "$TMP/bin"
if [ -n "${CGRC:-}" ]; then
	cp "$CGRC" "$TMP/bin/cgrc$exe"
else
	CGR_BOOTSTRAP_DIR=${CGR_BOOTSTRAP_DIR:-$TMP/bootstrap} sh selfhost/bootstrap.sh "$TMP/bin/cgrc$exe"
fi
PATH="$TMP/bin:$PATH"
export PATH

if [ "$what" = docs ]; then
	(cd docs/manual && python3 build.py)
	cp docs/manual/cgr-manual.pdf docs/manual/cgr-designer-manual.pdf docs/manual/cgr-getting-started.pdf "$OUT/"
	ext=$(sed -n 's/^  "version": "\(.*\)",$/\1/p' editors/vscode/package.json)
	(cd editors/vscode && npm ci && npm run package)
	cp "editors/vscode/cgr-$ext.vsix" "$OUT/"
	echo "the manuals and the extension are in $OUT"
	exit 0
fi

B=cgr-$V-$what-x86_64
D=$TMP/$B
mkdir -p "$D"
cp "$DOCS"/*.pdf "$DOCS"/*.vsix LICENSE "$D/"
# a copy of the designer, so that its build (frontend/node_modules, frontend/dist, build/) stays out of the tree
mkdir -p "$TMP/designer"
tar cf - --exclude=node_modules --exclude=dist --exclude=build designer | tar xf - -C "$TMP"
if [ "$what" = linux ]; then
	cp "$TMP/bin/cgrc" "$D/cgrc"
	cgrc app build "$TMP/designer"
	cp "$TMP/designer/build/cgr-gui-designer" "$TMP/designer/build/cgr-gui-designer.png" "$D/"
	(cd "$TMP" && tar czf "$OUT/$B.tar.gz" "$B")
	echo "the bundle is $OUT/$B.tar.gz"
else
	cp "$TMP/bin/cgrc.exe" "$D/cgrc.exe"
	cgrc app build "$TMP/designer"
	cp "$TMP/designer/build/cgr-gui-designer.exe" "$D/"
	rm -f "$OUT/$B.zip"
	(cd "$TMP" && zip -qr "$OUT/$B.zip" "$B")
	echo "the bundle is $OUT/$B.zip"
fi
