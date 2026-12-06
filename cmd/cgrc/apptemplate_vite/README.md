# {{title}}

A desktop app made with cgr and its module `webview`. The user interface is a [Vite](https://vite.dev) project in
`frontend/` (plain JavaScript; add React, Vue, Svelte, ... as with any Vite project), the program is `main.cgr`.
It needs Node.js and npm.

```sh
cgrc app dev        # npm install the first time, start Vite, run the app; a change in a .cgr file rebuilds it
cgrc app build      # npm run build, then the release build in build/ with frontend/dist embedded
cgrc app doctor     # check that everything needed to build is installed
```

* Under `cgrc app dev` the app gets its pages from Vite's dev server (the page keeps the address of the app, so the
  bound methods and the events work as in the release build), and Vite's hot reload updates the page as you edit.
* Edit `frontend/index.html` and `frontend/src/`. `frontend/dist/` is made by `npm run build` (each build replaces
  it) and only the release build uses it: a change there does not show under `cgrc app dev` (it says so).
* `cgrc app build` runs `npm run build` and embeds `frontend/dist` (`embed.dir` in `main.cgr`): the executable is all
  you need to give away.
* The public methods of `App` are callable from the page (`w.bindAll`); `frontend/src/bindings.js` describes them
  and is written again by `cgrc app dev` when they change (with `cgrc bindings -ts` you get `bindings.d.ts` for
  TypeScript).
* `app.json` has the name, title and version, and in `frontend` the commands for the frontend.
* `vite.config.js` keeps the paths relative (`base: './'`) and lets the hot reload connect to Vite directly.
