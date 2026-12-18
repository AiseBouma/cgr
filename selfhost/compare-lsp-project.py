#!/usr/bin/env python3
"""compare-lsp-project.py runs both language servers (see compare-lsp.py) on a copy of testdata/lsp, a project with a
folder module and a module of its own, through a session of an editor: a new file of the folder module that is not
saved, used by the main program; errors in it and in another module; a file the program does not import; closing a
file. It compares the diagnostics after every step and the answers at every name.

    compare-lsp-project.py cgrc scgrc"""

import json
import os
import shutil
import sys
import tempfile
import time

here = os.path.dirname(os.path.abspath(__file__))
if len(sys.argv) != 3:
    sys.exit(__doc__)
cgrc, scgrc = sys.argv[1], sys.argv[2]
sys.argv = [sys.argv[0]]
exec(open(os.path.join(here, "compare-lsp.py")).read().replace("\nmain()\n", "\n"))  # Server, uri, places, norm

tmp = tempfile.mkdtemp()
P = os.path.join(tmp, "proj") + "/"
shutil.copytree(os.path.join(here, "testdata/lsp"), P)
servers = [Server([cgrc]), Server([scgrc])]
differ = 0


def same(label, a, b):
    global differ
    if a != b:
        differ += 1
        print("DIFF %s\n  go:  %s\n  cgr: %s" % (label, a[:800], b[:800]))
    else:
        print("same", label)


def diags(label):
    same("diagnostics " + label, *[json.dumps(s.diags, sort_keys=True) for s in servers])


def opened(name, text):
    u = uri(P + name)
    for s in servers:
        s.diags = {}
        s.notify("textDocument/didOpen", {"textDocument": {"uri": u, "version": 1, "text": text}})
    for s in servers:
        s.settle(u)
    diags("after opening " + name)


def change(name, text, version):
    u = uri(P + name)
    for s in servers:
        s.diags = {}
        s.notify("textDocument/didChange", {"textDocument": {"uri": u, "version": version},
                                            "contentChanges": [{"text": text}]})
    for s in servers:
        s.settle(u)
    diags("after changing " + name)


def ask(name, text):
    global differ
    u = uri(P + name)
    n = 0
    for line, ch in places(text, 200):
        for m in ["textDocument/hover", "textDocument/definition", "textDocument/references", "textDocument/rename",
                  "textDocument/completion"]:
            p = {"textDocument": {"uri": u}, "position": {"line": line, "character": ch},
                 "context": {"includeDeclaration": True}, "newName": "nn"}
            a, b = [norm(m, s.request(m, p)) for s in servers]
            n += 1
            if a != b:
                differ += 1
                print("DIFF %s %s %d:%d\n  go:  %s\n  cgr: %s" % (name, m, line, ch, a[:600], b[:600]))
    print("asked %d questions in %s" % (n, name))


for s in servers:
    s.request("initialize", {"capabilities": {}})
main = open(P + "main.cgr").read()
opened("main.cgr", main)
ask("main.cgr", main)
# A new file of the folder module, not saved yet, that the main program uses.
newc = "// perimeter of c.\nfunc perimeter(c Circle) float {\n\treturn 2.0 * 3.14 * c.r\n}\n"
opened("shapes/c.cgr", newc)
main2 = main.replace("println(util.twice(3))", "println(util.twice(3))\n\tprintln(shapes.perimeter(c))")
change("main.cgr", main2, 2)
ask("main.cgr", main2)
ask("shapes/c.cgr", newc)
# An error in the unsaved file: reported in it, found by checking the main program.
change("shapes/c.cgr", newc.replace("c.r", "c.radius"), 2)
# A file the program does not import: checked as a module on its own.
lone = open(P + "lone.cgr").read()
opened("lone.cgr", lone)
ask("lone.cgr", lone)
# A module of the program with an error, opened: checked as part of the program.
util = open(P + "util.cgr").read()
opened("util.cgr", util.replace("n * 2", "n * \"2\""))
ask("util.cgr", util)
for s in servers:
    s.notify("textDocument/didClose", {"textDocument": {"uri": uri(P + "util.cgr")}})
time.sleep(1)
for s in servers:
    try:
        while True:
            s.take(0.3)
    except Exception:
        pass
diags("after closing util.cgr")
for s in servers:
    s.close()
shutil.rmtree(tmp)
print("%d different" % differ)
