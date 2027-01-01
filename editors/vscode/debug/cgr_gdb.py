# cgr_gdb.py: shows the values of a cgr program in gdb as cgr values. cgrc embeds it (cgrc gdb-script writes it), since
# it follows the C names that cgrc generates. The debug adapter of the VS Code extension (src/debugAdapter.js) loads it
# with `source` and calls its commands; they print one line of JSON.
#
#   cgr-locals                 the variables of the selected frame: [{name, value, type, expr, expandable}]
#   cgr-children EXPR          the fields, elements or entries of the value of the C expression EXPR
#   cgr-eval TEXT              a cgr expression (x, p.name, a[2], m["key"]) in the selected frame: one item
#   cgr-panic                  the message of the panic the program stopped in (in cgr_panic)
#   cgr-set JSON               {"name": TEXT, "value": V}: gives the variable, field or element TEXT (as cgr-eval) the
#                              value V, written as in cgr (42, 1.5, true, 'x', "text"); then the item as cgr-eval
#
# A program built with cgrc -g keeps the cgr names in its C names: a variable x is v_x_<n> (a captured variable that
# can change lives in a cell, v__hcell<k>_x_<n>; n counts within the function), a field f is f_f, a struct P is
# cgr_S_P, a function f is cgr_fn_f (in a module with the tag of the module first: cgr_fn_s_strings__upper). Every object starts with a header whose tid indexes cgr_types, the table with the name of its type.

import ast
import gdb
import json
import re

MAX_STRING = 2000      # characters of a string that are shown
MAX_CHILDREN = 1000    # elements of an array or map that can be expanded
SUMMARY = 100          # the length of a summary of a struct or array

PRIMITIVES = {"int": "int64_t", "uint": "uint64_t", "float": "double", "bool": "_Bool", "byte": "uint8_t",
              "char": "int32_t"}


def ev(expr):
    """gdb.parse_and_eval, with the expression in the error (it ends up in the log of the debug adapter)."""
    try:
        return gdb.parse_and_eval(expr)
    except gdb.error as e:
        raise gdb.error("%s (in %s)" % (e, expr))


_bool = []


def bool_ctype():
    """The C type of a bool: _Bool, or unsigned char (the same size) where gdb does not know _Bool (MinGW gcc leaves it
    out of the debug info of a program that has no _Bool variable)."""
    if not _bool:
        try:
            gdb.lookup_type("_Bool")
            gdb.parse_and_eval("(_Bool)0")
            _bool.append("_Bool")
        except gdb.error:
            _bool.append("unsigned char")
    return _bool[0]


def _t(name):
    return gdb.lookup_type(name)


_tcache = {}


def type_of_tid(tid):
    """(cgr name, C type name) of the object type with this number."""
    if tid in _tcache:
        return _tcache[tid]
    entry = ev("cgr_types")[tid]
    name = entry["name"].string() if int(entry["name"]) else "?"
    try:  # the table of C names that cgrc writes for the debugger
        sym = ev("cgr_type_cnames")[tid].string() + "_type"
    except gdb.error:  # (a program of an older cgrc: the symbol at the address of the type)
        sym = gdb.execute("info symbol %d" % int(entry), to_string=True).split(" ")[0]
    cname = sym[:-5] if sym.endswith("_type") else ""
    if cname == "cgr_string":
        cname = "cgr_str"
    elif int(entry["arr"]) in (1, 2):
        cname = "cgr_arr"
    elif int(entry["arr"]) in (3, 4):
        cname = "cgr_chan"
    elif int(entry["arr"]) in (5, 6):
        cname = "cgr_link"
    _tcache[tid] = (name, cname, sym)
    return _tcache[tid]


def tid_of(ptr):
    return int(ptr.cast(_t("cgr_header").pointer()).dereference()["tid"])


def object_expr(expr, ptr):
    """The C expression of an object with its own C type (for void * and cgr_header *)."""
    if int(ptr) == 0:
        return None, None
    name, cname, _ = type_of_tid(tid_of(ptr))
    if not cname:
        return None, None
    e = "((%s *)(%s))" % (cname, expr)
    return e, ev(e)


def pointee(v):
    t = v.type.strip_typedefs()
    if t.code != gdb.TYPE_CODE_PTR:
        return None
    return t.target().strip_typedefs().tag or t.target().strip_typedefs().name or ""


def read_string(v):
    n = int(v["size"])
    if n == 0:
        return ""
    data = gdb.selected_inferior().read_memory(int(v["data"]), min(n, MAX_STRING * 4)).tobytes()
    s = data.decode("utf-8", "replace")
    if len(s) > MAX_STRING:
        s = s[:MAX_STRING] + "…"
    return s


def quote(s):
    return json.dumps(s, ensure_ascii=False)


def show_char(c):
    if 32 <= c < 0x110000 and c != 0x7f:
        try:
            ch = chr(c)
            if ch == "'":
                return "'\\''"
            return "'%s'" % ch
        except ValueError:
            pass
    return "%d" % c


# ---------- arrays ----------

def array_info(arr):
    """(cgr type name, element kind, element C type, refs)"""
    tid = int(arr["h"]["tid"])
    name, _, sym = type_of_tid(tid)
    entry = ev("cgr_types")[tid]
    refs = int(entry["arr"]) == 2
    elem = name[2:] if name.startswith("[]") else "?"
    ctype = None
    if not refs:
        if elem in PRIMITIVES:
            ctype = bool_ctype() if elem == "bool" else PRIMITIVES[elem]
        else:  # cgr_Arr<n>_<mangled element>_type: the element is cgr_<mangled element> (an Option<int>, ...)
            m = re.match(r"cgr_Arr(\d+)_(.*)_type$", sym)
            if m:
                inner = m.group(2)[:int(m.group(1))]
                # a primitive struct is mangled S<prefix><name>, its C type is cgr_S_<prefix><name>
                ctype = "cgr_S_" + inner[1:] if inner.startswith("S") else "cgr_" + inner
    return name, elem, ctype, refs


def array_element(expr, arr, i):
    name, elem, ctype, refs = array_info(arr)
    if refs:
        e = "((cgr_header **)(%s)->data)[%d]" % (expr, i)
        ptr = ev(e)
        oe, ov = object_expr(e, ptr)
        if oe is None:
            return e, ptr, elem
        return oe, ov, elem
    if ctype is None:
        return None, None, elem
    e = "((%s *)(%s)->data)[%d]" % (ctype, expr, i)
    return e, ev(e), elem


# ---------- describing a value ----------

class Item:
    def __init__(self, name, value, typ, expr=None, expandable=False):
        self.name, self.value, self.type, self.expr, self.expandable = name, value, typ, expr, expandable

    def json(self):
        return {"name": self.name, "value": self.value, "type": self.type, "expr": self.expr or "",
                "expandable": bool(self.expandable and self.expr)}


def scalar(v):
    t = v.type.strip_typedefs()
    tn = (v.type.unqualified().name or "")
    if t.code == gdb.TYPE_CODE_BOOL or tn in ("bool", "_Bool"):
        return ("true" if int(v) else "false"), "bool"
    if t.code == gdb.TYPE_CODE_FLT:
        f = float(v)
        s = repr(f)
        if s.endswith(".0"):
            s = s[:-2]
        return s, "float"
    if tn == "int32_t":
        return show_char(int(v)), "char"
    if tn == "uint8_t" or (t.code == gdb.TYPE_CODE_INT and t.sizeof == 1):
        return "%d" % int(v), "byte"
    if tn == "uint64_t":
        return "%d" % (int(v) & 0xFFFFFFFFFFFFFFFF), "uint"
    if t.code in (gdb.TYPE_CODE_INT, gdb.TYPE_CODE_ENUM):
        return "%d" % int(v), "int"
    return None, None


def describe(expr, v, depth=0):
    """(summary, cgr type, expandable, expression for the children)"""
    s, typ = scalar(v)
    if s is not None:
        return s, typ, False, expr
    t = v.type.strip_typedefs()
    if t.code == gdb.TYPE_CODE_STRUCT:
        tag = t.tag or t.name or ""
        names = [f.name for f in t.fields()]
        if "has" in names and "v" in names:  # Option<value>: {has, v}
            if not int(v["has"]):
                return "None", "Option", False, expr
            inner, it, exp, _ = describe("(%s).v" % expr, v["v"], depth + 1)
            return "Some(%s)" % inner, "Option<%s>" % it, False, expr
        if "f_ok" in names and not tag.startswith("cgr_S_"):  # a Result as a value
            return describe_result(expr, v, depth, ".")
        if tag.startswith("cgr_S_") and depth < 4:  # a primitive (a struct as a value): its fields
            parts = []
            for n in names:
                if n.startswith("f_"):
                    fs, _, _, _ = describe("(%s).%s" % (expr, n), v[n], depth + 1)
                    parts.append("%s:%s" % (n[2:], fs))
            return "{%s}" % " ".join(parts), tag.split("__")[-1].replace("cgr_S_", ""), False, expr
        return "{...}", tag, False, expr
    if t.code != gdb.TYPE_CODE_PTR:
        return str(v), "", False, expr
    target = pointee(v)
    if int(v) == 0:
        return "None", "", False, expr
    if target in ("void", "cgr_header", "") or target is None:
        oe, ov = object_expr(expr, v)
        if oe is None:
            return "?", "", False, expr
        return describe(oe, ov, depth)
    if target == "cgr_str":
        return quote(read_string(v.dereference())), "string", False, expr
    if target == "cgr_arr":
        return describe_array(expr, v, depth)
    if target in ("cgr_chan", "cgr_link"):
        name, _, _ = type_of_tid(tid_of(v))
        return "%s (%d waiting)" % (name, int(v.dereference()["count"]) if target == "cgr_chan" else 0), name, False, expr
    if target == "cgr_fnobj":
        return "func", "func", False, expr
    if target.startswith("cgr_Res"):
        return describe_result(expr, v, depth, "->")
    if target.startswith("cgr_S_"):
        return describe_struct(expr, v, depth)
    return "?", target, False, expr


def describe_result(expr, v, depth, arrow):
    t = v.type.strip_typedefs()
    st = t.target() if t.code == gdb.TYPE_CODE_PTR else t
    names = [f.name for f in st.strip_typedefs().fields()]
    if int(v["f_ok"]):
        if "f_okv" not in names:
            return "Ok", "Result", False, expr
        s, it, _, _ = describe("(%s)%sf_okv" % (expr, arrow), v["f_okv"], depth + 1)
        return "Ok(%s)" % s, "Result", True, expr
    s, it, _, _ = describe("(%s)%sf_errv" % (expr, arrow), v["f_errv"], depth + 1)
    return "Err(%s)" % s, "Result", True, expr


def struct_kind(v):
    name, cname, _ = type_of_tid(tid_of(v))
    st = v.type.strip_typedefs().target().strip_typedefs()
    fields = field_names(st)
    if name.startswith("map<"):
        return "map", name, fields
    if name.startswith("set<"):
        return "set", name, fields
    if name.startswith("("):  # a tuple: fields e0, e1, ...
        return "tuple", name, fields
    if "f__tag" in fields:
        return "enum", name, fields
    if "0cell" in (st.tag or ""):
        return "cell", name, fields
    if "0closure" in (st.tag or ""):
        return "closure", name, fields
    return "struct", name, fields


def field_names(st):
    """The names of the fields of struct type st, also those in an anonymous union or struct (the variants of an
    enum share their memory that way); v[name] finds those too."""
    names = []
    for f in st.fields():
        if f.name:
            names.append(f.name)
        else:
            names.extend(field_names(f.type.strip_typedefs()))
    return names


def describe_struct(expr, v, depth):
    kind, name, fields = struct_kind(v)
    if kind == "cell":
        return describe("(%s)->f_v" % expr, v["f_v"], depth)
    if kind == "closure":
        return "func", "func", False, expr
    if kind == "tuple":
        if depth > 1:
            return "(...)", name, True, expr
        parts = [describe("(%s)->%s" % (expr, f), v[f], depth + 1)[0] for f in fields if f.startswith("f_e")]
        return "(" + ", ".join(parts) + ")", name, True, expr
    kids = children(expr, v, limit=12 if depth == 0 else 0)
    if kind == "map":
        n = int(v["f_n"]) if "f_n" in fields else len(kids)
        if depth > 0:
            return "%s (%d)" % (name, n), name, True, expr
        body = ", ".join("%s: %s" % (k.name.strip("[]"), k.value) for k in kids)
        return shorten("{" + body + "}", n, len(kids)), name, True, expr
    if kind == "set":
        n = int(v["f_n"]) if "f_n" in fields else len(kids)
        if depth > 0:
            return "%s (%d)" % (name, n), name, True, expr
        return shorten("{" + ", ".join(k.value for k in kids) + "}", n, len(kids)), name, True, expr
    if kind == "enum":
        tag = int(v["f__tag"])
        variant = variant_name(v, tag)
        if not kids:
            return variant, name, False, expr
        if depth > 0:
            return variant + "(...)", name, True, expr
        return "%s(%s)" % (variant, ", ".join(k.value for k in kids)), name, True, expr
    if depth > 0:
        return name + "{...}", name, True, expr
    body = ", ".join("%s: %s" % (k.name, k.value) for k in kids)
    return shorten(name + "{" + body + "}", 0, 0), name, True, expr


def shorten(s, n, shown):
    if len(s) > SUMMARY:
        s = s[:SUMMARY - 1] + "…"
    return s


def variant_name(v, tag):
    st = v.type.strip_typedefs().target().strip_typedefs()
    try:
        names = ev("%s_variants" % st.tag)
        return names[tag].string()
    except gdb.error:
        return "#%d" % tag


def describe_array(expr, v, depth):
    a = v.dereference()
    n = int(a["len"])
    name, elem, ctype, refs = array_info(a)
    if depth > 1:
        return "%s (%d)" % (name, n), name, n > 0, expr
    if name == "[]byte" and n:
        data = gdb.selected_inferior().read_memory(int(a["data"]), min(n, 32)).tobytes()
        s = "[" + " ".join(str(b) for b in data) + (" …" if n > 32 else "") + "]"
        return s, name, True, expr
    parts = []
    shown = 10 if depth == 0 else 5
    for i in range(min(n, shown)):
        e, ev, _ = array_element(expr, a, i)
        if e is None:
            parts.append("?")
            continue
        s, _, _, _ = describe(e, ev, depth + 1)
        parts.append(s)
    s = "[" + ", ".join(parts) + (", …" if n > shown else "") + "]"
    return shorten(s, n, shown), name, n > 0, expr


def children(expr, v, limit=MAX_CHILDREN):
    """The parts of a value: fields of a struct, elements of an array, entries of a map, the value of Ok/Err/Some."""
    out = []
    t = v.type.strip_typedefs()
    if t.code == gdb.TYPE_CODE_PTR and int(v) != 0:
        target = pointee(v)
        if target in ("void", "cgr_header", ""):
            oe, ov = object_expr(expr, v)
            return children(oe, ov, limit) if oe else []
        if target == "cgr_arr":
            a = v.dereference()
            n = int(a["len"])
            for i in range(min(n, limit)):
                e, ev, elem = array_element(expr, a, i)
                if e is None:
                    continue
                s, it, exp, ce = describe(e, ev, 1)
                out.append(Item("[%d]" % i, s, it, ce, exp))
            return out
        if target.startswith("cgr_Res"):
            return result_children(expr, v, "->")
        if target.startswith("cgr_S_"):
            kind, name, fields = struct_kind(v)
            if kind == "cell":
                return children("(%s)->f_v" % expr, v["f_v"], limit)
            if kind == "map":
                return map_children(expr, v, limit)
            if kind == "set":
                return set_children(expr, v, limit)
            if kind == "enum":
                tag = int(v["f__tag"])
                prefix = "f__%s_" % variant_name(v, tag)
                for f in fields:
                    if f.startswith(prefix):
                        e = "(%s)->%s" % (expr, f)
                        fv = v[f]
                        ft = fv.type.strip_typedefs()
                        if ft.code == gdb.TYPE_CODE_STRUCT and "has" in [x.name for x in ft.fields()] and \
                                "v" in [x.name for x in ft.fields()]:  # (some fields are kept as an Option)
                            e, fv = "(%s).v" % e, fv["v"]
                        s, it, exp, ce = describe(e, fv, 1)
                        out.append(Item(f[len(prefix):], s, it, ce, exp))
                return out
            if kind == "closure":
                return []
            if kind == "tuple":
                for f in fields:
                    if f.startswith("f_e"):
                        e = "(%s)->%s" % (expr, f)
                        s, it, exp, ce = describe(e, v[f], 1)
                        out.append(Item(f[3:], s, it, ce, exp))
                return out
            for f in fields:
                if not f.startswith("f_"):
                    continue
                e = "(%s)->%s" % (expr, f)
                s, it, exp, ce = describe(e, v[f], 1)
                out.append(Item(f[2:], s, it, ce, exp))
            return out
    if t.code == gdb.TYPE_CODE_STRUCT:
        names = [f.name for f in t.fields()]
        if "has" in names and "v" in names and int(v["has"]):
            s, it, exp, ce = describe("(%s).v" % expr, v["v"], 1)
            return [Item("value", s, it, ce, exp)]
        if "f_ok" in names:
            return result_children(expr, v, ".")
    return out


def result_children(expr, v, arrow):
    if int(v["f_ok"]):
        try:
            fv = v["f_okv"]
        except gdb.error:
            return []
        s, it, exp, ce = describe("(%s)%sf_okv" % (expr, arrow), fv, 1)
        return [Item("Ok", s, it, ce, exp)]
    s, it, exp, ce = describe("(%s)%sf_errv" % (expr, arrow), v["f_errv"], 1)
    return [Item("Err", s, it, ce, exp)]


def map_children(expr, v, limit):
    out = []
    ks, vs = v["f_ks"], v["f_vs"]
    dead = v["f_dead"] if "f_dead" in [f.name for f in v.type.strip_typedefs().target().strip_typedefs().fields()] else None
    n = int(ks.dereference()["len"])
    kexpr, vexpr = "(%s)->f_ks" % expr, "(%s)->f_vs" % expr
    for i in range(n):
        if len(out) >= limit:
            break
        if dead is not None and int(dead) != 0 and int(dead.dereference()["len"]) > i:
            if int(ev("((%s *)(%s)->f_dead->data)[%d]" % (bool_ctype(), expr, i))):
                continue
        ke, kv, _ = array_element(kexpr, ks.dereference(), i)
        ve, vv, _ = array_element(vexpr, vs.dereference(), i)
        if ke is None or ve is None:
            continue
        k, _, _, _ = describe(ke, kv, 1)
        s, it, exp, ce = describe(ve, vv, 1)
        out.append(Item("[%s]" % k, s, it, ce, exp))
    return out


def set_children(expr, v, limit):
    out = []
    ks, dead = v["f_ks"], v["f_dead"]
    n = int(ks.dereference()["len"]) if int(ks) != 0 else 0
    kexpr = "(%s)->f_ks" % expr
    for i in range(n):
        if len(out) >= limit:
            break
        if int(dead) != 0 and int(dead.dereference()["len"]) > i:
            if int(ev("((%s *)(%s)->f_dead->data)[%d]" % (bool_ctype(), expr, i))):
                continue
        ke, kv, _ = array_element(kexpr, ks.dereference(), i)
        if ke is None:
            continue
        s, it, exp, ce = describe(ke, kv, 1)
        out.append(Item("[%d]" % len(out), s, it, ce, exp))
    return out


# ---------- the variables of a frame ----------

VAR = re.compile(r"^v_(.+)_(\d+)$")
CELL = re.compile(r"^_hcell\d+_(.+)$")


def frame_vars(frame):
    """(cgr name, C name, symbol) of the variables in scope, innermost first, without those not declared yet."""
    try:
        block = frame.block()
    except RuntimeError:
        return []
    line = frame.find_sal().line
    seen = set()
    out = []
    while block is not None:
        for sym in block:
            if not (sym.is_variable or sym.is_argument):
                continue
            m = VAR.match(sym.name)
            if not m:
                continue
            name = m.group(1)
            c = CELL.match(name)
            if c:
                name = c.group(1)
            elif name.startswith("_h"):  # made by the compiler
                continue
            if name in seen:
                continue
            if not sym.is_argument and sym.line >= line:  # declared on this line or later: not set yet
                continue
            seen.add(name)
            out.append((name, sym.name, sym))
        if block.function is not None:
            break
        block = block.superblock
    # parameters, then in the order of the source (on one line: in the order of declaring, the number in the C name)
    out.sort(key=lambda v: (not v[2].is_argument, v[2].line, int(VAR.match(v[1]).group(2))))
    return out


def item_for(name, cexpr, frame):
    v = frame.read_var(cexpr) if VAR.match(cexpr) else ev(cexpr)
    s, typ, exp, ce = describe(cexpr, v)
    return Item(name, s, typ, ce, exp)


def safe(f):
    def run(arg, from_tty):
        try:
            print(json.dumps(f(arg), ensure_ascii=False))
        except Exception as e:  # (a value that cannot be read yet, or memory that is gone)
            print(json.dumps({"error": str(e)}))
    return run


class Locals(gdb.Command):
    def __init__(self):
        super().__init__("cgr-locals", gdb.COMMAND_DATA)

    def invoke(self, arg, from_tty):
        def run(_):
            frame = gdb.selected_frame()
            out = []
            for name, cname, sym in frame_vars(frame):
                try:
                    out.append(item_for(name, cname, frame).json())
                except Exception as e:
                    out.append(Item(name, "<%s>" % e, "").json())
            return out
        safe(run)(arg, from_tty)


class Children(gdb.Command):
    def __init__(self):
        super().__init__("cgr-children", gdb.COMMAND_DATA)

    def invoke(self, arg, from_tty):
        safe(lambda a: [i.json() for i in children(a, ev(a))])(arg, from_tty)


TOKEN = re.compile(r'\s*(?:(\.)\s*([A-Za-z_]\w*|\d+)|\[\s*(-?\d+|"(?:[^"\\]|\\.)*")\s*\])')


def evaluate(text):
    text = text.strip()
    m = re.match(r"[A-Za-z_]\w*", text)
    if not m:
        raise gdb.error("only names, fields and elements can be shown: p, p.name, a[0], m[\"key\"]")
    frame = gdb.selected_frame()
    found = [v for v in frame_vars(frame) if v[0] == m.group(0)]
    if not found:
        raise gdb.error("no variable %s here" % m.group(0))
    item = item_for(found[0][0], found[0][1], frame)
    pos = m.end()
    while pos < len(text):
        t = TOKEN.match(text, pos)
        if not t:
            raise gdb.error("cannot show %s" % text)
        pos = t.end()
        want = t.group(2) if t.group(1) else "[%s]" % t.group(3)
        if not item.expr:
            raise gdb.error("%s has no parts" % item.name)
        kids = children(item.expr, ev(item.expr))
        match = [k for k in kids if k.name == want or (want == "[%s]" % t.group(3) and k.name == want)]
        if not match:
            raise gdb.error("no %s in %s" % (want, item.name))
        item = match[0]
    item.name = text
    return item.json()


class Eval(gdb.Command):
    def __init__(self):
        super().__init__("cgr-eval", gdb.COMMAND_DATA)

    def invoke(self, arg, from_tty):
        safe(evaluate)(arg, from_tty)


class Panic(gdb.Command):
    def __init__(self):
        super().__init__("cgr-panic", gdb.COMMAND_DATA)

    def invoke(self, arg, from_tty):
        def run(_):
            f = gdb.newest_frame()
            while f is not None:
                if f.name() in ("cgr_panic", "cgr_panic_str"):
                    try:
                        v = f.read_var("msg")
                        return {"message": v.string()}
                    except Exception:
                        try:
                            return {"message": read_string(f.read_var("s").dereference())}
                        except Exception:
                            return {"message": "panic"}
                f = f.older()
            return {"message": ""}
        safe(run)(arg, from_tty)


# ---------- changing a value ----------

SLOT_CAST = re.compile(r"^\(\((cgr_\w+) \*\)\((.+)\)\)$")             # ((cgr_str *)(E)): an object seen with its type
SLOT_ELEM = re.compile(r"^\(\((.+?)\s*\*\)\((.+)\)->data\)\[(\d+)\]$")  # ((T *)(A)->data)[i]: an element of A
SLOT_FIELD = re.compile(r"^\((.+)\)->f_\w+$")                            # (O)->f_x: a field of O
SLOT_NAME = re.compile(r"^[A-Za-z_]\w*$")                                # a variable


def slot_of(expr):
    """(the C lvalue of the value of item expression expr, the object it is part of: None for a variable, "" unknown)"""
    m = SLOT_CAST.match(expr)
    if m:
        expr = m.group(2)
    m = SLOT_ELEM.match(expr)
    if m:
        return expr, m.group(2)
    m = SLOT_FIELD.match(expr)
    if m:
        return expr, m.group(1)
    if SLOT_NAME.match(expr):
        return expr, None
    return expr, ""


def cgr_literal(text, typ):
    """The value of the cgr literal text for a value of type typ: an int, a float or bytes (a string)."""
    t = text.strip()
    if typ == "bool":
        if t not in ("true", "false"):
            raise gdb.error("a bool is true or false")
        return 1 if t == "true" else 0
    if typ == "string":
        if len(t) >= 2 and t[0] == t[-1] == "`":
            return t[1:-1].encode("utf-8")
        if len(t) >= 2 and t[0] == t[-1] == '"':
            try:
                return ast.literal_eval(t).encode("utf-8", "surrogatepass")
            except (ValueError, SyntaxError):
                pass
        raise gdb.error('a string is written in quotes: "text" (or `text`)')
    if typ == "char":
        if len(t) >= 3 and t[0] == t[-1] == "'":
            try:
                c = ast.literal_eval(t)
                if len(c) == 1:
                    return ord(c)
            except (ValueError, SyntaxError):
                pass
        raise gdb.error("a char is written in quotes: 'x'")
    if typ == "float":
        try:
            return float(t.replace("_", ""))
        except ValueError:
            raise gdb.error("%s is not a number" % t)
    try:
        n = int(t.replace("_", ""), 0)
    except ValueError:
        raise gdb.error("%s is not a whole number" % t)
    if typ == "int" and not -2**63 <= n < 2**63:
        raise gdb.error("%s does not fit in an int" % t)
    if typ in ("uint", "byte") and n < 0:
        raise gdb.error("a %s is not negative" % typ)
    if typ == "uint" and n >= 2**64:
        raise gdb.error("%s does not fit in a uint" % t)
    if typ == "byte" and n > 255:
        raise gdb.error("a byte is at most 255")
    return n


def debug_call(expr):
    try:
        return ev(expr)
    except gdb.error as e:
        if "cgr_debug_" in str(e):
            raise gdb.error("strings can be changed in programs built with cgrc -g of cgr 0.9.9 or newer")
        raise


def set_value(arg):
    a = json.loads(arg)
    name, text = a["name"], a["value"]
    item = evaluate(name)
    typ = item["type"]
    if typ not in ("int", "uint", "byte", "float", "bool", "char", "string"):
        raise gdb.error("a value of type %s cannot be changed here; only numbers, bools, chars and strings"
                        % (typ or "?"))
    value = cgr_literal(text, typ)
    slot, owner = slot_of(item["expr"])
    if typ == "string":
        if owner == "":
            raise gdb.error("this string cannot be changed here")
        buf = int(ev("(char *)malloc(%d)" % max(len(value), 1)))
        if not buf:
            raise gdb.error("no memory in the program")
        try:
            if value:
                gdb.selected_inferior().write_memory(buf, value)
            s = int(debug_call("cgr_debug_string((const char *)%d, %d)" % (buf, len(value))))
        finally:
            ev("(void)free((void *)%d)" % buf)
        r = int(debug_call("cgr_debug_store((void *)(%s), (void **)&(%s), (void *)%d)" % (owner or "0", slot, s)))
        if r == 1:
            raise gdb.error("%s is part of a constant, which cannot change" % name)
        if r != 0:
            raise gdb.error("this string cannot be changed here")
    else:
        if owner and int(debug_call("cgr_debug_frozen((void *)(%s))" % owner)):
            raise gdb.error("%s is part of a constant, which cannot change" % name)
        ev("%s = %s" % (slot, repr(value)))
    return evaluate(name)


class Set(gdb.Command):
    def __init__(self):
        super().__init__("cgr-set", gdb.COMMAND_DATA)

    def invoke(self, arg, from_tty):
        safe(set_value)(arg, from_tty)


IDENT = re.compile(r'"(?:[^"\\]|\\.)*"|\b([A-Za-z_]\w*)((?:\.[A-Za-z_]\w*)*)')


class Cond(gdb.Command):
    """cgr-cond FILE:LINE EXPR: the condition of a breakpoint in C, with the variables of that line (x > 3 && p.n == 2)."""
    def __init__(self):
        super().__init__("cgr-cond", gdb.COMMAND_DATA)

    def invoke(self, arg, from_tty):
        def run(a):
            where, expr = a.split(" ", 1)
            sal = gdb.decode_line(where)[1][0]
            block = gdb.block_for_pc(sal.pc)
            names = {}
            while block is not None:
                for sym in block:
                    m = VAR.match(sym.name)
                    if m and (sym.is_variable or sym.is_argument):
                        name = m.group(1)
                        c = CELL.match(name)
                        cexpr = "(%s)->f_v" % sym.name if c else sym.name
                        name = c.group(1) if c else name
                        if name not in names and not name.startswith("_h"):
                            names[name] = cexpr
                if block.function is not None:
                    break
                block = block.superblock

            def repl(m):
                if m.group(1) is None or m.group(1) not in names:
                    if m.group(1) in ("true", "false"):
                        return "(" + ("1" if m.group(1) == "true" else "0") + ")"
                    return m.group(0)
                out = names[m.group(1)]
                for f in m.group(2).split(".")[1:]:
                    out = "(%s)->f_%s" % (out, f)
                return out
            return {"c": IDENT.sub(repl, expr)}
        safe(run)(arg, from_tty)


Locals()
Children()
Cond()
Eval()
Panic()
Set()
