#!/usr/bin/env python3
"""peresources.py prints the resources of a Windows program (PE file), for compare-app.sh: per resource its type, name
and language, and its contents; an icon (an image stored as PNG) by the size and a hash of its pixels, so that two
encoders of the same image give the same line, and an icon group without the sizes of the images in bytes.

	python3 peresources.py program.exe
"""
import hashlib
import io
import struct
import sys

from PIL import Image


def main():
    data = open(sys.argv[1], "rb").read()
    pe = struct.unpack_from("<I", data, 0x3C)[0]
    nsections = struct.unpack_from("<H", data, pe + 6)[0]
    optsize = struct.unpack_from("<H", data, pe + 20)[0]
    sections = pe + 24 + optsize
    rsrc = None
    for i in range(nsections):
        s = sections + 40 * i
        name = data[s:s + 8].rstrip(b"\0")
        vsize, va, rawsize, rawptr = struct.unpack_from("<IIII", data, s + 8)
        if name == b".rsrc":
            rsrc = (va, rawptr)
    if rsrc is None:
        print("no resources")
        return
    va, base = rsrc

    def directory(off, path):
        named, ids = struct.unpack_from("<HH", data, base + off + 12)
        for k in range(named + ids):
            name, target = struct.unpack_from("<II", data, base + off + 16 + 8 * k)
            if name & 0x80000000:
                n = name & 0x7FFFFFFF
                length = struct.unpack_from("<H", data, base + n)[0]
                name = data[base + n + 2:base + n + 2 + 2 * length].decode("utf-16-le")
            if target & 0x80000000:
                yield from directory(target & 0x7FFFFFFF, path + [name])
            else:
                rva, size = struct.unpack_from("<II", data, base + target)
                yield path + [name], data[base + rva - va:base + rva - va + size]

    for path, body in sorted(directory(0, []), key=lambda e: [str(x) for x in e[0]]):
        kind = path[0]
        if kind == 3:  # an icon
            if body[:8] == b"\x89PNG\r\n\x1a\n":
                img = Image.open(io.BytesIO(body)).convert("RGBA")
                text = "png %dx%d %s" % (img.size[0], img.size[1], hashlib.sha256(img.tobytes()).hexdigest()[:16])
            else:
                text = "bitmap " + hashlib.sha256(body).hexdigest()[:16]
        elif kind == 14:  # an icon group: per image its entry, without its size in bytes
            count = struct.unpack_from("<H", body, 4)[0]
            entries = []
            for k in range(count):
                e = body[6 + 14 * k:6 + 14 * (k + 1)]
                entries.append(e[:8].hex() + " id " + str(struct.unpack_from("<H", e, 12)[0]))
            text = "group " + body[:6].hex() + " " + ", ".join(entries)
        elif kind == 24:  # the manifest
            text = "manifest\n" + body.decode("utf-8")
        elif kind == 16:  # the version information: its text
            text = "version " + body.decode("utf-16-le", "replace").replace("\0", " ")
        else:
            text = hashlib.sha256(body).hexdigest()[:16]
        print(path, text)


main()
