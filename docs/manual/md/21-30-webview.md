# webview {#mod-webview}

Windows with a web page: a program with a user interface in HTML, CSS and JavaScript, like an app made with Wails or
Tauri, but with the program in cgr. Linux uses GTK 3 with WebKitGTK (to build such a program you need the package
`libwebkit2gtk-4.1-dev`; `cgrc` finds it with `pkg-config`), Windows uses WebView2, the Edge engine that Windows 10 and
11 already have (no DLL has to come with the program).

```cgr
func main() {
	w := webview.open("Notes", 800, 600) else err {
		println("no window:", err)
		return
	}
	w.loadFile("ui/index.html") else err {  // a local page; style.css and app.js next to it are loaded too
		println(err)
	}
	println(w.pageTitle())                  // Ok(the <title> of the page)
	w.wait()                                // until the user closes the window
}
```

`webview.openWith(webview.Options{...})` also sets whether the user may change the size (`fixedSize`) and turns on
the developer tools of the browser engine (`devTools`: right click, *Inspect*). A page comes from a file
(`loadFile`), a URL (`navigate`: `https://`, `http://`, `file:///`) or a string (`setHtml`). `setTitle` and `setSize`
change the window, `close` closes it, `isOpen` tells whether it is still open, and `wait` waits until it has been closed,
by the user or by `close` in another coroutine. Opening a window is an error when there is no display (on Linux
without `DISPLAY` or `WAYLAND_DISPLAY`) or when WebView2 is missing.

**The program goes on while its windows are open.** All windows live on a GUI thread of their own, which runs the event
loop of the system. A call is handed to that thread and waits until it has been done (`setHtml`, `navigate` and
`loadFile` until the page has loaded, or with the reason why it could not be loaded), but only the calling coroutine
waits: the other coroutines and the workers go on, so a program can serve requests, compute or watch files meanwhile.
Every function may be used from any coroutine, also in a worker.

**Closing while the program is busy.** Coroutines take turns only where they wait, so a function called from the
page that computes for a long time (or forever) keeps `w.wait()` from returning when the user closes the window. When
the user has closed the last window and a `wait` that the close ended has not continued within 3 seconds, the program
is stopped, with a message on stderr. A program whose `wait` does continue (to save something, say) is not stopped,
however long it takes.

```cgr
func clock(w webview.Window) {               // run clock(w): the title shows the seconds
	for s := 1; w.isOpen(); s++ {
		time.sleep(time.SECOND)
		w.setTitle("running " + strings.itoa(s) + " s")
	}
}
```

## Calls between the page and the program {#webview-calls}

`w.bind(name, f)` makes the cgr function `f` callable from JavaScript as `name`; `w.eval(js)` runs JavaScript in the
page and gives its value:

```cgr
w.bind("greet", func(args json.Value) Result<json.Value, string> {
	name := args.at(0).stringOr("")
	if name == "" {
		return Err("please type a name")
	}
	return Ok(json.str("Hello, " + name))
})?
count := w.eval("document.querySelectorAll('li').length")?.intOr(0)
```

```js
// in the page
try {
  answer.textContent = await greet(input.value);   // resolved with the value of Ok
} catch (e) {
  answer.textContent = e.message;                  // rejected with the message of Err
}
```

* `f` gets the arguments of the call as a JSON array (`args.at(0)`, ...) and gives a `json.Value` (see
  [json](#mod-json)). A name with dots (`app.notes.save`) makes nested objects in the page.
* A binding holds for the page that is shown and for every page loaded later.
* Every call runs `f` in a coroutine of its own, in the worker that called `bind`: a slow function does not hold up the
  window or the other calls, and `f` may use the window itself (`eval`, `setTitle`). A panic in `f` stops only that
  coroutine and rejects the Promise with `panic: <message>`.
* `eval` gives the value of the script as JSON (numbers, strings, booleans, arrays and plain objects; `undefined`
  becomes JSON `null`); an exception is an `Err` with its message. A Promise is not waited for: let the script call a bound
  function with the result instead.
* Any page shown in the window can call the bound functions: be careful when you `navigate` to pages you do not
  control.

## Sound {#webview-sound}

A window plays sound through its page, so a program with a window needs no audio library:

```cgr
w.playSound("sounds/ping.wav")?                      // a file: WAV, MP3, OGG, FLAC, M4A, ...
w.playSoundWith("sounds/rain.ogg", 0.4, true)?       // volume 0 to 1, loop until stopSounds
w.playSound("cgr://app/sounds/click.mp3")?           // or a URL the page can load
w.stopSounds()?
```

* A file is read when you call `playSound` (an `Err` if it cannot be read) and sent to the page, so the page needs no
  access to it. A text with `://` or a `data:` URL is passed to the page as is.
* `playSound` returns at once and the sound plays on; several sounds play at the same time. The window must be open
  (it may be hidden). A sound the page cannot decode is reported in the console of the page.
* Sound plays without a click in the page first: cgr starts WebView2 and WebKitGTK with autoplay allowed. (A program
  that sets `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS` itself keeps its own value, with the autoplay flag added.)
* For more (synthesized tones, effects, analysis, exact timing) the page has the whole Web Audio API: write it in the
  JavaScript of your page, or send it with `w.eval`, and call back into the program with a bound function:

```cgr
w.eval("""
	var ctx = window.__ctx || (window.__ctx = new AudioContext());
	var o = ctx.createOscillator(); o.frequency.value = 880;
	o.connect(ctx.destination); o.start(); o.stop(ctx.currentTime + 0.2); true
	""")?
```

## Binding a struct: bindAll and bindings.js

Instead of a `json.Value` per function, a program can make all public methods of a struct callable at once, with
their own types:

```cgr
type Note struct {
	id    int
	title string
	tags  []string
}

type App struct {
	notes []Note
}

// add stores a note and gives it back with its number.
func (a App) add(title string, tags []string) Note { ... }

// find gives the note with this id.
func (a App) find(id int) Result<Note, string> { ... }

w.bindAll(app)?                 // in the page: App.add(...), App.find(...)
```

```js
const n = await App.add("shopping", ["home"]);   // a Note: {id: 1, title: "shopping", tags: ["home"]}
try { await App.find(9) } catch (e) { e.message } // the error of find
```

`w.bindAllAs("Notes", app)` binds the same methods under another name. The compiler writes the conversion: the
arguments are read as the types of the parameters (a wrong one rejects the Promise with a message such as
`App.add: argument tags[0]: expected a string, found a number`), the result is converted to JSON, a `Result` gives the
value of `Ok` or rejects with the error, and a method without a result gives `null` in JavaScript. Parameters and results must be
types that JSON can carry (see [json](#mod-json)), and the error of a `Result` must be a string; otherwise the program
does not compile, with a message that names the method. Private methods are not bound.

```sh
cgrc bindings main.cgr          # writes bindings.js next to main.cgr (-o file, or -o - for the screen)
```

`bindings.js` describes the bound methods for the editor with JSDoc: a type per struct that is passed or returned,
and per method its parameters, the type its Promise resolves to, and the comment above the method. Load it in the page
(`<script src="bindings.js"></script>`): VS Code then completes `App.` and shows the parameters. The file defines the
functions as well, so the page also works when it is loaded before the program has bound them. Generate it again after
changing the methods.

{{api:webview}}


## Events {#webview-events}

Besides calls, the page and the program can send each other events, which have no answer:

```cgr
w.on("changed", func(text json.Value) {          // in the page: cgr.emit("changed", textarea.value)
	app.changed(text.stringOr(""))
})
w.emit("status", json.str("saved"))?              // in the page: cgr.on("status", msg => ...)
```

Every page has `window.cgr` with `on(name, f)`, `off(name[, f])` and `emit(name, data)`. Several functions may listen to
one name, on both sides; in cgr each event runs every listener in a coroutine of its own. `w.off(name)` removes the cgr
listeners of a name.

## The frontend inside the program

With [embed](#mod-embed) the files of the page become part of the executable, and `webview.setAssets` makes them
available to the windows:

```cgr
webview.setAssets(embed.dir("frontend"))    // index.html, style.css, app.js, images, ...
w.loadAsset("index.html")?
```

The pages load assets from the program itself: `cgr://app/<name>` on Linux, `https://cgr.localhost/<name>` on Windows
(`webview.assetURL(name)` gives it). Relative links, `fetch` and JavaScript modules work as on a web server; a missing
file is a 404. The name in `loadAsset` may end in a fragment or a query for the page: a second window can show the same
frontend with `w2.loadAsset("index.html#settings")`, and the page reads `location.hash`.

## Dialogs

```cgr
file := w.openFile("Open a note", []string{"*.txt", "*.md"}) else {   // Option<string>
	return
}
target := w.saveFile("Save as", "note.txt")     // asks before replacing an existing file
dir := w.chooseFolder("Export to")
w.message("Saved", "The note is saved.")
w.warning("Careful", "The file is read-only.")
if w.confirm("Quit", "Quit without saving?") { ... }
```

The dialogs are modal for the window and look like those of the system (GTK on Linux, the common dialogs of Windows).
A cancelled dialog gives `None`; paths use `/` on every system. While a dialog is open, the other windows and the rest
of the program go on.

`examples/notes` combines everything: an embedded frontend, a bound struct, events and the file dialogs.


## The window

```cgr
w := webview.openWith(webview.Options{title: "Notes", width: 900, height: 600, minWidth: 400, minHeight: 300})?
w.center()
w.setMaxSize(1600, 1200)
b := w.bounds()?                     // x, y, width, height (of the page area)
if w.state()? == "maximized" { w.restore() }
```

| From cgr | From the page (`cgr.window`) | |
|---|---|---|
| `setTitle`, `setSize`, `setPosition`, `center` | the same | title, size of the page area, place |
| `setIcon(png)` | | the icon in the title bar and taskbar (a PNG, such as `embed.file("appicon.png")`) |
| `setMinSize`, `setMaxSize` | | limits for the user |
| `maximize`, `minimize`, `restore`, `toggleMaximize` | the same | |
| `setFullscreen(on)`, `setAlwaysOnTop(on)` | the same | |
| `hide`, `show`, `focus` | `hide`, `show` | |
| `bounds`, `state` | | where it is, and "normal", "maximized", "minimized", "fullscreen" or "hidden" |
| `close` | `close` | from the page as the close button (`onClose` applies) |

`Options` also has `frameless` (no title bar: the page draws its own; an element with the attribute `data-cgr-drag`
moves the window, a double click on it maximizes), `alwaysOnTop` and `hidden` (shown with `w.show()`).

## The life of a window

* `w.onClose(f)`: when the user closes the window (or the page with `cgr.window.close()`), `f` decides: true closes
  it. Use it to ask about unsaved changes: `w.onClose(func() bool { return !dirty || w.confirm("Notes", "Close
  without saving?") })`.
* `w.onDomReady(f)`: `f` gets the address of every page whose document is ready.
* `w.onFileDrop(f)`: `f` gets the paths of the files dropped on the window.

## Menus and shortcuts

```cgr
w.setMenu([]webview.MenuItem{
	webview.submenu("&File", []webview.MenuItem{
		webview.item("&Open…", "Ctrl+O", func() { open(w) }),
		webview.item("&Save", "Ctrl+S", func() { save(w) }),
		webview.separator(),
		webview.item("&Quit", "Ctrl+Q", func() { w.eval("cgr.window.close()") }),
	}),
})?
w.shortcut("F5", func() { w.loadAsset("index.html") })?
```

`&` marks the letter that opens the menu with Alt. Shortcuts are written as `Ctrl+Shift+S`, `Alt+Enter`, `F5`,
`Ctrl+Plus`; they work while the window has the focus, also while the user types in the page. Every action runs in a
coroutine of its own. A `MenuItem` can also be `disabled`: grey, and its shortcut does nothing either.

## Clipboard and browser

`w.clipboardText()` gives the text on the clipboard (an `Option`), `w.setClipboardText(s)` puts text on it, and
`webview.openURL(url)` opens an `https:`, `http:` or `mailto:` address in the user's browser or mail program, and a `vscode://` link (`vscode://file/C:/app/main.cgr:12:1`) in Visual Studio Code.

## More file dialogs

`openFileWith`, `openFilesWith` (several files at once) and `saveFileWith` take a `FileDialog`:

```cgr
photos := w.openFilesWith(webview.FileDialog{title: "Add photos", dir: home, filters: []webview.FileFilter{
	webview.FileFilter{name: "Images", patterns: []string{"*.png", "*.jpg", "*.jpeg"}}}})
```

## TypeScript

`cgrc bindings -ts main.cgr` writes `bindings.d.ts`: an interface per struct, the bound objects with their methods,
and `cgr` with `cgr.window`, for a frontend written in TypeScript. `cgrc app dev` and `cgrc app build` keep
`frontend/bindings.d.ts` up to date once it exists.

## The tray and notifications

```cgr
w.setTray(webview.Tray{icon: embed.file("icon.png"), tooltip: "Notes", menu: []webview.MenuItem{
	webview.item("&Show", "", func() { w.show() }),
	webview.separator(),
	webview.item("&Quit", "", func() { w.close() }),
}})?
w.onTrayClick(func() { w.show() })
webview.notify("Notes", "The note was saved")?
```

A window has at most one icon in the tray; `setTray` again changes it, `removeTray` takes it away. The icon is a PNG.
The window may be hidden (`Options.hidden`, or `w.hide()` in `onClose`): a program that lives in the tray. On Linux
the icon is a StatusNotifierItem, which KDE, the GNOME of Ubuntu, XFCE and most other desktops show (plain GNOME
needs the AppIndicator extension), or else an icon in an X11 tray. `notify` uses the notification service of the
desktop on Linux, and on Windows the notification of a tray icon.

## One instance

```cgr
if !webview.singleInstance("org.example.notes")? {
	return                       // the first instance got our arguments
}
w.onSecondInstance(func(args []string, dir string) { w.show() })
```

`singleInstance` gives true in the first instance (per user). A later one hands its arguments (without the name of
the program) and its working directory to the first one, gets false, and should end.

## Messages with buttons of your own

```cgr
answer := w.ask(webview.MessageDialog{kind: "question", title: "Notes", message: "Save the changes?",
	buttons: []string{"&Save", "Do&n't save", "Cancel"}, defaultButton: "&Save", cancelButton: "Cancel"})?
```

`ask` gives the label of the chosen button; `cancelButton` is the answer to Escape and to closing the box ("" when
there is none). `kind` is "info", "question", "warning" or "error"; there are 1 to 3 buttons. On Windows the labels go
on the buttons of a standard message box: keep them short.

## Context menus

```cgr
// <li data-cgr-menu="note:12">Shopping</li>
w.onContextMenu(func(target string) []webview.MenuItem {
	return []webview.MenuItem{webview.item("&Delete", "", func() { remove(target) })}
})
```

A right click on an element with `data-cgr-menu` (or inside one) asks `f` for the items, with the value of the
attribute; no items, no menu. Other elements keep the menu of the browser engine.

## Assets made by the program

```cgr
w.setAssetHandler(func(r webview.AssetRequest) webview.AssetResponse {
	if r.path == "/api/notes" {
		return webview.AssetResponse{mimeType: "application/json", body: []byte(json.encode(notes))}
	}
	return webview.AssetResponse{status: 404, body: []byte("not found")}
})
```

Requests of the window's pages for assets that `setAssets` does not have go to the handler, each in a coroutine of
its own: `fetch("api/notes")` in the page, without a server. An `AssetRequest` has `method`, `path` (with a leading
`/`), `query` and `body`; a response with status 0 is 200, and without `mimeType` the type follows the extension.

## The console, events once, screens, theme and zoom

* `w.onConsole(func(level, text string) { ... })` gets `console.log`, `info`, `warn`, `error` and `debug` of the page,
  and uncaught errors; under `cgrc app dev` they appear in the terminal anyway.
* `w.once(name, f)` and `w.onMultiple(name, n, f)`: an event of the page for the next time or `n` times only. In the
  page: `cgr.once(name, f)` and `cgr.onMultiple(name, f, n)`.
* `webview.screens()` gives the monitors (`x`, `y`, `width`, `height`, `workArea`, `scale`, `primary`), `w.screen()`
  the one the window is on.
* `webview.darkMode()` tells whether the system uses a dark theme, `w.onThemeChange(func(dark bool) { ... })` when it
  changes. Pages can follow it with the CSS media query `prefers-color-scheme`.
* `webview.systemColors()` gives the colours of the system: `dark`, `highContrast`, the `accent` colour the user
  chose with three lighter and three darker shades (`accentLight1` … `accentDark3`), and the colours a contrast theme
  sets (`window`, `windowText`, `buttonFace`, `buttonText`, `highlight`, `highlightText`, `grayText`, `hotlight`), each
  `"#rrggbb"` or `""`. On Windows they come from the accent palette and the system colours; on Linux from the GTK
  theme (the selection colour is the accent). `w.onSystemColorsChange(func() { ... })` is called when they may have
  changed: the accent, light or dark, high contrast.
* `w.setTheme("dark")` changes the theme of the window while it is open, as `Options.theme` does when it opens:
  `"light"`, `"dark"` or `""` (as the system). That is the title bar on Windows and GTK's preference on Linux (the
  file and message dialogs follow it); the page keeps its own colours. A GUI of the designer has `g.setTheme`, which
  switches both.
* `w.setZoom(1.25)` and `w.zoom()`; `w.setBackground("#1e1e1e")`.
* `Options` has `background` (the colour before the page paints), `theme` ("light", "dark" or "" as the system: the
  title bar on Windows, GTK's preference on Linux), `translucent` (a transparent page shows what is behind the window)
  and `backdrop` ("mica", "acrylic" or "tabbed" on Windows 11).

`examples/desktop` uses all of this: a task list in the tray.

## Printing and PDF {#webview-print}

```cgr
w.print()?                          // what the window shows, with the printer dialog of the system
w.printHtml(html)?                  // a document the program made (an invoice, a report), with the dialog
webview.savePdf(html, "invoice.pdf")?   // a PDF file, without a dialog
```

`w.print()` prints the page of the window, as the page's own `window.print()` does (a button in the page can call
that directly). `w.printHtml(html)` prints another document without showing it: the window lays it out out of sight,
so only that document is on paper, not the window around it. Both return as soon as the dialog is open; what the user
chooses there (printer, pages, cancel) the program does not hear.

`webview.savePdf(html, path)` lays the document out in a hidden window of its own and writes it as a PDF; it returns
when the file is written (`Err` when it could not be, for example in a folder that does not exist). A relative path
is relative to the working directory. It is a function of the module, not of a window: it works without one, in a
program that has no window at all.

The document decides how it looks on paper, with CSS:

* `@page { size: A4; margin: 18mm 16mm }` sets the paper and the margins. Without `size` the paper of the system is
  used (Letter in the USA and Canada, A4 elsewhere).
* `break-before: page` starts a new page, `break-inside: avoid` keeps a table row or a block together, and
  `thead { display: table-header-group }` repeats the column heads of a table on every page.
* `@media print { ... }` holds rules for paper only (hide the buttons of a page), `@media screen { ... }` for the
  screen only.
* Backgrounds and colours are printed as on the screen.

Module `template` makes such a document from data: `template.parseHTML(text)?.render(json.toValue(invoice))?` (the
values are escaped). `examples/invoice` makes an invoice that way, saves it as `invoice.pdf` and, with `--window`,
shows it with a Print button that calls `w.printHtml`:

```cgr
t := template.parseHTML(string(os.readBytes("invoice.html")?))?
html := t.render(json.toValue(inv))?
webview.savePdf(html, "invoice.pdf")?
```

Printing without a dialog, straight to a printer, is not possible: the browser engines leave that choice to the user.
On Windows printing needs WebView2 1.0.1185 or later (Windows 10 and 11 have that); on Linux the dialog is that of GTK,
with Print to File as one of the printers.

## Making an app: cgrc app {#cgrc-app}

`cgrc app` does for a cgr program with a web user interface what the Wails tools do. To design the user interface by
drag and drop instead of writing its HTML, use cgr GUI Designer: it makes `cgrc app` projects (see
[cgr GUI Designer](#designer) and the **cgr GUI Designer Manual**). The commands:

```sh
cgrc app new notes            # a new project
cd notes
cgrc app dev                  # run it while you work on it
cgrc app build                # the release build in build/
cgrc app doctor               # check what is needed
```

* `cgrc app new <name>` (or `cgrc app new -template vite <name>`, below) makes a directory with `main.cgr` (an `App` struct bound with `bindAll`, an embedded
  frontend, an event), `frontend/` (`index.html`, `style.css`, `app.js` and the generated `bindings.js`), `app.json`
  with the name, title, version and description, `appicon.png`, a `README.md` and a `.gitignore`. `-title` sets the
  title of the window.
* `cgrc app dev` builds and runs the app. A change in `frontend/` reloads the page at once: in development the files
  are read from disk, not from the program. A change in a `.cgr` file writes `bindings.js` again, rebuilds and restarts
  the app (a build error is shown, and the running app stays). A subfolder with an `app.json` of its own is another
  app, and its changes are ignored. The developer tools are on, the output of the
  program appears line by line, and so does the console of the page (`[page log] ...`, also its errors). When you close the app, `cgrc app dev` stops too.
  The app gets the path of this `cgrc` in the environment variable `CGRC`, for an app that runs `cgrc` itself.
  To build fast it compiles in parts with `-O0` (the release build uses `-O2`): only the modules whose code changed
  are compiled again, so a rebuild after an edit takes a second or two (see [Building faster](#build-cache)).
* `cgrc app build` makes the release version in `build/`: on Windows an `.exe` with the icon (`appicon.png`, or `appicon.ico` when the project has one), the
  version information from `app.json` and a manifest (sharp on scaled screens, modern dialogs), without a console
  window (`-console` keeps one); on Linux the program with a `.desktop` file and the icon. With `-cc
  x86_64-w64-mingw32-gcc-posix` it builds the Windows version on Linux.
* `cgrc app doctor` checks the C compiler, WebKitGTK (Linux), `windres` and the WebView2 runtime (Windows), OpenSSL
  and zlib, and says how to install what is missing; it also says whether Node.js is there (for a Vite frontend).

### A frontend with Vite (or another dev server)

```sh
cgrc app new -template vite notes
cd notes
cgrc app dev                  # npm install the first time, starts Vite, runs the app with hot reload
cgrc app build                # npm run build, then the app with frontend/dist embedded
```

The frontend is then a Vite project in `frontend/` (plain JavaScript; add React, Vue, Svelte, ... as with any Vite
project), and `main.cgr` embeds what Vite builds: `embed.dir("frontend/dist")`. `app.json` says how:

```json
"frontend": {
  "dir": "frontend",
  "install": "npm install",
  "dev": "npm run dev",
  "devServer": "auto",
  "build": "npm run build",
  "dist": "frontend/dist",
  "bindings": "frontend/src"
}
```

| Key | |
|---|---|
| `dir` | the frontend project (where `package.json` is) |
| `install` | run by `dev` and `build` when there is no `node_modules` |
| `dev` | the dev server; `cgrc app dev` starts it, shows its output as `[frontend] ...`, and stops it at the end |
| `devServer` | its address: `"auto"` reads it from its output, or give it (`"http://localhost:5173"`) |
| `build` | run by `cgrc app build` before the program is compiled |
| `dist` | where that build goes; until there is one it gets a placeholder page, so the program compiles |
| `bindings` | where `bindings.js` and `bindings.d.ts` are written (default: `dir`) |

Under `cgrc app dev` the app gets its pages from the dev server, but they keep the address of the app (`cgr://app/`
or `https://cgr.localhost/`): the program asks the dev server for every file. So the bound methods, the events and
`setAssetHandler` work as in the release build (a file the dev server does not have goes to the asset handler). The
hot reload of Vite connects to the dev server itself; the template's `vite.config.js` sets that up (`server.hmr`),
and keeps the paths relative (`base: './'`). Any other dev server works the same way when it serves the frontend
over HTTP.
