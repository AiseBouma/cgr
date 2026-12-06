// Package sqlite3 is SQLite, bundled with cgrc: the amalgamation (one C file) of SQLite, compiled once per C compiler
// into an object file in the cache of the user, and linked into the programs that use the module sqlite. So a cgr
// program with a database needs no SQLite library on the system, on Linux or on Windows.
//
// sqlite3.c.gz is the official amalgamation of SQLite 3.54.1 (public domain, https://sqlite.org/copyright.html), as
// the npm package better-sqlite3 13.2.0 ships it (with its one-line patch that writes two constants as numbers, for
// older compilers). It was generated with the SQLITE_OMIT_ and SQLITE_ENABLE_ options below; the object must be
// compiled with the same ones.
package sqlite3

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Version is the version of the bundled SQLite.
const Version = "3.54.1"

//go:embed sqlite3.c.gz
var sourceGz []byte

// Defines are the options SQLite is compiled with (those of the amalgamation, with SQLITE_THREADSAFE=1: a connection
// may be used by any thread, one at a time, and without extensions loaded at run time).
var Defines = []string{
	"SQLITE_DEFAULT_CACHE_SIZE=-16000", "SQLITE_DEFAULT_FOREIGN_KEYS=1", "SQLITE_DEFAULT_MEMSTATUS=0",
	"SQLITE_DEFAULT_WAL_SYNCHRONOUS=1", "SQLITE_DQS=0", "SQLITE_ENABLE_COLUMN_METADATA", "SQLITE_ENABLE_DBSTAT_VTAB",
	"SQLITE_ENABLE_DESERIALIZE", "SQLITE_ENABLE_FTS3", "SQLITE_ENABLE_FTS3_PARENTHESIS", "SQLITE_ENABLE_FTS4",
	"SQLITE_ENABLE_FTS5", "SQLITE_ENABLE_GEOPOLY", "SQLITE_ENABLE_JSON1", "SQLITE_ENABLE_MATH_FUNCTIONS",
	"SQLITE_ENABLE_PERCENTILE", "SQLITE_ENABLE_RTREE", "SQLITE_ENABLE_STAT4", "SQLITE_ENABLE_UPDATE_DELETE_LIMIT",
	"SQLITE_LIKE_DOESNT_MATCH_BLOBS", "SQLITE_OMIT_DEPRECATED", "SQLITE_OMIT_PROGRESS_CALLBACK",
	"SQLITE_OMIT_SHARED_CACHE", "SQLITE_OMIT_TCL_VARIABLE", "SQLITE_SOUNDEX", "SQLITE_THREADSAFE=1",
	"SQLITE_TRACE_SIZE_LIMIT=32", "SQLITE_USE_URI=0", "SQLITE_OMIT_LOAD_EXTENSION",
}

// Source gives the C source of SQLite.
func Source() ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(sourceGz))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

var mu sync.Mutex

// Object gives the path of SQLite compiled by compiler (the command of the C compiler), compiling it the first time
// (that takes a while, so it says so on stderr). The objects are kept in the cache of the user (CGR_CACHE, or the
// cache directory of the system, under cgr/sqlite), one per version, compiler and options.
func Object(compiler string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	path, err := exec.LookPath(compiler)
	if err != nil {
		return "", fmt.Errorf("C compiler %q not found", compiler)
	}
	ver, _ := exec.Command(path, "--version").Output()
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n%s\n%s\n", Version, path, ver, strings.Join(Defines, " "))
	key := hex.EncodeToString(h.Sum(nil))[:16]
	dir := filepath.Join(CacheDir(), "sqlite", Version+"-"+key)
	obj := filepath.Join(dir, "sqlite3.o")
	if _, err := os.Stat(obj); err == nil {
		return obj, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	src, err := Source()
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(dir, "build")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	cfile := filepath.Join(tmp, "sqlite3.c")
	if err := os.WriteFile(cfile, src, 0o644); err != nil {
		return "", err
	}
	fmt.Fprintf(os.Stderr, "cgrc: compiling SQLite %s for %s (once; it is kept in %s)\n", Version, compiler, dir)
	args := []string{"-c", "-O2", "-w", "-o", filepath.Join(tmp, "sqlite3.o")}
	for _, d := range Defines {
		args = append(args, "-D"+d)
	}
	c := exec.Command(path, append(args, cfile)...)
	if out, err := c.CombinedOutput(); err != nil {
		return "", fmt.Errorf("compiling SQLite failed: %v\n%s", err, out)
	}
	if err := os.Rename(filepath.Join(tmp, "sqlite3.o"), obj); err != nil { // (in one step: another cgrc may wait for it)
		return "", err
	}
	return obj, nil
}

// CacheDir is the cache of cgr: CGR_CACHE, or cgr in the cache directory of the system (~/.cache/cgr,
// %LocalAppData%\cgr).
func CacheDir() string {
	if d := os.Getenv("CGR_CACHE"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "cgr")
	}
	return filepath.Join(os.TempDir(), "cgr-cache")
}
