// Package pkgs is the package manager of cgr: modules of other projects, fetched with git.
//
// A project lists the packages it uses in cgr.mod, next to its main file (or in a directory above it):
//
//	module example.com/notes          (optional: the path of this project, when others use it)
//	require github.com/ann/geom v1.2.0
//	replace github.com/ann/geom => ../geom
//
// An import path whose first part contains a dot is a package: "github.com/ann/geom/shape" is shape.cgr in the
// repository github.com/ann/geom, and "github.com/ann/geom" alone is its file geom.cgr. Inside a package, imports
// without a dot are its own files.
//
// A version is a tag (v1.2.0), or v0.0.0-<12 hex digits> for a commit without a tag. cgr.sum records the commit and
// a hash of the files of every package in the build, so a build later gets exactly the same code (a moved tag or
// changed files are an error). When packages require other packages, the highest version that anything requires is
// used (minimal version selection, as Go does it). A replace points a package to a directory (for working on both at
// once) or to another git URL.
//
// Packages are kept in the cache (CGR_CACHE, or cgr in the cache directory of the system), under pkg/<path>@<version>.
// They are fetched with git: https://<path> (git's url.<base>.insteadOf settings apply).
package pkgs

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"cgr/internal/lang"
)

// Mode says what Load may do when a package is not in the cache.
type Mode int

const (
	Offline  Mode = iota // report it (the editor)
	Download             // fetch it when cgr.sum knows it (a build)
	Get                  // fetch it and record it in cgr.sum (cgrc get)
)

// AutoDownload makes the loader fetch missing packages (cgrc sets it for builds; the language server does not).
var AutoDownload bool

// Require is a line "require path version".
type Require struct{ Path, Version string }

// Replace is a line "replace path => target" (a directory, relative to cgr.mod, or a git URL).
type Replace struct{ Path, Target string }

// ModFile is cgr.mod.
type ModFile struct {
	File     string
	Module   string
	Lang     string // the language version the project is written for (the line cgr 0.9), or ""
	Requires []Require
	Replaces []Replace
}

// SumEntry is a line of cgr.sum.
type SumEntry struct{ Path, Version, Commit, Hash string }

// Package is a package of the build: where its files are.
type Package struct {
	Path, Version string
	Dir           string
	Local         bool // replaced by a directory
}

// BuildList is the set of packages of a project.
type BuildList struct {
	Mod  *ModFile
	Pkgs []*Package
}

// Lookup gives the package an import path belongs to (the longest package path that is a prefix of it) and the rest
// of the path in the package ("" for the package itself), or nil.
func (b *BuildList) Lookup(importPath string) (*Package, string) {
	var best *Package
	for _, p := range b.Pkgs {
		if importPath == p.Path || strings.HasPrefix(importPath, p.Path+"/") {
			if best == nil || len(p.Path) > len(best.Path) {
				best = p
			}
		}
	}
	if best == nil {
		return nil, ""
	}
	return best, strings.TrimPrefix(strings.TrimPrefix(importPath, best.Path), "/")
}

// IsPackagePath: does the import path name a package (its first part has a dot)?
func IsPackagePath(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	return strings.Contains(first, ".")
}

// CacheDir is the cache of cgr (CGR_CACHE, or cgr in the cache directory of the system).
func CacheDir() string {
	if d := os.Getenv("CGR_CACHE"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "cgr")
	}
	return filepath.Join(os.TempDir(), "cgr-cache")
}

// FindMod gives the cgr.mod of the project in dir: in dir or a directory above it, or "".
func FindMod(dir string) string {
	d, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for {
		f := filepath.Join(d, "cgr.mod")
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			return f
		}
		parent := filepath.Dir(d)
		if parent == d {
			return ""
		}
		d = parent
	}
}

var validPath = regexp.MustCompile(`^[a-zA-Z0-9.\-_~]+(/[a-zA-Z0-9.\-_~]+)+$`)

// CheckPath reports whether p can be the path of a package (host/path, with a dot in the host).
func CheckPath(p string) error {
	if !validPath.MatchString(p) || !IsPackagePath(p) || strings.Contains(p, "..") || strings.HasSuffix(p, ".cgr") {
		return fmt.Errorf("%q is not a package path (like github.com/ann/geom)", p)
	}
	return nil
}

// ParseMod reads cgr.mod.
func ParseMod(file string) (*ModFile, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	m := &ModFile{File: file}
	for i, line := range strings.Split(string(data), "\n") {
		if c := strings.Index(line, "//"); c >= 0 {
			line = line[:c]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		bad := func(what string) error { return fmt.Errorf("%s:%d: %s", file, i+1, what) }
		switch {
		case f[0] == "module" && len(f) == 2:
			m.Module = f[1]
		case f[0] == "cgr" && len(f) == 2:
			if m.Lang != "" {
				return nil, bad("cgr is given twice")
			}
			if _, err := lang.Parse(f[1]); err != nil {
				return nil, bad(err.Error())
			}
			m.Lang = f[1]
		case f[0] == "require" && len(f) == 3:
			if err := CheckPath(f[1]); err != nil {
				return nil, bad(err.Error())
			}
			if !validVersion(f[2]) {
				return nil, bad(fmt.Sprintf("%q is not a version (v1.2.0, or v0.0.0-<commit> as cgrc get writes it)", f[2]))
			}
			m.Requires = append(m.Requires, Require{f[1], f[2]})
		case f[0] == "replace" && len(f) == 4 && f[2] == "=>":
			m.Replaces = append(m.Replaces, Replace{f[1], f[3]})
		default:
			return nil, bad("expected module <path>, cgr <language version>, require <path> <version> or replace <path> => <dir or git URL>")
		}
	}
	return m, nil
}

// Write writes cgr.mod back (sorted, with a comment that says what it is).
func (m *ModFile) Write() error {
	var b strings.Builder
	b.WriteString("// The packages of this project: cgrc get adds and updates them (see cgr.sum for what they are exactly).\n")
	if m.Module != "" {
		fmt.Fprintf(&b, "module %s\n", m.Module)
	}
	if m.Lang != "" {
		fmt.Fprintf(&b, "cgr %s\n", m.Lang)
	}
	sort.Slice(m.Requires, func(i, j int) bool { return m.Requires[i].Path < m.Requires[j].Path })
	if len(m.Requires) > 0 {
		b.WriteString("\n")
	}
	for _, r := range m.Requires {
		fmt.Fprintf(&b, "require %s %s\n", r.Path, r.Version)
	}
	if len(m.Replaces) > 0 {
		b.WriteString("\n")
	}
	for _, r := range m.Replaces {
		fmt.Fprintf(&b, "replace %s => %s\n", r.Path, r.Target)
	}
	return os.WriteFile(m.File, []byte(b.String()), 0o644)
}

func (m *ModFile) replaceOf(p string) (string, bool) {
	for _, r := range m.Replaces {
		if r.Path == p {
			return r.Target, true
		}
	}
	return "", false
}

func isURL(t string) bool {
	return strings.Contains(t, "://") || strings.HasSuffix(t, ".git") || strings.HasPrefix(t, "git@")
}

// ---------- versions ----------

var (
	tagVersion    = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.\-]+)?$`)
	pseudoVersion = regexp.MustCompile(`^v0\.0\.0-([0-9a-f]{12})$`)
)

func validVersion(v string) bool { return tagVersion.MatchString(v) }

// isPseudo: v0.0.0-<12 hex>, a commit without a tag
func isPseudo(v string) bool { return pseudoVersion.MatchString(v) }

// Compare compares two versions: -1, 0 or 1. Pre-releases (v1.2.0-rc1, and commits) come before their release.
func Compare(a, b string) int {
	ma, mb := tagVersion.FindStringSubmatch(a), tagVersion.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return strings.Compare(a, b)
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(ma[i])
		y, _ := strconv.Atoi(mb[i])
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case ma[4] == mb[4]:
		return 0
	case ma[4] == "":
		return 1
	case mb[4] == "":
		return -1
	}
	return strings.Compare(ma[4], mb[4])
}

// ---------- cgr.sum ----------

func sumFile(mod *ModFile) string { return filepath.Join(filepath.Dir(mod.File), "cgr.sum") }

func readSum(file string) (map[string]SumEntry, error) {
	sums := map[string]SumEntry{}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return sums, nil
	}
	if err != nil {
		return nil, err
	}
	for i, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "//") {
			continue
		}
		if len(f) != 4 {
			return nil, fmt.Errorf("%s:%d: expected <path> <version> <commit> <hash>", file, i+1)
		}
		sums[f[0]+" "+f[1]] = SumEntry{f[0], f[1], f[2], f[3]}
	}
	return sums, nil
}

func writeSum(file string, entries []SumEntry) error {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Path != entries[j].Path {
			return entries[i].Path < entries[j].Path
		}
		return Compare(entries[i].Version, entries[j].Version) < 0
	})
	var b strings.Builder
	b.WriteString("// Written by cgrc get: the commit and the hash of the files of every package of the build. Keep it with cgr.mod.\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "%s %s %s %s\n", e.Path, e.Version, e.Commit, e.Hash)
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}

// HashDir is the hash of the files in dir (their paths and contents; the directory .git is left out).
func HashDir(dir string) (string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(dir, p)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(h, "%s\x00%s\n", f, hex.EncodeToString(sum[:]))
	}
	return "h1:" + base64.StdEncoding.EncodeToString(h.Sum(nil)), nil
}

// ---------- git ----------

func git(dir string, args ...string) (string, error) {
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := c.CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("packages are fetched with git, which is not installed")
		}
		return "", fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// remote is the git URL of package p (a replace with a URL, otherwise https://p).
func remote(mod *ModFile, p string) string {
	if t, ok := mod.replaceOf(p); ok && isURL(t) {
		return t
	}
	return "https://" + p
}

// refs gives the tags and branches of a repository: name -> commit.
func refs(url string) (tags, heads map[string]string, head string, err error) {
	out, err := git("", "ls-remote", url, "HEAD", "refs/tags/*", "refs/heads/*")
	if err != nil {
		return nil, nil, "", err
	}
	tags, heads = map[string]string{}, map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 2 {
			continue
		}
		switch {
		case strings.HasPrefix(f[1], "refs/tags/"):
			name := strings.TrimPrefix(f[1], "refs/tags/")
			if strings.HasSuffix(name, "^{}") { // the commit of an annotated tag
				tags[strings.TrimSuffix(name, "^{}")] = f[0]
			} else if _, ok := tags[name]; !ok {
				tags[name] = f[0]
			}
		case strings.HasPrefix(f[1], "refs/heads/"):
			heads[strings.TrimPrefix(f[1], "refs/heads/")] = f[0]
		case f[1] == "HEAD":
			head = f[0]
		}
	}
	return tags, heads, head, nil
}

// Resolve turns a query (latest, a tag, a branch or a commit) into a version and its commit.
func Resolve(mod *ModFile, p, query string) (version, commit string, err error) {
	url := remote(mod, p)
	tags, heads, head, err := refs(url)
	if err != nil {
		return "", "", err
	}
	switch {
	case query == "" || query == "latest":
		best := ""
		for t := range tags {
			if m := tagVersion.FindStringSubmatch(t); m != nil && m[4] == "" && (best == "" || Compare(t, best) > 0) {
				best = t
			}
		}
		if best != "" {
			return best, tags[best], nil
		}
		if head == "" {
			return "", "", fmt.Errorf("%s has no commits", url)
		}
		return "v0.0.0-" + head[:12], head, nil
	case tags[query] != "":
		if !validVersion(query) {
			return "", "", fmt.Errorf("the tag %s of %s is not a version like v1.2.0", query, p)
		}
		return query, tags[query], nil
	case heads[query] != "":
		c := heads[query]
		return "v0.0.0-" + c[:12], c, nil
	case regexp.MustCompile(`^[0-9a-f]{7,40}$`).MatchString(query):
		c := query
		if len(c) < 40 { // a short hash: find the full one
			tmp, err := os.MkdirTemp("", "cgr-get")
			if err != nil {
				return "", "", err
			}
			defer os.RemoveAll(tmp)
			if _, err := git("", "clone", "--quiet", "--bare", url, tmp); err != nil {
				return "", "", err
			}
			if c, err = git(tmp, "rev-parse", "--verify", query+"^{commit}"); err != nil {
				return "", "", fmt.Errorf("%s has no commit %s", p, query)
			}
		}
		return "v0.0.0-" + c[:12], c, nil
	}
	return "", "", fmt.Errorf("%s has no version, branch or commit %q", p, query)
}

// pkgDir is where a version of a package is kept.
func pkgDir(p, version string) string {
	return filepath.Join(CacheDir(), "pkg", filepath.FromSlash(p)+"@"+version)
}

// fetch puts version of package p (with commit, when it is known) into the cache, and gives its commit and hash.
// A tag that now points to another commit than commit is an error.
func fetch(mod *ModFile, p, version, commit string) (string, string, error) {
	url := remote(mod, p)
	final := pkgDir(p, version)
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return "", "", err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(final), ".fetch")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(tmp)
	if _, err := git(tmp, "init", "--quiet"); err != nil {
		return "", "", err
	}
	all := func() error { // everything: for a commit that is known by the start of its hash only, or a server that
		// does not give a commit by its hash
		_, err := git(tmp, "fetch", "--quiet", url, "+refs/heads/*:refs/remotes/origin/*", "+refs/tags/*:refs/tags/*")
		return err
	}
	checkout := "FETCH_HEAD"
	switch {
	case !isPseudo(version):
		if _, err := git(tmp, "fetch", "--quiet", "--depth", "1", url, "refs/tags/"+version); err != nil {
			return "", "", err
		}
	case commit == "":
		if err := all(); err != nil {
			return "", "", err
		}
		c, err := git(tmp, "rev-parse", "--verify", "--quiet", strings.TrimPrefix(version, "v0.0.0-")+"^{commit}")
		if err != nil {
			return "", "", fmt.Errorf("%s has no commit %s", p, strings.TrimPrefix(version, "v0.0.0-"))
		}
		checkout = c
	default:
		checkout = commit
		if _, err := git(tmp, "fetch", "--quiet", "--depth", "1", url, commit); err != nil {
			if err2 := all(); err2 != nil {
				return "", "", err
			}
		}
	}
	if _, err := git(tmp, "-c", "advice.detachedHead=false", "checkout", "--quiet", checkout); err != nil {
		return "", "", err
	}
	got, err := git(tmp, "rev-parse", "HEAD")
	if err != nil {
		return "", "", err
	}
	if commit != "" && got != commit {
		return "", "", fmt.Errorf("%s %s is now commit %s, but cgr.sum has %s: the tag was moved (a security risk); check it, and run cgrc get %s@%s to accept it", p, version, got[:12], commit[:12], p, version)
	}
	os.RemoveAll(filepath.Join(tmp, ".git"))
	hash, err := HashDir(tmp)
	if err != nil {
		return "", "", err
	}
	os.RemoveAll(final)
	if err := os.Rename(tmp, final); err != nil {
		return "", "", err
	}
	return got, hash, nil
}

// ---------- the build list ----------

// Load reads the cgr.mod of the project in root (nil, nil without one) and gives its packages, fetching what is
// missing as mode allows. With mode Get it also writes cgr.sum.
func Load(root string, mode Mode) (*BuildList, error) {
	file := FindMod(root)
	if file == "" {
		return nil, nil
	}
	mod, err := ParseMod(file)
	if err != nil {
		return nil, err
	}
	return load(mod, mode, nil)
}

// load computes the build list; the packages in forget are fetched again and their cgr.sum entries replaced (cgrc get
// of a package by name: also to accept a tag that was moved).
func load(mod *ModFile, mode Mode, forget map[string]bool) (*BuildList, error) {
	sums, err := readSum(sumFile(mod))
	if err != nil {
		return nil, err
	}
	for k, e := range sums {
		if forget[e.Path] {
			delete(sums, k)
			os.RemoveAll(pkgDir(e.Path, e.Version))
		}
	}
	selected := map[string]string{}
	dirs := map[string]string{}
	local := map[string]bool{}
	var used []SumEntry
	queue := append([]Require{}, mod.Requires...)
	for len(queue) > 0 {
		r := queue[0]
		queue = queue[1:]
		if t, ok := mod.replaceOf(r.Path); ok && !isURL(t) { // a directory
			if local[r.Path] {
				continue
			}
			dir := t
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(filepath.Dir(mod.File), filepath.FromSlash(t))
			}
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				return nil, fmt.Errorf("%s: replace %s => %s: no such directory", mod.File, r.Path, t)
			}
			local[r.Path], selected[r.Path], dirs[r.Path] = true, "local", dir
			queue = append(queue, requiresOf(dir)...)
			continue
		}
		if v, ok := selected[r.Path]; ok && (local[r.Path] || Compare(v, r.Version) >= 0) {
			continue
		}
		dir := pkgDir(r.Path, r.Version)
		key := r.Path + " " + r.Version
		entry, known := sums[key]
		if _, err := os.Stat(dir); err != nil {
			switch {
			case mode == Offline:
				return nil, fmt.Errorf("package %s %s is not downloaded: run cgrc get", r.Path, r.Version)
			case mode == Download && !known:
				return nil, fmt.Errorf("package %s %s is not in cgr.sum: run cgrc get", r.Path, r.Version)
			}
			commit, hash, err := fetch(mod, r.Path, r.Version, entry.Commit)
			if err != nil {
				return nil, err
			}
			if known && hash != entry.Hash {
				os.RemoveAll(dir)
				return nil, fmt.Errorf("package %s %s has other files than cgr.sum says (%s, not %s)", r.Path, r.Version, hash, entry.Hash)
			}
			entry = SumEntry{r.Path, r.Version, commit, hash}
			sums[key] = entry
		} else if !known && mode != Get {
			return nil, fmt.Errorf("package %s %s is not in cgr.sum: run cgrc get", r.Path, r.Version)
		} else if !known { // in the cache, but not yet in cgr.sum (cgrc get): fetch it again to learn the commit
			os.RemoveAll(dir)
			commit, hash, err := fetch(mod, r.Path, r.Version, "")
			if err != nil {
				return nil, err
			}
			entry = SumEntry{r.Path, r.Version, commit, hash}
			sums[key] = entry
		}
		selected[r.Path], dirs[r.Path] = r.Version, dir
		used = append(used, entry)
		queue = append(queue, requiresOf(dir)...)
	}
	b := &BuildList{Mod: mod}
	var paths []string
	for p := range selected {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	keep := map[string]bool{}
	for _, p := range paths {
		b.Pkgs = append(b.Pkgs, &Package{Path: p, Version: selected[p], Dir: dirs[p], Local: local[p]})
		keep[p+" "+selected[p]] = true
	}
	if mode == Get { // cgr.sum: the packages of the build (also the versions that lost: their requirements counted)
		var entries []SumEntry
		seen := map[string]bool{}
		for _, e := range used {
			if k := e.Path + " " + e.Version; !seen[k] {
				seen[k] = true
				entries = append(entries, e)
			}
		}
		if err := writeSum(sumFile(mod), entries); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// LangOf gives the language version that the cgr.mod in dir asks for ("" without one, or without a cgr line).
func LangOf(dir string) string {
	m, err := ParseMod(filepath.Join(dir, "cgr.mod"))
	if err != nil {
		return ""
	}
	return m.Lang
}

// requiresOf: the requirements in the cgr.mod of a package (none without one; its replaces do not count).
func requiresOf(dir string) []Require {
	m, err := ParseMod(filepath.Join(dir, "cgr.mod"))
	if err != nil {
		return nil
	}
	return m.Requires
}

// ---------- cgrc get ----------

// GetOptions are the flags of cgrc get.
type GetOptions struct {
	Update bool                          // -u: the newest version of every package that cgr.mod requires
	Out    func(format string, a ...any) // messages
}

// RunGet is cgrc get in the project dir: add, change or remove requirements (path, path@version, path@none), then
// fetch everything and write cgr.sum.
func RunGet(dir string, args []string, opt GetOptions) error {
	file := FindMod(dir)
	var mod *ModFile
	if file == "" {
		if len(args) == 0 && !opt.Update {
			return fmt.Errorf("there is no cgr.mod here (cgrc get <package> makes one)")
		}
		mod = &ModFile{File: filepath.Join(dir, "cgr.mod"), Lang: lang.Version} // (a new project: the language of now)
	} else {
		var err error
		if mod, err = ParseMod(file); err != nil {
			return err
		}
	}
	set := func(p, version string) {
		for i, r := range mod.Requires {
			if r.Path == p {
				if r.Version != version {
					opt.Out("%s %s -> %s\n", p, r.Version, version)
				}
				mod.Requires[i].Version = version
				return
			}
		}
		opt.Out("added %s %s\n", p, version)
		mod.Requires = append(mod.Requires, Require{p, version})
	}
	if opt.Update {
		for _, r := range append([]Require{}, mod.Requires...) {
			if t, ok := mod.replaceOf(r.Path); ok && !isURL(t) {
				continue
			}
			v, _, err := Resolve(mod, r.Path, "latest")
			if err != nil {
				return err
			}
			if Compare(v, r.Version) > 0 {
				set(r.Path, v)
			}
		}
	}
	forget := map[string]bool{}
	for _, a := range args {
		p, query, _ := strings.Cut(a, "@")
		p = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(p, "https://"), "http://"), ".git")
		if err := CheckPath(p); err != nil {
			return err
		}
		if query == "none" {
			kept := mod.Requires[:0]
			for _, r := range mod.Requires {
				if r.Path != p {
					kept = append(kept, r)
				} else {
					opt.Out("removed %s\n", p)
				}
			}
			mod.Requires = kept
			continue
		}
		v, _, err := Resolve(mod, p, query)
		if err != nil {
			return err
		}
		set(p, v)
		forget[p] = true
	}
	b, err := load(mod, Get, forget)
	if err != nil {
		return err
	}
	if err := mod.Write(); err != nil { // (only when everything could be fetched)
		return err
	}
	for _, p := range b.Pkgs {
		where := p.Version
		if p.Local {
			where = "=> " + p.Dir
		}
		opt.Out("  %s %s\n", p.Path, where)
	}
	return nil
}

// ModuleFile gives the file of import path rest ("" for the package itself) in package p.
func ModuleFile(p *Package, rest string) string {
	if rest == "" {
		rest = path.Base(p.Path)
	}
	return filepath.Join(p.Dir, filepath.FromSlash(rest)+".cgr")
}
