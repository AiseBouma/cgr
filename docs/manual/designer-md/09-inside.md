# How it works {#inside}

## What Save writes

In the project folder, for a project named `myapp`:

| File | Rewritten on Save |
| --- | --- |
| `myapp.gui`: the design | always |
| `frontend/src/gui.js` and `gui.css`: build the GUI in the page | always |
| `gui/gui.cgr`: the type `GUI`, its items with their methods, `new`, `attach`, and the window's title, size and colour | always |
| `gui/handlers.cgr`: your handlers and your `App` | never: only new handlers are appended |

`myapp.gui` is a zip archive that holds one file, `gui.json`: the GUI's caption, size and colour, its colour theme, and
a flat list of items that each name their `parent` container (`""` for the GUI itself). Any zip tool opens it.

## How a project uses the GUI {#wiring}

`main.cgr` and `frontend/src/main.js` of a project made with New contain:

```cgr
// main.cgr
import "gui"

func main() {
	webview.setAssets(embed.dir("frontend/dist"))
	w := webview.openWith(webview.Options{title: gui.TITLE, width: gui.WIDTH, height: gui.HEIGHT, background: gui.BACKGROUND}) else err {
		println("cannot open the window:", err)
		return
	}
	g := gui.new(gui.App{w: w})
	g.attach(w) else err {
		println(err)
		return
	}
	w.loadAsset("index.html") else err {
		println(err)
	}
	w.wait()
}
```

```js
// frontend/src/main.js
import { mount } from './gui.js';
const gui = mount('#app');   // { root, controls, values }
```

`gui.TITLE`, `gui.WIDTH`, `gui.HEIGHT` and `gui.BACKGROUND` are the GUI's caption, size and colour, so the window
starts as designed and shows no other colour while it is resized. In a project that was not made with New, add these
lines yourself once.

## Between the page and the program

The GUI is a web page in the app's window, made by `gui.js`; the program is the cgr code. They talk through the
module *webview* (see the cgr Programmer's Manual):

* `g.attach(w)` binds one function for the page, `GUI.dispatch`. An event of an item calls it with the name of the
  handler, the values of the inputs and their state; it records the state and runs your handler.
* A setter (`setCaption`, …) changes the program's copy of the property and sends the event `gui:set`, which `gui.js`
  applies to the page.
* The page reports what the user changes (typing, ticking, choosing, closing a dialog) as `gui:changed`. Each report
  has a sequence number, so a late report cannot undo a newer value.
* `attach` also gives the window the project's icon, `appicon.png`.
* With a FileChooser in the design, `attach` binds `GUI.browse`, which opens the file dialog for the page's Browse
  button, and listens to files dropped on the window (`w.onFileDrop`): it sends their paths to the page, which gives
  them to the FileChooser they were dragged over. A page cannot see the paths of files itself; the program can.
  Your own `onFileDrop` in `main.cgr` still works next to it.

The generated code uses only the public functions of *webview*, so the window `g.app.w` is yours for everything else:
menus, the tray, file dialogs, more windows.
