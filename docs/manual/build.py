#!/usr/bin/env python3
"""Builds the manuals: the cgr Programmer's Manual (md/*.md), the cgr GUI Designer Manual (designer-md/*.md) and the
Getting Started guide of the release bundles (start-md/*.md), each md -> HTML -> PDF (two passes for TOC page numbers).

    python3 build.py              # all three
    python3 build.py cgr          # one of them
    python3 build.py designer
    python3 build.py start
"""
import base64, glob, html, json, os, re, sys, io
import markdown
from pypdf import PdfReader, PdfWriter
from playwright.sync_api import sync_playwright

ROOT = os.path.dirname(os.path.abspath(__file__))
VERSION = '0.9'  # the version of the language (VERSION in selfhost/pkgs.cgr), also that of the release
DATE = 'December 2026'

# ---------------------------------------------------------------- highlighter
KEYWORDS = set('''break case const continue default defer else enum extern false for func if import interface private range
return run select struct switch true type var worker'''.split())
BUILTIN_TYPES = set('int uint byte float bool char string chan link map Option Result'.split())
BUILTINS = set('Some None Ok Err make print println yield len'.split())
MODULES = set('base64 bigint conv csv embed fmt grid gzip slices hash heap http json math net os path random regexp sql sqlite strings testing text time url webview'.split())
TOKEN = re.compile(r'''(?P<com>//[^\n]*)|(?P<str>"""[\s\S]*?^\s*"""|"(?:\\.|[^"\\\n])*"|`(?:\\.|[^`\\\n])*`)|(?P<chr>'(?:\\.|[^'\\\n])+')
  |(?P<num>\b(?:0x[0-9a-fA-F_]+|0b[01_]+|\d[\d_]*(?:\.\d+)?(?:[eE][+-]?\d+)?)\b)|(?P<id>[A-Za-z_]\w*)|(?P<other>.)''',
                   re.X | re.S | re.M)


def highlight_cgr(src):
    out = []
    toks = list(TOKEN.finditer(src))
    for i, m in enumerate(toks):
        kind, text = m.lastgroup, m.group()
        e = html.escape(text)
        if kind == 'com':
            out.append(f'<span class="c">{e}</span>')
        elif kind in ('str', 'chr'):
            out.append(f'<span class="s">{e}</span>')
        elif kind == 'num':
            out.append(f'<span class="n">{e}</span>')
        elif kind == 'id':
            nxt = src[m.end():m.end() + 1]
            if text in KEYWORDS:
                out.append(f'<span class="k">{e}</span>')
            elif text in BUILTIN_TYPES:
                out.append(f'<span class="t">{e}</span>')
            elif text in BUILTINS:
                out.append(f'<span class="b">{e}</span>')
            elif text in MODULES and nxt == '.':
                out.append(f'<span class="m">{e}</span>')
            elif re.fullmatch(r'[A-Z][A-Z0-9_]+', text) and len(text) > 1:
                out.append(f'<span class="cn">{e}</span>')
            elif text[0].isupper():
                out.append(f'<span class="t">{e}</span>')
            elif nxt == '(':
                out.append(f'<span class="f">{e}</span>')
            else:
                out.append(e)
        else:
            out.append(e)
    return ''.join(out)


def highlight_sh(src):
    lines = []
    for ln in src.split('\n'):
        m = re.match(r'(.*?)(\s+#.*)?$', ln)
        code, com = m.group(1), m.group(2) or ''
        lines.append(html.escape(code) + (f'<span class="c">{html.escape(com)}</span>' if com else ''))
    return '\n'.join(lines)


def code_block(lang, src):
    src = src.rstrip('\n').expandtabs(4)
    if lang in ('cgr', 'cgr-program'):
        body = highlight_cgr(src)
    elif lang == 'sh':
        body = highlight_sh(src)
    else:
        body = html.escape(src)
    cls = 'program' if lang == 'cgr-program' else lang or 'text'
    label = '<div class="label">program</div>' if lang == 'cgr-program' else ''
    return f'<div class="code {cls}">{label}<pre>{body}</pre></div>'


# ---------------------------------------------------------------- API reference
# The API reference comes from the comments in the standard library: `cgrc doc -json` (CGRC: the compiler to use).
# Without a compiler at hand, the api.json that was made last time is used.
def load_api():
    import shutil, subprocess
    cgrc = os.environ.get('CGRC') or shutil.which('cgrc') or ('/tmp/cgrc' if os.path.exists('/tmp/cgrc') else None)
    if cgrc:
        out = subprocess.run([cgrc, 'doc', '-json'], capture_output=True, text=True, check=True).stdout
        open(f'{ROOT}/api.json', 'w').write(out)
    mods = json.load(open(f'{ROOT}/api.json'))
    return {name: m['entries'] for name, m in mods.items()}


API = load_api()
OPAQUE = {('heap', 'Heap'), ('http', 'FuncHandler'), ('json', 'Value'), ('net', 'Conn'), ('net', 'Listener'),
          ('net', 'UDPConn'), ('os', 'File'), ('random', 'Rng'), ('time', 'Time'), ('grid', 'Grid'), ('bigint', 'Int'), ('testing', 'T'), ('sql', 'DB')}
JSON_MAGIC = [
    ('func', 'func encode(x T) string', 'encode gives compact JSON text for a value of any type that can be JSON.'),
    ('func', 'func pretty(x T) string', 'pretty gives JSON text over several lines, indented with two spaces.'),
    ('func', 'func decode<T>(s string) Result<T, string>', 'decode reads JSON text as a value of type T. An error names the place: $.servers[2].port: expected a whole number, found a string.'),
    ('func', 'func toValue(x T) Value', 'toValue turns a value of any type that can be JSON into a json.Value.'),
    ('func', 'func fromValue<T>(v Value) Result<T, string>', 'fromValue reads a json.Value as a value of type T.'),
]


FMT_MAGIC = [
    ('func', 'func printf(format string, args ...)', 'printf writes the arguments formatted as the format says. The format must be a constant; the compiler checks every verb against its argument.'),
    ('func', 'func sprintf(format string, args ...) string', 'sprintf gives the formatted text as a string.'),
]


def inline_md(s):
    s = html.escape(s)
    s = re.sub(r'`([^`]+)`', r'<code>\1</code>', s)
    return s


def api_html(mod):
    entries = list(API[mod])
    parts = [f'<h2 class="ref" id="ref-{mod}">Reference: {mod}</h2>', '<div class="api">']
    for e in entries:
        sig = e['sig']
        if e['kind'] == 'type':
            name = re.match(r'type (\w+)', sig).group(1)
            if (mod, name) in OPAQUE:
                sig = re.sub(r'\{.*\}', '{ … }', sig, flags=re.S)
        doc = re.sub(r'\s+', ' ', e['doc']).strip()
        if doc.startswith('Written in C'):
            doc = ''
        parts.append('<div class="entry"><pre class="sig">' + highlight_cgr(sig.expandtabs(4)) + '</pre>' +
                     (f'<p>{inline_md(doc)}</p>' if doc else '') + '</div>')
    parts.append('</div>')
    return '\n'.join(parts)


# ---------------------------------------------------------------- markdown -> html
# Ids of headings: those written as {#id} in the sources of the book, and those made so far. A heading without an id of
# its own gets one from its text that is used nowhere else in the book (the toc extension only makes them unique
# within one file): "## Maps" in the tour must not take the id of the chapter "# Maps {#maps}", or the contents and
# the links would point at the tour.
EXPLICIT_IDS = set()
USED_IDS = set()


def unique_slug(value, separator):
    from markdown.extensions.toc import slugify
    base = slugify(value, separator)
    slug, n = base, 1
    while slug in EXPLICIT_IDS or slug in USED_IDS:
        n += 1
        slug = f'{base}{separator}{n}'
    USED_IDS.add(slug)
    return slug


def convert(src, blocks):
    def stash(m):
        blocks.append(code_block(m.group(1), m.group(2)))
        return f'\n\nXCODEBLOCKX{len(blocks) - 1}X\n\n'
    src = re.sub(r'^```([\w-]*)\n(.*?)^```\s*$', stash, src, flags=re.S | re.M)

    def api(m):
        blocks.append(api_html(m.group(1)))
        return f'\n\nXCODEBLOCKX{len(blocks) - 1}X\n\n'
    src = re.sub(r'^\{\{api:(\w+)\}\}\s*$', api, src, flags=re.M)

    def logo(m):  # {{logo:file.png}}: a logo at the right of the text that follows (embedded, the page has no base URL)
        data = base64.b64encode(open(f'{ROOT}/{m.group(1)}', 'rb').read()).decode()
        blocks.append(f'<img class="logo" src="data:image/png;base64,{data}" alt="">')
        return f'\n\nXCODEBLOCKX{len(blocks) - 1}X\n\n'
    src = re.sub(r'^\{\{logo:([\w.-]+)\}\}\s*$', logo, src, flags=re.M)

    def pic(m):  # {{pic:file.png}}: a picture at its own size (taken at twice the pixels, for print)
        from PIL import Image
        w = Image.open(f'{ROOT}/{m.group(1)}').size[0] // 2
        data = base64.b64encode(open(f'{ROOT}/{m.group(1)}', 'rb').read()).decode()
        blocks.append(f'<p class="pic"><img src="data:image/png;base64,{data}" alt="" style="width:{w}px"></p>')
        return f'\n\nXCODEBLOCKX{len(blocks) - 1}X\n\n'
    src = re.sub(r'^\{\{pic:([\w./-]+)\}\}\s*$', pic, src, flags=re.M)

    def shot(m):  # {{shot:file.png|caption}}: a screenshot across the page, with a caption
        data = base64.b64encode(open(f'{ROOT}/{m.group(1)}', 'rb').read()).decode()
        blocks.append(f'<figure class="shot"><img src="data:image/png;base64,{data}" alt=""><figcaption>{inline_md(m.group(2))}</figcaption></figure>')
        return f'\n\nXCODEBLOCKX{len(blocks) - 1}X\n\n'
    src = re.sub(r'^\{\{shot:([\w.-]+)\|(.*)\}\}\s*$', shot, src, flags=re.M)
    h = markdown.markdown(src, extensions=['tables', 'attr_list', 'toc', 'sane_lists'],
                          extension_configs={'toc': {'permalink': False, 'slugify': unique_slug}})
    h = re.sub(r'<p>XCODEBLOCKX(\d+)X</p>', lambda m: blocks[int(m.group(1))], h)
    return h


def build_body(book):
    blocks = []
    chunks = []
    files = sorted(glob.glob(f'{ROOT}/{book["dir"]}/*.md'))
    EXPLICIT_IDS.clear()
    USED_IDS.clear()
    for f in files:
        EXPLICIT_IDS.update(re.findall(r'\{#([\w-]+)\}', open(f).read()))
    for f in files:
        chunks.append(convert(open(f).read(), blocks))
    ids = re.findall(r'<h[1-6][^>]*\sid="([^"]+)"', '\n'.join(chunks))
    twice = sorted({i for i in ids if ids.count(i) > 1})
    if twice:
        print('WARNING: headings with the same id:', twice[:10], file=sys.stderr)
    body = '\n'.join(chunks)
    # Part headings get their own page
    body = re.sub(r'<h1 class="part"([^>]*)>(.*?)</h1>',
                  lambda m: f'<section class="partpage"><h1 class="part"{m.group(1)}>{part_title(m.group(2))}</h1></section>',
                  body)
    body = re.sub(r'<h1 id="mod-', '<h1 class="mod" id="mod-', body)
    # make sure every heading has an id
    n = [0]

    def ensure(m):
        attrs = m.group(2) or ''
        if 'id=' in attrs:
            return m.group(0)
        n[0] += 1
        return f'<h{m.group(1)} id="h-{n[0]}"{attrs}>'
    body = re.sub(r'<h([1-3])(\s[^>]*)?>', ensure, body)
    return body


def part_title(t):
    m = re.match(r'(Part [IVX]+) · (.*)', t)
    if m:
        return f'<span class="partno">{m.group(1)}</span><span class="partname">{m.group(2)}</span>'
    return f'<span class="partno">&nbsp;</span><span class="partname">{t}</span>'


def headings(body):
    """(level, id, text, is_part) for the TOC."""
    out = []
    for m in re.finditer(r'<h([12])([^>]*)>(.*?)</h\1>', body, re.S):
        attrs = m.group(2)
        hid = re.search(r'id="([^"]+)"', attrs).group(1)
        is_part = 'class="part"' in attrs
        if 'class="ref"' in attrs:
            continue
        text = html.unescape(re.sub(r'<[^>]+>', ' ', m.group(3)))
        text = re.sub(r'\s+', ' ', text).strip()
        if is_part:
            text = text.replace('Part ', 'Part ', 1)
        out.append((1 if is_part else int(m.group(1)) + 1, hid, text, is_part))
    return out


def toc_html(heads, pages):
    rows = []
    for lvl, hid, text, is_part in heads:
        pg = pages.get(hid, '')
        cls = 'part' if is_part else f'l{lvl}'
        if is_part:
            m = re.match(r'(Part [IVX]+) (.*)', text)
            text = f'{m.group(1)} · {m.group(2)}' if m else text
        rows.append(f'<a class="{cls}" href="#{hid}"><span class="tt">{html.escape(text)}</span>'
                    f'<span class="dots"></span><span class="pg">{pg}</span></a>')
    return '<section class="toc"><h1 class="tochead" id="contents">Contents</h1>' + '\n'.join(rows) + '</section>'


CSS = open(f'{ROOT}/style.css').read()


def page(body_html, extra='', title="cgr Programmer's Manual"):
    return f'''<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>{html.escape(title)}</title>
<style>{CSS}</style>{extra}</head><body>{body_html}</body></html>'''


def b64(file):
    return base64.b64encode(open(f'{ROOT}/{file}', 'rb').read()).decode()


def cover_html(book):
    return page(f'''<section class="cover">
<img class="cover-logo" src="data:image/png;base64,{b64(book['logo'])}" alt="">
<div class="cover-top">THE</div>
<div class="cover-title">cgr</div>
<div class="cover-sub">{book['sub']}</div>
<div class="cover-rule"></div>
<div class="cover-desc">{book['desc']}</div>
{book['art']()}
<div class="cover-foot">Version {VERSION} · {DATE}</div>
</section>''', extra='<style>@page { margin: 0 }</style>', title=book['title'])


BOOKS = {
    'cgr': dict(
        dir='md', out='cgr-manual.pdf', title="cgr Programmer's Manual", subject='The cgr programming language',
        logo='logo.png', sub='Programmer’s Manual',
        desc='A Go-like language that compiles to C.<br>No nil, no garbage collector — Option and Result, coroutines and '
             'workers.<br>For beginning and seasoned programmers: simple, and complete.',
        art=lambda: f'<pre class="cover-code">{highlight_cgr("func main() {" + chr(10) + "    println(" + chr(34) + "Hello, world!" + chr(34) + ")" + chr(10) + "}")}</pre>'),
    'designer': dict(
        dir='designer-md', out='cgr-designer-manual.pdf', title='cgr GUI Designer Manual',
        subject='cgr GUI Designer: designing the GUI of cgr desktop apps', logo='designer.png', sub='GUI Designer Manual',
        desc='Drag and drop the GUI of a cgr desktop app,<br>as in Delphi and Visual Basic — and write its handlers in '
             'cgr.<br>A companion to the cgr Programmer’s Manual.',
        art=lambda: f'<img class="cover-shot" src="data:image/png;base64,{b64("designer-window.png")}" alt="">'),
    'start': dict(
        dir='start-md', out='cgr-getting-started.pdf', title='cgr Getting Started',
        subject='Installing cgr, the cgr compiler and the cgr GUI Designer on Linux and Windows', logo='logo.png',
        sub='Getting Started',
        desc='Installing the C compiler, cgrc and the GUI Designer<br>on Linux and on Windows (with MSYS2),'
             '<br>your first program and your first app.',
        art=lambda: f'<pre class="cover-code">{highlight_sh("cgrc version" + chr(10) + "cgrc app doctor" + chr(10) + "cgrc -run hello.cgr")}</pre>'),
}


def render(pw_page, html_text, path, footer=True):
    pw_page.set_content(html_text, wait_until='load')
    pw_page.evaluate('document.fonts.ready')
    opts = dict(path=path, format='A4', print_background=True, prefer_css_page_size=True)
    if footer:
        opts.update(display_header_footer=True,
                    header_template='<span></span>',
                    footer_template='<div style="width:100%;font-family:\'Fira Sans\';font-size:8.5px;color:#777;'
                                    'text-align:center;padding-bottom:4mm"><span class="pageNumber"></span></div>',
                    margin=dict(top='20mm', bottom='20mm', left='0', right='0'))
    else:
        opts.update(margin=dict(top='0', bottom='0', left='0', right='0'))
    try:
        pw_page.pdf(**opts, outline=True, tagged=True)
    except TypeError:
        pw_page.pdf(**opts)


def build(book):
    body = build_body(book)
    heads = headings(body)
    with sync_playwright() as p:
        # CHROMIUM: a Chromium to use instead of the one of Playwright's own version (for example a system Chromium)
        b = p.chromium.launch(executable_path=os.environ.get('CHROMIUM') or None)
        pg = b.new_page()
        # pass 1: markers in the headings, placeholder page numbers
        marked = re.sub(r'(<h[12][^>]*id="([^"]+)"[^>]*>)',
                        lambda m: m.group(1) + f'<span class="mark">QQ{m.group(2)}QQ</span>', body)
        render(pg, page(toc_html(heads, {h[1]: '000' for h in heads}) + marked, title=book['title']), f'{ROOT}/pass1.pdf')
        pages = {}
        import subprocess
        txt = subprocess.run(['pdftotext', '-raw', f'{ROOT}/pass1.pdf', '-'], capture_output=True, text=True).stdout
        for i, ptxt in enumerate(txt.split('\f')):
            for hid in re.findall(r'QQ(.+?)QQ', ptxt.replace('\n', '')):
                pages.setdefault(hid, i + 1)
        missing = [h[1] for h in heads if h[1] not in pages]
        if missing:
            print('WARNING: no page for', missing[:10], file=sys.stderr)
        # pass 2
        render(pg, page(toc_html(heads, pages) + body, title=book['title']), f'{ROOT}/body.pdf')
        render(pg, cover_html(book), f'{ROOT}/cover.pdf', footer=False)
        b.close()
    w = PdfWriter()
    w.append(f'{ROOT}/cover.pdf')
    w.append(f'{ROOT}/body.pdf')
    w.add_metadata({'/Title': book['title'], '/Subject': book['subject'], '/Creator': 'cgr manual build'})
    w.write(f'{ROOT}/{book["out"]}')
    out = book['out']
    print(f'{out}: {len(PdfReader(f"{ROOT}/{out}").pages)} pages')


if __name__ == '__main__':
    for name in sys.argv[1:] or list(BOOKS):
        if name not in BOOKS:
            sys.exit(f'build.py: no manual {name!r}; choose from {", ".join(BOOKS)}')
        build(BOOKS[name])
