#!/bin/sh
# compare-pkgs.sh runs the package scenario of testPackages (tests/cgrc/packages_test.cgr) with cgrc and with the cgrc
# written in cgr, and compares what they print, their exit codes, cgr.mod and cgr.sum. Git repositories on disk stand in
# for https://example.com/... (git's insteadOf), with fixed commit dates, so that both runs get the same commits. cgrc
# must be in PATH; SCGRC names a cgrc built from cgrc.cgr (otherwise it is built).
set -e
dir=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [ -z "$SCGRC" ]; then
	(cd "$dir" && cgrc -o "$tmp/scgrc" cgrc.cgr)
	SCGRC="$tmp/scgrc"
fi

# scenario <cgrc> <base>: the steps, with their output
scenario() {
	c=$1
	base=$2
	mkdir -p "$base"
	export CGR_CACHE="$base/cache"
	export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="url.file://$base/repos/.insteadOf" GIT_CONFIG_VALUE_0="https://example.com/"
	export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
	export GIT_AUTHOR_DATE="2026-01-01T00:00:00Z" GIT_COMMITTER_DATE="2026-01-01T00:00:00Z"
	geom="$base/repos/ann/geom"
	mkdir -p "$geom/util"
	printf '// geom: points.\ntype Point struct {\n\tx int\n\ty int\n}\n\nfunc origin() Point {\n\treturn Point{x: 0, y: 0}\n}\n\nfunc version() string {\n\treturn "1.0"\n}\n' >"$geom/geom.cgr"
	printf 'import "util/calc"\n\nfunc area(w, h int) int {\n\treturn calc.mul(w, h)\n}\n' >"$geom/shape.cgr"
	printf 'func mul(a, b int) int {\n\treturn a * b\n}\n' >"$geom/util/calc.cgr"
	(cd "$geom" && git init -q && git add -A && git commit -qm one && git tag v1.0.0)
	sed -i 's/"1.0"/"1.1"/' "$geom/geom.cgr"
	(cd "$geom" && git commit -qam two && git tag v1.1.0)
	color="$base/repos/bob/color"
	mkdir -p "$color"
	printf 'import "example.com/ann/geom"\n\nfunc name() string {\n\treturn "red (geom " + geom.version() + ")"\n}\n' >"$color/color.cgr"
	printf 'module example.com/bob/color\ncgr 0.9\nrequire example.com/ann/geom v1.0.0\n' >"$color/cgr.mod"
	(cd "$color" && git init -q && git add -A && git commit -qm c)
	app="$base/app"
	mkdir -p "$app"
	printf 'import "example.com/ann/geom"\nimport "example.com/ann/geom/shape"\nimport "example.com/bob/color"\n\nfunc main() {\n\tprintln(geom.origin(), shape.area(3, 4), color.name())\n}\n' >"$app/main.cgr"
	step() {
		echo "== $*"
		set +e
		"$@" 2>&1
		echo "exit $?"
		set -e
	}
	build() {
		step "$c" -o "$app/p" "$app/main.cgr"
		if [ -x "$app/p" ]; then
			"$app/p"
			rm -f "$app/p"
		fi
	}
	files() {
		echo "-- cgr.mod"
		cat "$app/cgr.mod" 2>/dev/null || true
		echo "-- cgr.sum"
		cat "$app/cgr.sum" 2>/dev/null || true
	}
	build
	step "$c" get -C "$app"
	step "$c" get -C "$app" example.com/ann/geom@v1.0.0 example.com/bob/color
	files
	build
	step "$c" get -C "$app" -u
	files
	build
	rm -rf "$base/cache" # a fresh checkout: the build fetches from cgr.sum
	build
	step "$c" -check "$app/main.cgr"
	echo "// changed" >>"$geom/geom.cgr"
	(cd "$geom" && GIT_COMMITTER_DATE="2026-01-02T00:00:00Z" git commit -qam three && git tag -f v1.1.0 >/dev/null)
	rm -rf "$base/cache/pkg/example.com/ann/geom@v1.1.0"
	build # a moved tag
	step "$c" get -C "$app" example.com/ann/geom@v1.1.0
	files
	work="$base/geomwork"
	mkdir -p "$work"
	printf 'type Point struct {\n\tx int\n}\n\nfunc origin() Point {\n\treturn Point{x: 9}\n}\n\nfunc version() string {\n\treturn "work"\n}\n' >"$work/geom.cgr"
	printf 'func area(w, h int) int {\n\treturn 0\n}\n' >"$work/shape.cgr"
	echo "replace example.com/ann/geom => ../geomwork" >>"$app/cgr.mod"
	build
	printf 'import "example.com/carl/other"\n\nfunc main() {\n}\n' >"$app/main.cgr"
	build
	printf 'import "example.com/ann/geom/missing"\n\nfunc main() {\n}\n' >"$app/main.cgr"
	build
	printf 'import "example.com/ann/geom/util/calc"\n\nfunc main() {\n\tprintln(calc.mul(6, 7))\n}\n' >"$app/main.cgr"
	sed -i '/^replace/d' "$app/cgr.mod"
	build
	printf 'func main() {\n\ttry := 1\n\tprintln(try)\n}\n' >"$app/main.cgr"
	build
	sed -i 's/^cgr 0.9/cgr 0.8/' "$app/cgr.mod"
	build # (try is not reserved in cgr 0.8)
	sed -i 's/^cgr 0.8/cgr 9.1/' "$app/cgr.mod"
	build
	sed -i 's/^cgr 9.1/cgr 0.x/' "$app/cgr.mod"
	build
	sed -i 's/^cgr 0.x/cgr 0.9/' "$app/cgr.mod"
	printf 'cgr 0.9\nrequire example.com/ann/geom v1.0\n' >"$base/bad.mod"
	cp "$base/bad.mod" "$app/cgr.mod"
	build
	step "$c" get -C "$app" example.com/ann/geom@v9.9.9
	printf 'cgr 0.9\nrequire example.com/ann/geom v1.1.0\nrequire example.com/bob/color v0.0.0-%s\n' \
		"$(cd "$color" && git rev-parse HEAD | cut -c1-12)" >"$app/cgr.mod"
	step "$c" get -C "$app" example.com/ann/geom@v9.9.9
	step "$c" get -C "$app" example.com/ann/geom@nobranch
	step "$c" get -C "$app" example.com/ann/../geom
	step "$c" get -C "$app" example.com/nobody/nothing
	files
	step "$c" get -C "$app" example.com/bob/color@none
	files
	step "$c" get -C "$app" "example.com/ann/geom@$(cd "$geom" && git rev-parse HEAD~1 | cut -c1-9)"
	files
	step "$c" get -C "$app" example.com/ann/geom@master
	files
}

(scenario cgrc "$tmp/go") >"$tmp/go.out" 2>&1 || { tail -5 "$tmp/go.out"; exit 1; }
(scenario "$SCGRC" "$tmp/cgr") >"$tmp/cgr.out" 2>&1 || { tail -5 "$tmp/cgr.out"; exit 1; }
sed -i "s|$tmp/go|BASE|g; s|$SCGRC|CGRC|g" "$tmp/go.out"
sed -i "s|$tmp/cgr|BASE|g; s|$SCGRC|CGRC|g" "$tmp/cgr.out"
sed -i "s|^== cgrc |== CGRC |" "$tmp/go.out"
[ -n "$KEEP" ] && cp "$tmp/go.out" "$tmp/cgr.out" "$KEEP"
if cmp -s "$tmp/go.out" "$tmp/cgr.out"; then
	echo "packages: the same ($(grep -c '^== ' "$tmp/go.out") steps)"
else
	diff "$tmp/go.out" "$tmp/cgr.out" || true
	exit 1
fi
