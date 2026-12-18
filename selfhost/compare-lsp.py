#!/usr/bin/env python3
"""compare-lsp.py runs the language server of cgrc (cgrc -lsp) and the one written in cgr (scgrc -lsp, see lsp/) side by
side: it opens each file given in both, asks the same questions at many places (hover, definition, references,
highlights, rename, completion, the outline, formatting and code lenses) and compares the answers and the diagnostics.

    compare-lsp.py [-n places] [-c completions] [-edit] cgrc scgrc file.cgr ...

With -edit every file is also changed in the editor (without saving) in ways that make errors, and the diagnostics and
some answers are compared after each change. It prints the differences and a count. The files are opened with their absolute paths, one at a time."""

import json
import os
import queue
import re
import subprocess
import sys
import threading
import time


class Server:
    def __init__(self, cmd):
        self.p = subprocess.Popen(cmd + ["-lsp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        self.q = queue.Queue()
        self.next = 0
        self.diags = {}
        threading.Thread(target=self.read, daemon=True).start()

    def read(self):
        f = self.p.stdout
        while True:
            n = -1
            while True:
                line = f.readline()
                if not line:
                    self.q.put(None)
                    return
                line = line.decode().strip()
                if line == "":
                    break
                k, _, v = line.partition(":")
                if k.strip().lower() == "content-length":
                    n = int(v)
            self.q.put(json.loads(f.read(n)))

    def send(self, m):
        m["jsonrpc"] = "2.0"
        b = json.dumps(m).encode()
        self.p.stdin.write(b"Content-Length: %d\r\n\r\n" % len(b) + b)
        self.p.stdin.flush()

    def take(self, timeout):
        m = self.q.get(timeout=timeout)
        if m is None:
            raise EOFError("the server stopped")
        if m.get("method") == "textDocument/publishDiagnostics":
            self.diags[m["params"]["uri"]] = m["params"]["diagnostics"]
        return m

    def request(self, method, params, timeout=120):
        self.next += 1
        i = self.next
        self.send({"id": i, "method": method, "params": params})
        while True:
            m = self.take(timeout)
            if m.get("id") == i:
                if "error" in m:
                    return {"error": m["error"]}
                return {"result": m.get("result")}

    def notify(self, method, params):
        self.send({"method": method, "params": params})

    def settle(self, uri, quiet=0.4, timeout=120):
        """Waits until the diagnostics of uri came and nothing else arrives for a moment."""
        end = time.time() + timeout
        while time.time() < end:
            try:
                self.take(quiet)
            except queue.Empty:
                if uri in self.diags:
                    return
        raise TimeoutError("no diagnostics for " + uri)

    def close(self):
        try:
            self.request("shutdown", None, timeout=10)
            self.notify("exit", None)
            self.p.wait(timeout=10)
        except Exception:
            self.p.kill()


def uri(path):
    s = ""
    for c in path.encode():
        ch = chr(c)
        if ch.isascii() and (ch.isalnum() or ch in "-_.~$&+,/:;=@"):
            s += ch
        else:
            s += "%%%02X" % c
    return "file://" + s


def places(text, limit):
    """Positions (line, UTF-16 character) at the start, inside and just after names."""
    out = []
    for ln, line in enumerate(text.split("\n")):
        for m in re.finditer(r"[A-Za-z_][A-Za-z0-9_]*", line):
            for col in (m.start(), (m.start() + m.end()) // 2, m.end()):
                out.append((ln, len(line[:col].encode("utf-16-le")) // 2))
    out = sorted(set(out))
    if len(out) > limit:
        step = len(out) / limit
        out = [out[int(i * step)] for i in range(limit)]
    return out


def edits(text):
    """Versions of text with errors: a function with a wrong result, a name spelled wrong, a missing brace, and
    the end of the file cut off."""
    out = [text + "\nfunc brokenOne() int {\n\treturn \"x\" + undefinedName\n}\n"]
    names = re.findall(r"\b([a-z][A-Za-z0-9_]{3,})\(", text)
    if names:
        n = names[len(names) // 2]
        i = text.rfind(n + "(")
        out.append(text[:i] + n + "Typo" + text[i + len(n):])
    i = text.find("{\n")
    if i >= 0:
        out.append(text[:i] + text[i + 1:])
    out.append(text[:len(text) * 2 // 3])
    return out


def norm(method, r):
    """Makes an answer comparable: completion items in a fixed order (the Go server sorts them by name only)."""
    if method == "textDocument/completion" and isinstance(r.get("result"), list):
        r = {"result": sorted(r["result"], key=lambda x: json.dumps(x, sort_keys=True))}
    return json.dumps(r, sort_keys=True)


def main():
    args = sys.argv[1:]
    nplaces, ncompl, edit = 60, 6, False
    while args and args[0].startswith("-"):
        if args[0] == "-edit":
            edit, args = True, args[1:]
        elif args[0] == "-n":
            nplaces, args = int(args[1]), args[2:]
        elif args[0] == "-c":
            ncompl, args = int(args[1]), args[2:]
        else:
            sys.exit(__doc__)
    if len(args) < 3:
        sys.exit(__doc__)
    servers = [Server([args[0]]), Server([args[1]])]
    for s in servers:
        s.request("initialize", {"processId": None, "rootUri": None, "capabilities": {}})
        s.notify("initialized", {})
    total = differ = 0
    for f in args[2:]:
        path = os.path.abspath(f)
        text = open(path, encoding="utf-8").read()
        u = uri(path)
        doc = {"uri": u}
        for s in servers:
            s.diags = {}
            s.notify("textDocument/didOpen", {"textDocument": {"uri": u, "languageId": "cgr", "version": 1, "text": text}})
        questions = [("textDocument/documentSymbol", {"textDocument": doc}),
                     ("textDocument/formatting", {"textDocument": doc, "options": {"tabSize": 4, "insertSpaces": False}}),
                     ("textDocument/codeLens", {"textDocument": doc})]
        ps = places(text, nplaces)
        for i, (line, ch) in enumerate(ps):
            pos = {"textDocument": doc, "position": {"line": line, "character": ch}}
            for m in ["textDocument/hover", "textDocument/definition", "textDocument/documentHighlight",
                      "textDocument/prepareRename"]:
                questions.append((m, pos))
            questions.append(("textDocument/references", dict(pos, context={"includeDeclaration": i % 2 == 0})))
            if i % 7 == 0:
                questions.append(("textDocument/rename", dict(pos, newName="renamed" if i % 3 else "9bad")))
        if ncompl > 0 and ps:
            step = max(1, len(ps) // ncompl)
            for line, ch in ps[::step][:ncompl]:
                questions.append(("textDocument/completion", {"textDocument": doc, "position": {"line": line, "character": ch}}))
        bad = 0
        for m, p in questions:
            a, b = [norm(m, s.request(m, p)) for s in servers]
            total += 1
            if a != b:
                bad += 1
                if bad <= 5:
                    print("%s: %s %s\n  go:  %s\n  cgr: %s" % (f, m, json.dumps(p.get("position")), a[:600], b[:600]))
        for s in servers:
            s.settle(u)
        da, db = [json.dumps(s.diags, sort_keys=True) for s in servers]
        total += 1
        if da != db:
            bad += 1
            print("%s: diagnostics\n  go:  %s\n  cgr: %s" % (f, da[:1500], db[:1500]))
        if edit:
            for version, changed in enumerate(edits(text), 2):
                for s in servers:
                    s.diags = {}
                    s.notify("textDocument/didChange", {"textDocument": {"uri": u, "version": version},
                                                        "contentChanges": [{"text": changed}]})
                for s in servers:
                    s.settle(u)
                da, db = [json.dumps(s.diags, sort_keys=True) for s in servers]
                total += 1
                if da != db:
                    bad += 1
                    print("%s: diagnostics after change %d\n  go:  %s\n  cgr: %s" % (f, version, da[:1500], db[:1500]))
                for line, ch in places(changed, 8):
                    for m in ["textDocument/hover", "textDocument/definition", "textDocument/references"]:
                        p = {"textDocument": doc, "position": {"line": line, "character": ch}, "context": {"includeDeclaration": True}}
                        a, b = [norm(m, s.request(m, p)) for s in servers]
                        total += 1
                        if a != b:
                            bad += 1
                            print("%s: %s after change %d %s\n  go:  %s\n  cgr: %s" % (f, m, version, json.dumps(p["position"]), a[:600], b[:600]))
        for s in servers:
            s.notify("textDocument/didClose", {"textDocument": doc})
        if bad:
            differ += bad
            print("differs: %s (%d)" % (f, bad))
        print("%s: %d questions" % (f, len(questions)), file=sys.stderr)
    for s in servers:
        s.close()
    print("%d answers: %d the same, %d different" % (total, total - differ, differ))


main()
