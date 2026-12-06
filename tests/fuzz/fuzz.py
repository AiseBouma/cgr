#!/usr/bin/env python3
"""Fuzzing of the compiler: programs of examples/ with random small changes go through `cgrc -check`, and the ones it
accepts through a full build. A crash of cgrc (a Go panic), a hang, or C code that the C compiler refuses is a bug of
cgrc; an ordinary error message is the expected outcome. Run on request:

    python3 tests/fuzz/fuzz.py [-n 2000] [-seed 1] [-build 0.2] [-cgrc cgrc] [-out /tmp/cgr-fuzz]

Accepted programs also go through `cgrc fmt`: the result must still be accepted, and formatting it again must change
nothing.

Every finding is saved in the out directory as <kind>-<n>.cgr with what cgrc said in <kind>-<n>.txt."""
import argparse, glob, os, random, re, subprocess, sys, tempfile

TYPES = ["int", "string", "float", "bool", "char", "byte", "uint", "[]int", "[]string", "map<string, int>",
         "Option<int>", "Result<int, string>", "(int, string)", "chan int", "func(int) int", "[][]int", "Option<[]int>"]
TOKENS = ["?", "{", "}", "(", ")", "[", "]", ",", ".", ":=", "=", "+", "-", "*", "/", "%", "<", ">", "==", "!",
          "&&", "||", "<-", "..", "0", "1", "-1", "9223372036854775807", "18446744073709551615", "1.5", "'x'",
          '"s"', "None", "Some(1)", "Ok(1)", "Err(\"e\")", "nil", "return", "break", "continue", "defer", "run",
          "worker", "yield()", "func", "struct", "enum", "interface", "switch", "case", "default", "for", "range",
          "if", "else", "select", "type", "const", "var", "panic(\"x\")", "_", "x", "it", "self", "len()", ".len()",
          ".append(1)", ".or(0)", "make(chan int)", "<T>", "T", "...", "'\\u{110000}'"]
WORD = re.compile(r"[A-Za-z_][A-Za-z0-9_]*")


def mutate(src, rng):
    lines = src.split("\n")
    for _ in range(rng.randint(1, 3)):
        kind = rng.randrange(9)
        i = rng.randrange(len(lines))
        line = lines[i]
        if kind == 0:  # delete a line
            del lines[i]
        elif kind == 1:  # duplicate a line
            lines.insert(i, line)
        elif kind == 2 and i + 1 < len(lines):  # swap two lines
            lines[i], lines[i + 1] = lines[i + 1], line
        elif kind == 3:  # replace a word by another word of the program
            words = WORD.findall(src)
            ms = list(WORD.finditer(line))
            if ms and words:
                m = rng.choice(ms)
                lines[i] = line[:m.start()] + rng.choice(words) + line[m.end():]
        elif kind == 4:  # replace a type
            for t in TYPES:
                if t in line and rng.random() < 0.5:
                    lines[i] = line.replace(t, rng.choice(TYPES), 1)
                    break
        elif kind == 5:  # insert a token
            p = rng.randrange(len(line) + 1)
            lines[i] = line[:p] + " " + rng.choice(TOKENS) + " " + line[p:]
        elif kind == 6:  # delete some characters
            if line:
                p = rng.randrange(len(line))
                lines[i] = line[:p] + line[p + rng.randint(1, 4):]
        elif kind == 7:  # move a line far away
            j = rng.randrange(len(lines))
            lines.insert(j, lines.pop(i))
        elif kind == 8:  # change a number
            ms = list(re.finditer(r"\b\d+\b", line))
            if ms:
                m = rng.choice(ms)
                lines[i] = line[:m.start()] + rng.choice(["0", "-1", "999999999999999999999", "65536", "3"]) + line[m.end():]
        if not lines:
            lines = [""]
    return "\n".join(lines)


def run(cmd, timeout):
    try:
        p = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout)
        return p.returncode, p.stdout + p.stderr
    except subprocess.TimeoutExpired:
        return None, "timeout"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("-n", type=int, default=2000)
    ap.add_argument("-seed", type=int, default=1)
    ap.add_argument("-build", type=float, default=0.2, help="the share of accepted programs that are also built")
    ap.add_argument("-cgrc", default="cgrc")
    ap.add_argument("-out", default=os.path.join(tempfile.gettempdir(), "cgr-fuzz"))
    a = ap.parse_args()
    root = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..")
    seeds = sorted(glob.glob(os.path.join(root, "examples", "*.cgr")))
    seeds = [s for s in seeds if os.path.getsize(s) < 40000]
    os.makedirs(a.out, exist_ok=True)
    work = tempfile.mkdtemp(prefix="fuzz")
    rng = random.Random(a.seed)
    found = {}
    stats = {"error": 0, "ok": 0, "built": 0}
    for n in range(a.n):
        seed = rng.choice(seeds)
        src = mutate(open(seed).read(), rng)
        f = os.path.join(work, "main.cgr")
        open(f, "w").write(src)
        code, out = run([a.cgrc, "-check", f], 20)
        kind = None
        if code is None:
            kind = "hang"
        elif "goroutine " in out or "runtime error" in out or (code not in (0, 1)):
            kind = "crash"
        elif code == 0:
            stats["ok"] += 1
            # cgrc fmt: what it makes must still be accepted, and formatting it again must change nothing
            fcode, fout = run([a.cgrc, "fmt", f], 20)
            if fcode != 0 or fcode is None:
                kind, out = "fmt", fout
            else:
                g = os.path.join(work, "formatted.cgr")
                open(g, "w").write(fout)
                c2, o2 = run([a.cgrc, "-check", g], 20)
                f2, out2 = run([a.cgrc, "fmt", g], 20)
                if c2 != 0:
                    kind, out = "fmtbreaks", o2 + "\n\n--- formatted:\n" + fout
                elif out2 != fout:
                    kind, out = "fmtunstable", out2
            if not kind and rng.random() < a.build:
                exe = os.path.join(work, "prog")
                bcode, bout = run([a.cgrc, "-o", exe, f], 120)
                stats["built"] += 1
                if bcode is None:
                    kind, out = "buildhang", bout
                elif bcode != 0 or "goroutine " in bout:
                    kind, out = "build", bout
        else:
            stats["error"] += 1
        if kind:
            k = found.get(kind, 0) + 1
            found[kind] = k
            base = os.path.join(a.out, "%s-%d" % (kind, k))
            open(base + ".cgr", "w").write(src)
            open(base + ".txt", "w").write("from %s\n\n%s" % (os.path.basename(seed), out))
            first = [l for l in out.split("\n") if l.strip()][:3]
            print("%s-%d (%s): %s" % (kind, k, os.path.basename(seed), " | ".join(first)[:300]), flush=True)
        if (n + 1) % 200 == 0:
            print("... %d programs: %s, findings %s" % (n + 1, stats, found), flush=True)
    print("done: %s, findings %s (in %s)" % (stats, found, a.out))
    sys.exit(1 if found else 0)


if __name__ == "__main__":
    main()
