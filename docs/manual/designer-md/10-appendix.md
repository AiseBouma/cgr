# Appendix · Working on the designer {#appendix}

The designer is a cgr desktop app with a Svelte and TypeScript frontend, in the folder `designer/` of the cgr
repository:

    main.cgr               opens the window and binds backend.App
    backend.cgr            what the page calls: new, open, save, save as, the icon, VS Code, run and stop
    codegen/design.cgr     a design as stored in the .gui file, and its properties
    codegen/css.cgr        CSS lengths, colours, the Style, border and flexbox properties, the colour theme
    codegen/generate.cgr   checks a design and writes gui.js, gui.css, gui/gui.cgr and gui/handlers.cgr
    codegen/templates/     the fixed parts of gui.js and gui.cgr
    codegen/widgets.css    the look of the items, shared by the designer and generated GUIs
    codegen/widgets.js     the widgets drawn by script (Switch, Table, ...), shared by the designer and gui.js
    project/project.cgr    projects: create, copy, name, load, save, icon, find a handler, VS Code
    project/runner.cgr     runs cgrc app dev and build, and stops them
    project/templates/     the files of a new project
    e2e.cgr                end-to-end test of the designer in a window
    examples/login/        an example app made with the designer
    examples/*.json        designs: login.json, all-items.json (every item type)
    frontend/src/          the page: Canvas, Palette, Inspector, Ribbon, MenuEditor, and the editing state with undo

The frontend runs on its own with `cd frontend && npm install && npm run dev`, to work on the designer's interface;
projects live on disk, so New, Open and Save need the desktop app.

Tests: `cgrc test ./...` in `designer/` runs the tests of the generator and of projects (with `cgrc` on the PATH also
that a generated project compiles); `cgrc test -run DesignerEndToEnd .` in `tests/cgrc` of the repository runs the
end-to-end test. `designer/README.md` is a shorter version of this manual for the repository.
