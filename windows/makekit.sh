#!/bin/sh
# makekit.sh: builds the Windows test kit (cgrc.exe, the tests, the examples and the scripts that run them) into a
# directory, from the cgr tree this script is in. On Linux and in the MSYS2 shell on Windows (the CI does that).
#
#   CGRC=<path of cgrc.exe> windows/makekit.sh <kit directory>     the kit in that directory (made empty first)
#
# CGRC is the compiler the kit gets: cgrc.exe built on Windows by selfhost/bootstrap.sh (as the CI does).
#
# run-tests.cmd (or run-tests.ps1) in the kit then runs everything on Windows.
set -e
if [ -z "$1" ] || [ -z "${CGRC:-}" ]; then
	echo "usage: CGRC=<path of cgrc.exe> windows/makekit.sh <kit directory>" >&2
	echo "(cgrc.exe: sh selfhost/bootstrap.sh <path of cgrc.exe>, on Windows in the MSYS2 shell)" >&2
	exit 2
fi
R=$(cd "$(dirname "$0")/.." && pwd)
K=$1
rm -rf "$K"
mkdir -p "$K"
K=$(cd "$K" && pwd)
cd "$R"
cp "$CGRC" "$K/cgrc.exe"
cp windows/run-tests.cmd windows/run-tests.ps1 windows/README-windows.md windows/wintest.cgr windows/sqltest.cgr windows/sqltest.out "$K/"
cp -r windows/testrunner "$K/"
mkdir -p "$K/tests/lang" "$K/tests/std" "$K/sqltests" "$K/webviewtest"
tar cf - -C tests/lang --exclude="*.c" --exclude="*.exe" --exclude=gen . | tar xf - -C "$K/tests/lang"
tar cf - -C tests/std --exclude="*.c" --exclude="*.exe" --exclude=gen . | tar xf - -C "$K/tests/std"
tar cf - -C tests/sql --exclude="*.c" --exclude="*.exe" . | tar xf - -C "$K/sqltests"
tar cf - --exclude=node_modules --exclude=dist --exclude=build --exclude='*.c' --exclude='*.exe' examples | tar xf - -C "$K"
cp examples/clib/tally.c "$K/examples/clib/"
# testing.catch without fork, which is how it works on Windows (on Linux: testCatchDeadlockNoFork in tests/cgrc, with -DCGR_NO_FORK)
cp tests/cgrc/testdata/catchdeadlock.cgr tests/cgrc/testdata/catchdeadlock.out "$K/examples/"
cp -r tests/cgrc/testdata/webview/. "$K/webviewtest/"
tar cf - --exclude=node_modules --exclude=dist --exclude=build designer | tar xf - -C "$K"
echo "the test kit is in $K"
