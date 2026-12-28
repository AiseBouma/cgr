# {{title}}

A desktop app made with cgr and its module `webview`: the user interface is HTML, CSS
and JavaScript in `frontend/`, the program is `main.cgr`.

```sh
cgrc app dev        # run it; a change in a .cgr file rebuilds it, a change in frontend/ reloads the page
cgrc app build      # the release build in build/ (on Windows with the icon and without a console window)
cgrc app doctor     # check that everything needed to build is installed
```

* `frontend/` is embedded in the program (`embed.dir("frontend")`), so the executable is all you need to give away.
* The public methods of `App` are callable from the page (`w.bindAll`); `frontend/bindings.js` describes them for the
  editor and is written again by `cgrc app dev` (or `cgrc bindings main.cgr`) when they change.
* `app.json` has the name, title and version (used by `cgrc app build`), `appicon.png` the icon.
* For a frontend with Vite (and React, Vue, Svelte, ...) start with `cgrc app new -template vite`: then
  `cgrc app dev` runs Vite's dev server with hot reload and `cgrc app build` builds the frontend first.
