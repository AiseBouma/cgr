"""cmptrace.py compares the trace of the Go checker (gobody) with that of the checker in cgr (bodydump) for one
program: per function and constant (a begin ... end block), skipping those the cgr checker marks as unsupported. It
prints the blocks that differ, and one line with counts (and the constructs that are unsupported) for compare-body.sh.

    python3 cmptrace.py go.out cgr.out name
"""
import collections
import sys


def parse(path):
    blocks = collections.OrderedDict()  # header -> (lines, unsupported reasons)
    seen = collections.Counter()  # (the functions of the modules the checker makes repeat their names: show0, eq0)
    top = []
    stack = []
    for line in open(path, encoding="utf-8", errors="replace").read().split("\n"):
        if line.startswith("begin "):
            seen[line] += 1
            if seen[line] > 1:
                line += " #" + str(seen[line])
            stack.append((line, [], []))
        elif line == "end" and stack:
            header, lines, unsup = stack.pop()
            if header not in blocks:  # (a constant whose checking stopped is evaluated again)
                blocks[header] = (lines, unsup)
            if unsup and stack:
                stack[-1][2].append("(in " + header + ")")
        elif stack:
            if line.startswith("unsupported: "):
                stack[-1][2].append(line.split(": ", 2)[-1])
            else:
                stack[-1][1].append(line)
        elif line:
            top.append(line)
    return blocks, top


def main():
    go_blocks, go_top = parse(sys.argv[1])
    cgr_blocks, cgr_top = parse(sys.argv[2])
    name = sys.argv[3]
    same = differ = skipped = 0
    reasons = collections.Counter()
    for header, (lines, _) in go_blocks.items():
        if header not in cgr_blocks:
            differ += 1
            print(f"{name}: missing in cgr: {header}")
            continue
        clines, unsup = cgr_blocks[header]
        if unsup:
            skipped += 1
            for r in unsup:
                if not r.startswith("(in "):
                    reasons[r] += 1
            continue
        if clines == lines:
            same += 1
            continue
        differ += 1
        print(f"{name}: differs: {header}")
        for i in range(max(len(lines), len(clines))):
            g = lines[i] if i < len(lines) else "<none>"
            k = clines[i] if i < len(clines) else "<none>"
            if g != k:
                print(f"    go:  {g}\n    cgr: {k}")
                break
    for header in cgr_blocks:
        if header not in go_blocks:
            differ += 1
            print(f"{name}: extra in cgr: {header}")
    if go_top != cgr_top and not any(u for _, u in cgr_blocks.values()):
        differ += 1
        print(f"{name}: differs outside the functions: go {go_top[:3]} cgr {cgr_top[:3]}")
    print("COUNT", same, differ, skipped, "|".join(f"{r}={n}" for r, n in reasons.items()))


main()
