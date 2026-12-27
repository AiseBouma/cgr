#!/bin/sh
# makekit.sh: builds the Windows test kit (cgrc.exe, the tests, the examples and the scripts that run them) into a
# directory, from the cgr tree this script is in. On Linux and in the MSYS2 shell on Windows (the CI does that).
#
#   windows/makekit.sh <kit directory>          the kit in that directory (made empty first)
#
# run-tests.cmd (or run-tests.ps1) in the kit then runs everything on Windows.
set -e
if [ -z "$1" ]; then
	echo "usage: windows/makekit.sh <kit directory>" >&2
	exit 2
fi
R=$(cd "$(dirname "$0")/.." && pwd)
K=$1
rm -rf "$K"
mkdir -p "$K"
K=$(cd "$K" && pwd)
cd "$R"
GOOS=windows GOARCH=amd64 go build -o "$K/cgrc.exe" ./cmd/cgrc
cp windows/run-tests.cmd windows/run-tests.ps1 windows/README-windows.md windows/wintest.cgr windows/sqltest.cgr windows/sqltest.out "$K/"
cp -r windows/testrunner "$K/"
mkdir -p "$K/tests/lang" "$K/tests/std" "$K/sqltests" "$K/webviewtest"
tar cf - -C tests/lang --exclude="*.c" --exclude="*.exe" --exclude=gen . | tar xf - -C "$K/tests/lang"
tar cf - -C tests/std --exclude="*.c" --exclude="*.exe" --exclude=gen . | tar xf - -C "$K/tests/std"
tar cf - -C tests/sql --exclude="*.c" --exclude="*.exe" . | tar xf - -C "$K/sqltests"
tar cf - --exclude=node_modules --exclude=dist --exclude=build --exclude='*.c' --exclude='*.exe' examples | tar xf - -C "$K"
cp examples/clib/tally.c "$K/examples/clib/"
# testing.catch without fork, which is how it works on Windows (on Linux: TestCatchDeadlockNoFork with -DCGR_NO_FORK)
cp cmd/cgrc/testdata/catchdeadlock.cgr cmd/cgrc/testdata/catchdeadlock.out "$K/examples/"
cp -r cmd/cgrc/testdata/webview/. "$K/webviewtest/"
tar cf - --exclude=node_modules --exclude=dist --exclude=build designer | tar xf - -C "$K"
echo "the test kit is in $K"
