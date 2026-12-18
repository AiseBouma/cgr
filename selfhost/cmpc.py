"""cmpc.py compares the C that the Go code generator writes for a program (gocgen) with that of the code generator in
cgr (cgen): per function (a /*@FN*/ ... /*@C*/ block, by its C name) and per section for the rest, skipping the
functions that cgen marks as unsupported (and, in a program with such functions, the lines of the other sections that
name them). It prints what differs, and one line with counts for compare-c.sh.

    python3 cmpc.py go.c cgr.c name
"""
import collections
import difflib
import re
import sys

NAME = re.compile(r"([A-Za-z_][A-Za-z0-9_]*)\s*\(")


def parse(path):
    """The functions (C name -> lines), the other lines per section, and the unsupported functions (name -> why)."""
    text = open(path, encoding="utf-8", errors="replace").read()
    funcs = collections.OrderedDict()
    secs = collections.OrderedDict()
    unsup = {}
    sec = "top"
    fn = None
    seen = collections.Counter()
    for line in text.split("\n"):
        if line.startswith("/*@FILES "):
            continue  # absolute paths
        m = re.match(r"/\*@SEC (\w+)\*/$", line)
        if m:
            sec = m.group(1)
            continue
        if line.startswith("/*@FN "):
            fn = []
            continue
        if line == "/*@C*/" and fn is not None:
            key = None
            for l in fn:
                u = re.match(r"/\*@UNSUPPORTED (\w+): (.*)\*/$", l)
                if u:
                    key = u.group(1)
                    unsup[key] = u.group(2)
                    break
                if l.startswith("#") or l.startswith("/*") or not l.strip():
                    continue
                n = NAME.search(l)
                if n:
                    key = n.group(1)
                    break
            key = key or "?"
            seen[key] += 1
            if seen[key] > 1:
                key += " #" + str(seen[key])
            funcs[key] = fn
            fn = None
            continue
        if fn is not None:
            fn.append(line)
        elif sec != "runtime":
            secs.setdefault(sec, []).append(line)
    return funcs, secs, unsup


def show(name, a, b):
    print("--- " + name)
    for l in list(difflib.unified_diff(a, b, "go", "cgr", n=2, lineterm=""))[2:60]:
        print(l)


def main():
    go_f, go_s, _ = parse(sys.argv[1])
    cg_f, cg_s, unsup = parse(sys.argv[2])
    name = sys.argv[3]
    same = differ = skipped = 0
    reasons = collections.Counter()
    for k in set(go_f) | set(cg_f):
        base = k.split(" #")[0]
        if base in unsup:
            skipped += 1
            reasons[unsup[base]] += 1
        elif go_f.get(k) == cg_f.get(k):
            same += 1
        else:
            differ += 1
            show(name + ": function " + k, go_f.get(k, ["(missing)"]), cg_f.get(k, ["(missing)"]))
    for k in set(go_s) | set(cg_s):
        a, b = go_s.get(k, []), cg_s.get(k, [])
        if unsup:
            a = [l for l in a if not any(u in l for u in unsup)]
            b = [l for l in b if not any(u in l for u in unsup)]
        if a == b:
            same += 1
        else:
            differ += 1
            show(name + ": section " + k, a, b)
    print("COUNT %d %d %d %s" % (same, differ, skipped, "|".join("%s=%d" % kv for kv in reasons.items())))


main()
