# The item reference of the designer manual

`designer-md/04*.md` and the pictures in `items/` are made from the designer itself, so that they cannot drift from it:

    node dump.cjs                 # the item types of frontend/src/widgets.ts -> types.json
    python3 designs.py            # a small design per type (and one with every type)
    cgrc -run gen_ref.cgr         # (in designer/) their gui.js, and gui.cgr with every type
    cd gui && python3 -m http.server 8766 & node shots.js   # a picture per type, as the generated GUI draws it
    python3 itemdoc.py            # the chapters: Items, Containers, Input items, Display items

The paths are those of the build machine (/tmp/ref, /tmp/manual, the cgr repository); adjust them at the top of each
script. The descriptions of the items, their properties and events, and the examples are in itemdoc.py.
