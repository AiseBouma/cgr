# Projects {#projects}

A design always belongs to a **cgr app project**: a folder with `app.json`, as `cgrc app new` makes it. The design is
stored in the project as `<app name>.gui`, and the code the designer generates goes into the same project, next to
your own code.

## New, Open, Save and Save As

The **File** tab has the commands for projects.

* **New** (Ctrl+N) asks where to make the project and what to call it, creates a complete cgr app project there (with
  a Vite frontend, `main.cgr` and an icon), and saves an empty GUI into it. The project runs as it is.
* **Open** (Ctrl+O) opens the folder of a cgr app project and shows its design.
* **Save** (Ctrl+S) writes the design to `<app name>.gui` and generates the code of the GUI. Saving a design that has
  no project yet makes one first.
* **Save As** (Ctrl+Shift+S) asks for a new folder and name and copies the whole project there: your handlers and
  other code too, but not what is made again (`node_modules`, `build`, `.git` and a built program). The copy gets its
  new name in `app.json`, the `.gui` file, `.gitignore`, `README.md`, the page title and the first comment of
  `main.cgr`, and the designer continues in the copy. The original keeps what was last saved in it.

New and Open first ask whether to save unsaved changes. The designer reopens the
last project when it starts.

## The icon of the app

The **Icon** of the GUI (in its properties, with nothing selected) is the project's `appicon.png`. **Choose…** copies
a PNG image there; it is best square, 256 by 256 pixels. The generated code gives the window this icon, and
`cgrc app build` makes it the icon of the program (on Windows, of the `.exe`). If the project has an `appicon.ico`,
which the build would use instead, it is renamed to `appicon.ico.old`.

## Running and building

The **Project** tab, and the **Run** button on the Home tab:

* **Run** (F5) saves and starts `cgrc app dev` in the project: the frontend's development server and the app, which
  is rebuilt and restarted when a `.cgr` file changes. **Stop** (Shift+F5) ends it and everything it started.
* **Build** (Ctrl+B) saves and runs `cgrc app build`: the finished program in the project's `build/` folder.
* **Output** shows or hides the output of these commands, below the GUI.
* **VS Code** saves, generates the code and opens the project in Visual Studio Code. VS Code is found through its
  `code` command; without it on the PATH the designer uses a `vscode://` link.

The designer runs the `cgrc` that runs it (when you start it with `cgrc app dev`), or else the `cgrc` on the PATH.
The first line of the output names it. The code the designer generates needs a `cgrc` at least as new as the designer:
an error such as `webview.Window has no method 'setIcon'` means that an older `cgrc` was used. On Windows,
`where cgrc` lists the ones on the PATH; the first one is used.

`cgrc app dev` and `cgrc app build` are described in *Making an app: cgrc app* in the cgr Programmer's Manual.

## Languages: translating the app {#translate-app}

An app made with the designer can speak the language of its user. Every text of the design is translatable: the
caption of the GUI and of the items, Placeholder, Hint, Message (of the checks), the entries of a ComboBox, ListBox,
Tabs, MenuButton or Steps, the column titles of a Table or DataGrid, a Card's subtitle, a FileChooser's button and
dialog title, and the menu bar; so are the messages of the input checks, and the texts of your own code. Not
translated: what the user fills in (the Text of an Edit), names, and a text without letters.

**Translate** on the Project tab asks for a language (`nl`, `de`, `fr`, or with a region: `pt_BR`), saves, and writes
`translations/<language>.txt` in the project with every text of the app, then opens it in VS Code. Fill in the
translations:

```text
# gui/gui.cgr:56:27
"Send" = "Versturen"

# gui/gui.cgr:70:15
"&File" = "&Bestand"
```

Translate again after changing the design: new texts are added, and what is translated already stays. An empty
translation is not used (the text stays as it is). **Run in**, next to it, chooses the language **Run** starts the app
in: one the project has translations for, or that of the system. (It sets `CGR_LANG`, which only cgr programs read.)

The app starts in the language of the system (`LANG`, and on Windows the language of the user); without a table for
it, in the language of the design. While it runs, `g.setLanguage("de")` switches to another language: the texts of
the design and of the menu bar follow, except those the program has changed itself (with `setCaption` and the like).
`text.language()` gives the current language. Under the hood the texts are string literals in the generated
`gui/gui.cgr`, translated like every string of a cgr program (*Translating a program* in the cgr Programmer's Manual,
which also has `cgrc -strings` and `cgrc -translations`).

## Projects not made by the designer

A project made with `cgrc app new`, or by hand, can be opened too. It has no design yet; its first Save adds the
`.gui` file and the generated files, and tells you the few lines that connect the GUI to the program (see
[How a project uses the GUI](#wiring)).

The first cgr version of the designer wrote `gui.cgr`, `connect.cgr` and `handlers.cgr` next to `main.cgr`, with the
handlers as methods of an `App`. Its first Save in this version removes the generated `gui.cgr` and `connect.cgr` and
says so; move your handlers from `handlers.cgr` into `gui/handlers.cgr` (as `func (g GUI) Name(values ...)`, with
`g.app` for what was `a`), connect the GUI in `main.cgr` as shown in [How a project uses the GUI](#wiring), and
delete the old `handlers.cgr`. Designs saved by the Wails version of the designer open as they are.
