# cgr GUI Designer

A drag-and-drop GUI designer (components, GUI, properties, as in Delphi and Visual Basic) for cgr desktop apps,
itself a cgr desktop app with a Svelte + TypeScript frontend. It is the Wails GUI Designer moved to cgr: the same
editor, with a backend written in cgr that makes cgr apps.

The full documentation is the **cgr GUI Designer Manual** (`cgr-designer-manual.pdf`, next to the cgr Programmer's
Manual); this README is a shorter version of it, for the repository.

A design always belongs to a cgr app project (a folder with `app.json`, as `cgrc app new` makes). **New** creates a
complete, runnable project, **Open** opens one, and **Save** stores the design in the project (`<app name>.gui`) and
generates its code, including the handlers of the GUI's items. The code itself you write in VS Code.

## Run it

Requirements: `cgrc` on the PATH, a C compiler with WebKitGTK (Linux) or MinGW-w64 and the WebView2 runtime
(Windows), and Node 20+ with npm. `cgrc app doctor` checks them.

    cgrc app dev      # run it with hot reload (the first time it runs npm install in frontend/)
    cgrc app build    # build the executable into build/

The frontend also runs on its own with `cd frontend && npm install && npm run dev`, to work on the designer's
interface. Projects live on disk, so New, Open and Save need the desktop app.

The designer's logo is `appicon.png` (`cgrc app build` gives it to the program and the window; on Windows the
`appicon.ico` next to it, with every size); the ribbon shows `frontend/src/assets/logo.png`. The originals are in
`../logo` (`designer.png`, `designer.ico`).

## Use it

The window has three parts: components on the left, the GUI in the middle, and the object tree and properties on the
right. Commands are in the ribbon, with the tabs File, Home, Project, View, Colors, Fonts and Borders.

### Projects (File tab)

- **New** (Ctrl+N) asks where to create the project and what to call it, creates a complete cgr app project there,
  and saves an empty GUI into it. It runs as it is (`cgrc app dev`).
- **Open** (Ctrl+O) opens the folder of a cgr app project and shows its design.
- **Save** (Ctrl+S) writes the design to `<app name>.gui` in the project and regenerates the GUI's code. Saving a
  design that has no project yet creates one first.
- **Save As** (Ctrl+Shift+S) asks for a new folder and name, copies the whole project there (your handlers and other
  code too, but not `node_modules`, `build`, `.git` or a built program), gives the copy its new name (in `app.json`,
  the `.gui` file, `.gitignore`, `README.md`, the page title, and the first comment of `main.cgr`), and continues in
  the copy with the current design. The original keeps what was last saved in it.

The title bar of the window shows the full path of the design file, with `*` while there are unsaved changes.
The designer reopens the last project when it starts. Browse and edit the project's files in VS Code: the
**VS Code** button on the Project tab saves, generates the code, and opens the project there.

A project that was not created by the designer can be opened too. Its first Save adds the `.gui` file and the
generated files and tells you the lines that connect the GUI (see "How a project uses the GUI").

### Designing

- Drag a container or widget from the components panel onto the GUI or into a container
  (the target lights up green). Dropped on an item in a FlexBox or GridBox, it goes in
  front of that item; dropped on an empty part, at the end. The same goes for items you
  drag in from elsewhere on the GUI. Esc while dragging cancels. You can also click a component and
  then click where it goes, or double-click it to drop it into the selected container.
  The Containers and Widgets sections fold away with a click on their header.
- Drag to move, drag the handles to resize, drag on empty space of the GUI to select several.
- A click outside the GUI (the grey around it, or its title bar) deselects everything.
  Shift+click adds to the selection. Drag the dot at the bottom-right to resize the GUI.
- Drag a control onto a container to move it in (the target lights up green), or pick
  another container in the Parent row of the properties.
- Arrow keys move by one pixel, Ctrl+arrows by ten, Shift+arrows resize.
- The **Arrange** tab lines up items placed at their own Left and Top (not the items of a FlexBox, GridBox or Pages,
  which their container places), all in one container: align left, center, right, top, middle or bottom to the item
  selected first; same width, height or size as it; space three or more evenly across or down; center the selection in
  its container. While dragging or resizing, an item snaps to the edges and centres of the items next to it and of its
  container (within 5 pixels), with red guide lines; Alt drags freely, and Snap on the Arrange tab turns it off.
- An item with Visible off is not drawn on the GUI, as at runtime, also while it is selected; a hidden container shows
  (outlined) only while an item in it is selected. The eye next to each item in the object tree switches Visible.
- The theme has six palettes: light and dark of your own, and four a GUI that follows the system chooses from
  (light or dark, with or without high contrast). A new design follows the system. In those the system gives the accent colour, and with high contrast
  nearly all colours (`webview.systemColors()`); the designer greys them out and shows them as the system has them.
- Hint is a tooltip drawn by the GUI (`wireHints` in `codegen/widgets.js`): a box in the colours of the theme with an
  arrow, on the side Hint place says (top by default), after a short rest of the pointer or on keyboard focus. The
  generated markup has `data-hint` and `data-hint-place` instead of `title`.
- The Print property of an item decides whether it is on paper when the window is printed (`w.print()` or
  `window.print()`): always, never (toolbars, buttons) or only when printing (shown faded in the designer). The
  generator turns it into `@media print` / `@media screen` rules in `gui.css`.
- Drag an item in the object tree to move it: on the upper or lower part of another item it goes before or after it,
  on the middle of a container inside it. A red frame shows where it cannot go. Handy for a Splitter, or the order in
  a FlexBox.
- F9 previews the GUI with live controls. Ctrl+Z / Ctrl+Y undo and redo.

### Windows

A **Window** (in the Containers, or **+ Window** above the GUI) is a window of its own next to that of the app, not
modal, designed on a page of its own like a Dialog. `g.Window1.show()` opens it (centred, with the size of its page,
its Caption as title, the icon and theme of the app), `close()`, `isOpen()`, `toast(...)`, `window()` (the
`webview.Window` while it is open), and OnClose runs when the user closes it. Its items are fields of `GUI` like all
others and keep their values while it is closed: the copy of the properties is shared, and a Window that opens shows
what changed (`GUI.texts` gives it). The generated gui.js has a page per Window (`markups`); the program opens the
same frontend with `index.html#wgd-window=Window1` and wires that window as the first (`wgd_wire`). Fixed size: the
user cannot resize it.

### The menu bar

**MenuBar** in the Containers of the components panel (or a click on the menu bar shown above the GUI) opens the menu
editor, which starts with a File menu when there is no menu bar yet: menus (File,
Edit, ...), commands, separators and submenus, moved with the arrow buttons. A command has a Caption (`&` marks the
letter for Alt), a Name (`g.MenuOpen` in the code; it follows the caption until you change it), a Shortcut (press the
keys in the field: Ctrl+O, Ctrl+Shift+S, F5), a Handler (a method of `GUI`, `MenuOpenClick`, which a Button may share)
and Enabled. In the code a command is a `MenuCommand`: `setEnabled`, `getEnabled`, `setCaption`, `getCaption`. The
generated `attach` gives the window the menu bar (`w.setMenu`); a disabled command's shortcut does nothing either. The
design file keeps it as `"menu": [{"kind": "menu", "caption": "&File", "items": [{"kind": "command", ...}]}]`.

### Translating

Every text of the design is translatable: captions, Placeholder, Hint, Message, the entries of lists, column titles,
the menu bar, and the messages of the input checks. The generated `gui/gui.cgr` has them as string literals in
`wgd_texts` and `wgd_menu` (names and properties between backquotes, so they are not), and `attach` shows them in the
language of the user: in the window title, the page (which asks for them with `GUI.texts` before it shows) and the
getters. On the Project tab, **Translate** writes `translations/<language>.txt` with `cgrc -strings` (keeping what is
translated) and opens it in VS Code; **Run in** runs the app in a language (`CGR_LANG`). `g.setLanguage("de")`
switches while the app runs; texts the program changed itself stay.

### Checking input

The input items have a **Check** group in the inspector: **Required** (Edit, Memo, ListBox, CheckBox, Switch,
DateEdit, DateRange, PinInput, Autocomplete, FileChooser), **Min length** and **Max length** (Edit, Memo), **Pattern**
(Edit: a JavaScript regular expression the whole text must match) and **Message** (instead of the default message).
An empty field passes everything but Required; hidden and disabled items are not checked.

- A Button with **Check input** first checks the items of its dialog (or of the GUI outside its dialogs). When one is
  not right, the click does nothing else: no OnClick, and Close dialog leaves the dialog open.
- `g.validate()` checks the GUI (outside its dialogs), `g.Dialog1.validate()` a dialog, and every container its own
  items; each gives whether all are right. `clearChecks()` takes the marks away; `setRequired(bool)` and
  `getRequired()` change Required while the app runs.

An item that is not right gets a red outline, the message of the first shows beside it and it gets the focus; a
marked item is checked again as the user changes it. The checks run in the page (`wireChecks` in `codegen/widgets.js`,
the generated markup has `data-required`, `data-min-length`, `data-max-length`, `data-pattern`, `data-check-message` and
`data-check`); `validate()` asks the page with `w.eval`, so it gives false before the GUI is attached.

### Properties, CSS style

Text properties such as Caption apply while you type. Other values apply when you press
Enter or leave the field; Save, Run and the other shortcuts also take the value that is
still being typed.

**Left, Top, Width and Height** take a number of pixels or a CSS length: `100%`, `50vw`,
`2em`, `auto` or `calc(100% - 16px)`. Dragging or resizing an item turns the value you
change into pixels; a `%` width stays `%` when you only move the item.

The **Style** section has CSS-like properties for every item. Leave one empty to keep the
item's own look.

| Property | CSS | Example |
| --- | --- | --- |
| Margin, Padding | `margin`, `padding` | `8`, `4px 8px`, `0 auto` |
| Font | `font` | a font of the Fonts tab: `heading`, `mono`, ... |
| Font size | `font-size` | `14`, `1.2em` |
| Font weight | `font-weight` | `bold` |
| Text color, Background | `color`, `background` | `#2563eb`, `red`, `rgb(37, 99, 235)` |
| Text align (Label, Button, Edit, Memo) | `text-align` | `center` |

FlexBox and GridBox use Padding from the Style section. Panel, FlexBox and GridBox have a
**Frame** setting for a light border of the GUI's own style (older designs called it
Border).

### Fonts

The **Fonts** tab holds the fonts of the GUI: named text styles, each with a **family**, a **size** and a **weight**.
Items take them by role, so changing one font changes every item of that role at once:

| Font | Used for | Default |
| --- | --- | --- |
| `body` | the text of the GUI: Labels, CheckBoxes, RadioButtons, and everything without a font of its own | system font, 13 px |
| `input` | what the user types and chooses: Edit, Memo, ComboBox, ListBox, FileChooser | as body, 13 px |
| `button` | Buttons, and the button of a FileChooser | as body, 13 px |
| `title` | the title of a Dialog and the caption of a GroupBox | as body, 13 px, semibold |
| `heading` | headings: give a Label the Font heading | as body, 20 px, semibold |
| `note` | small print: the badge of an Indicator, hints and status lines | as body, 11 px |
| `mono` | code, paths and numbers in columns | a monospaced font, 12 px |
| `extra1` … `extra3` | fonts of your own | as body, 13 px |

The family is written as in CSS (`Georgia, "Times New Roman", serif`); the field suggests common ones. An empty
family means the family of `body`, so changing body's family changes all of them. **Reset fonts** puts the defaults
back.

The **Font** property in the Style section of an item names one of these fonts. On a widget it sets the font of that
widget, for example `heading` for a Label that is a heading, or `mono` for a Memo with code. On a container it sets
the font of everything in it: also of its fields and buttons, which otherwise keep their role's font. Font size and
Font weight, below it, change a part of the chosen font for that item only.

In the generated GUI the fonts are CSS variables in `gui.css` (`--wgd-font-body`, `--wgd-font-heading`, …), on
`.wf-gui`. While the app runs, `g.Label1.setStyle("font", "var(--wgd-font-heading)")` gives an item another font.

### Border

The **Border** group, below all other properties, has every CSS border property, in
parts that fold open with a click: All sides (`border`, `border-width`, `border-style`,
`border-color`), Top, Right, Bottom and Left (each with its width, style and colour),
Radius (`border-radius` and the four corners), Image (`border-image` and its five parts)
and Logical (`border-block`, `border-inline`, their start and end sides, and the four
logical corner radii): 59 properties. A number next to a part says how many of its
properties are set. Values are written as in CSS (`1px solid #94a3b8`, `4px 8px`,
`10px / 20px`, `url(frame.png) 30 round`); a plain number is pixels. Empty means not set.
Later properties win over earlier ones, as in CSS, so `border-top-color` changes the top
of a `border`. `border-collapse` and `border-spacing` are left out: they are for tables.

The **Borders** tab of the ribbon has a section for **All** sides and one each for
**Top**, **Bottom**, **Left** and **Right**, and works on all selected items at once:

- **All** has four choices: **No border** (also not the border an item has of itself,
  such as an Edit's), **Default** (no border property: the item's own border),
  **Adjusted** and **Per side**.
- With **Per side**, All's own settings are off and the side sections are on; with any
  other choice it is the other way round, and the sides' border properties are removed.
  Switching to Per side keeps the look: an Adjusted line goes to all four sides, No border
  becomes No border on every side.
- Each side section has **No border**, **Default** (the item's own border on that side)
  and **Adjusted**.
- Only **Adjusted** makes a section's **style**, **width** and **colour** usable. They
  start as a solid 1 px line in `border.default`, a theme colour.
- The tab shows the sections of the selected item; with several selected, the first.
- **Corners** rounds the corners.

Per side is stored on the item as `borderPerSide` (a mark for the designer, not CSS).
Each change is one undo step.

### FlexBox

A new FlexBox fills its parent: Left and Top 0, Width and Height `100%`. Change those to
give it another size. It has the CSS flexbox properties:

| Property | CSS | Values |
| --- | --- | --- |
| Direction | `flex-direction` | row, row-reverse, column, column-reverse |
| Wrap | `flex-wrap` | nowrap, wrap, wrap-reverse |
| Justify content | `justify-content` | start, center, end, space-between, space-around, space-evenly |
| Align items | `align-items` | stretch, start, center, end, baseline |
| Align content | `align-content` | (default), start, center, end, stretch, space-between, space-around, space-evenly |
| Gap | `gap` | one length, or two: between rows, between columns (`4px 12px`) |

Each item in a FlexBox has the flex item properties, in the **Flex item** section:

| Property | CSS |
| --- | --- |
| Grow, Shrink | `flex-grow`, `flex-shrink` (both 0 unless set) |
| Basis | `flex-basis` (a length; empty for the default) |
| Align self | `align-self` |
| Order | `order` |

An item that is stretched (Align items or Align self `stretch`) gets its size across the
direction from the FlexBox, so its own Width (in a column) or Height (in a row) is not
used.

### Colors

The **Colors** tab holds the colour theme of the GUI: a light and a dark palette.

- **Theme** (at the far left) chooses the palette the GUI shows: `light` (what a new GUI
  starts with) or `dark`. That is the palette you see in the designer and the one the app starts
  with, and the pickers to its right show and change the colours of that palette.
- The groups are **Background** (primary, secondary, overlay), **Surface** (default,
  elevated, hover, active), **Brand** (primary, primary hover, on primary, secondary,
  secondary hover, on secondary), **Text** (primary, secondary, muted, disabled),
  **Border** (default, subtle, focus), **Status** (success, warning, error and info,
  each with its "on" colour) and **User defined** (extra 1 to 10).
- A colour with transparency, such as the overlay, keeps it when you pick another colour.
- **Reset colors** puts the default colours back in the palette being shown.

The items' own look uses the palette: the GUI background (background primary, unless the
GUI has a Color of its own), text (text primary), fields and buttons (surface default,
hover and active; border default), the focus ring (border focus), placeholders (text
muted), disabled items (text disabled), and the tick, slider and progress colour (brand
primary).

**New items get the theme's colours**, as palette names in their properties, so they
change along when you switch the theme or change a palette colour:

| Item | Text color | Background | Border color |
| --- | --- | --- | --- |
| Label, CheckBox, RadioButton, FlexBox, GridBox | `text.primary` | | |
| Button, Edit, Memo, ComboBox, ListBox, FileChooser | `text.primary` | `surface.default` | `border.default` |
| GroupBox, Panel | `text.primary` | | `border.default` |
| ProgressBar, Slider, Image, Indicator | | | |
| Loading | `brand.primary` | | |
| Splitter | | `border.default` | |

ProgressBar, Slider, CheckBox and RadioButton take their accent colour from
`brand.primary`. A new GUI's Color is `background.primary`. Hover, pressed and disabled
looks of buttons and fields come from the theme too (`surface.hover`, `surface.active`,
`brand.primary`, `text.disabled`) and win over the item's own colours.

**Apply to items** (Colors tab) gives the selected items these colours; with nothing
selected all items, and the GUI its background. Use it for designs made before, or to
undo your own colour choices; it is one undo step.

Every colour property can name a palette colour as `group.name`: `brand.primary`,
`status.error`, `userdefined.extra3`, also in borders (`2px solid border.focus`). Every
colour box outside the Colors tab (the colour properties and the line colours of the Borders tab) opens
the palette, grouped as on the Colors tab, with **Custom…** for any other colour and,
where it applies, **Default** to empty the property. The text field next to a colour box
takes any CSS colour or palette name, and suggests the names. The item then follows the theme, light or dark. The GUI's own
Color is empty by default, which means `background.primary`.

In the generated GUI the palettes are CSS variables in `gui.css` (`--wgd-brand-primary`,
`--wgd-status-on-error`, ...), the light one on `.wf-gui` and the dark one on
`.wf-gui[data-theme="dark"]`; the GUI's `data-theme` is the chosen palette. Your own CSS
can use the variables too. The palettes are saved in the `.gui` file.

### Code, Run and Build

- **Write a handler:** on the Events tab, double-click an event or press `</>`. The designer saves, generates the
  code, and opens the item's handler (a method of `GUI` in `gui/handlers.cgr`) in VS Code.
- **Run** (F5) saves and starts `cgrc app dev`, **Stop** (Shift+F5) ends it and everything it started (the Vite
  server, the app), **Build** (Ctrl+B) saves and runs `cgrc app build`. The output shows below the GUI.

VS Code is found through its `code` command; if that is not on the PATH, the designer uses a `vscode://` link
instead. Run and Build need the `cgrc` command on the PATH.

### Containers

| Container | Lays out its controls |
| --- | --- |
| Panel, GroupBox | Freely: each control keeps its own Left and Top inside the container |
| FlexBox | In a row or column (CSS flexbox): Direction, Wrap, Justify, Align, Gap, Padding |
| GridBox | In equal columns (CSS grid): Columns, Gap, Padding |

Inside a FlexBox or GridBox a control has no Left and Top. Drag it over a neighbour to change the order. In a
FlexBox, Grow lets a control take up the spare room, and Align `stretch` makes controls fill the container across its
direction. Containers can be nested.

The components panel has three sections: **Containers** (with the Splitter), **Input** (what the user acts on) and
**Display** (what shows something). Each section is sorted by name. The < and > buttons next to Pointer switch
the panel between only the icons (three to a row, the name in the tooltip) and the icons with their names; the choice
is remembered. Besides the classic items it has items as in FlyonUI.
Input: IconButton (an icon from a built-in set, for toolbars), Autocomplete (suggestions while typing, also from a handler), ChipSet (tags), ColorPicker, TreeView (items that open and close, with tick boxes if wanted), DateEdit, DateRange (a calendar of two months for a range of days), Link, MenuButton (a drop-down menu), NumberEdit, Pagination, PinInput, Rating, Switch and Tabs.
Display: HtmlView (formatted text from the program), Alert, Avatar, Badge, Chart (line, bar, stacked bar, pie, donut, rose, radar, scatter, time series, heat map and Sankey, as in MudBlazor), DataGrid (a table with sorting, filters and cells edited in place), Divider, Kbd, RadialProgress, Skeleton, Stat, Status, Steps and Table. Container:
Collapse (an accordion item), Accordion (Collapses with one open), Card, Toolbar and Drawer (a side panel over the GUI,
like a Dialog on a page of its own). They are drawn by `codegen/widgets.js`, the same script in the designer and in the generated
`gui.js`; the designer manual describes each of them.

A **Pages** container has a tab per **Page** and shows the page of the chosen tab, without code: click a tab in the
designer to select and design its page, add pages with Page from the components panel, and reorder them in the object
tree. `g.Pages1.setItemIndex(1)` switches page from the program; OnChange runs when the user does.

A **Splitter** (a widget) is a bar between two items of a FlexBox that the user drags to share the room between
them: vertical in a row, horizontal in a column. It resizes the item before it, unless only that one has Grow (then
the one after it). **Thickness** is its width in pixels (default 6), **Min size** the smallest size it leaves either
neighbour (default 40). It can only be placed in a FlexBox; double-clicking it in the components panel puts it right
after the selected item of a FlexBox. Drag it in the preview (F9) to try it.

A **FileChooser** lets the user choose files: a field that shows the names of the chosen files, with a **Browse…**
button that opens the file dialog of the system, and onto which the user can also drop files from the file manager
(it lights up while files are dragged over it). **Mode** is the dialog: `open` (one file, the default), `openMany`
(several), `save` (a name for a new file) or `folder`. **Filter** limits what the dialog shows, a line per filter such
as `Images: *.png *.jpg` (the user can still switch to all files); **Dialog title** is the title of the dialog, and
**Placeholder** and **Button** the texts of the field. Sized larger it is a drop zone. Its OnChange handler runs when
files are chosen or dropped; `getFile()` gives the first chosen file and `getFiles()` all of them, as full paths with
`/`, also on Windows. `setFiles([]string{})` clears it.

A **Loading** item is an animation that shows that something is busy, as in FlyonUI: **Kind** is `spinner`, `dots`,
`ring`, `ball`, `bars` or `infinity`. It is drawn in its Text color (`brand.primary`), as large as fits its box. Show
it while work is going on with `setVisible`, or change the animation with `setKind`.

An **Indicator** (a container) puts a badge on a corner or side of the control you put in it, as FlyonUI's indicator:
a count such as `99+` (**Badge**), or a dot when the badge text is empty. **Position** is where it sits (`top-end`,
the default, to `bottom-start`), **Badge color** and **Badge text** its colours (`status.error` and `status.onError`).
It is sized `auto`: as large as its control, so the badge sits on that control. Change it while the app runs with
`setText("5")`, `setText("")` for a dot, and `setBadgeVisible(false)`.

A **Dialog** is a modal dialog, designed on a page of its own. **Dialog** in the components panel adds one; the tabs
above the canvas switch between the GUI and the dialogs (selecting an item in the object tree shows its page too).
Design it like the GUI: place items on it, and drag its corner to size it. **Caption** is its title, **Closable**
gives it a close button and lets Esc close it. A **Button** in a dialog has **Close dialog**: `ok`, `cancel`, `yes`,
`no` or `close`, so that clicking it closes the dialog with that result, without code.

While the app runs, `g.Confirm.show()` opens the dialog over the window, which cannot be used until it is closed: by
such a Button, the close button, Esc, or `g.Confirm.close("ok")`. Then its **OnClose** handler runs (it has the same
form as the other handlers), and `getResult()` tells how it was closed: the Button's result, or `""` for the close
button and Esc. `isOpen()` tells whether it is shown. It is an HTML `<dialog>` in the app's window, with the theme of
the GUI, and its items are fields of `GUI` like all others.

```go
func (g GUI) DeleteClick(values map<string, json.Value>) Result<bool, string> {
	g.Confirm.show()
	return Ok(true)
}

func (g GUI) ConfirmClose(values map<string, json.Value>) Result<bool, string> {
	if g.Confirm.getResult() == "yes" {
		// delete it
	}
	return Ok(true)
}
```

The **Icon** of the GUI is the project's `appicon.png`: **Choose…** in the GUI's properties copies a PNG image there
(at best square, 256 by 256 pixels; an `appicon.ico`, which `cgrc app build` would use instead, is renamed to
`appicon.ico.old`). The generated `attach` gives the window this icon, and `cgrc app build` makes it the icon of the
program.

`examples/login` is a complete example app made with the designer: open that folder with **Open** to see its design,
or run it with `cgrc app dev` (see its README). `examples/login.json` is the same design unzipped, and
`examples/all-items.json` has every item type (the tests use both).

The designer follows the system light or dark theme. Its colours are the variables at the top of
`frontend/src/app.css`.

### The window

The generated GUI fills the app's window, so its colour covers the whole window and items sized in `%` (such as a
FlexBox at `100%`) grow and shrink with it. The GUI's Width and Height in the designer are the window's starting
size: `gui.WIDTH` and `gui.HEIGHT`. `gui.BACKGROUND` is the GUI colour as `#rrggbb`, for the `background` of the
window, so a window being resized shows no other colour. Projects made with New use all three in `main.cgr`.

## What Save writes

In the project folder, for a project named `myapp`:

| File | Rewritten on Save |
| --- | --- |
| `myapp.gui` (the design) | Always |
| `frontend/src/gui.js` and `gui.css` (builds the GUI in the page) | Always |
| `gui/gui.cgr` (the type `GUI`, its items with their methods, `new`, `attach`, and the window title, size and colour) | Always |
| `gui/handlers.cgr` (your handler code, and your `App`) | Never. New handlers are appended only |

`gui/` is one module of two files (a folder module: `import "gui"`), so the handlers in `gui/handlers.cgr` are
methods of the generated `GUI`.

`myapp.gui` is a zip archive that holds one file, `gui.json`: the GUI's caption, size and colour, its colour theme,
and a flat list of items that each name their `parent` container (`""` for the GUI itself). Any zip tool opens it.
Designs saved by the Wails version open as they are.

### Handlers

Every interactive item gets a handler as soon as you place it: `Button1Click` for a Button, `Edit1Change` for an
Edit, and likewise for Memo, CheckBox, RadioButton, ComboBox, ListBox and Slider. Labels, Images and containers get
none unless you name one on the Events tab. The handler follows the item when you rename it, and clearing the name on
the Events tab removes it from the GUI.

Save writes each handler into `gui/handlers.cgr` once, as a method of `GUI` that gets the current value of every
input item:

```go
// Button1Click handles OnClick of Button1.
func (g GUI) Button1Click(values map<string, json.Value>) Result<bool, string> {
    name := values["Edit1"].stringOr("")
    ...
    return Ok(true)
}
```

`App`, at the top of `gui/handlers.cgr`, is yours too: cgr has no global variables, so what the program keeps between
events goes in its fields. `main.cgr` makes it (`gui.new(gui.App{w: w})`; a new project gives it the window) and the
handlers reach it as `g.app`. Functions and methods of your own can go in the same file, or in another file in `gui/`.
An `Err` from a handler is shown in the console of the page (and in the output of `cgrc app dev`); a panic, which
is a bug, also in a red bar at the bottom of the window, which the user can close. A handler you
renamed or removed in the designer stays in `gui/handlers.cgr` until you delete it there: the designer never changes
code you may have written.

### Changing items

Every item is a field of `gui.GUI`, named after the item, with methods that change it while the app runs. The change
shows at once:

```go
func (g GUI) ButtonOKClick(values map<string, json.Value>) Result<bool, string> {
    g.LabelUser.setCaption("Signing in...")
    g.ButtonOK.setEnabled(false)
    g.EditPassword.setText("")
    return Ok(true)
}
```

| Item | Methods |
| --- | --- |
| All items | `setEnabled(bool)`, `setVisible(bool)`, `setHint(string)`, `setStyle(property, value string)`, `name()` |
| Label, Button, GroupBox | `setCaption(string)` |
| CheckBox, RadioButton | `setCaption(string)`, `setChecked(bool)` |
| Edit | `setText(string)`, `setPlaceholder(string)`, `setPassword(bool)` |
| Memo | `setText(string)`, `setPlaceholder(string)` |
| ComboBox, ListBox | `setItems([]string)`, `setItemIndex(int)` |
| ProgressBar | `setValue(float)`, `setMax(float)` |
| Slider | `setValue(float)`, `setMin(float)`, `setMax(float)` |
| Image | `setSrc(string)`, `setAlt(string)` |
| Splitter | only those of all items |
| FileChooser | `setFiles([]string)`, `setPlaceholder(string)`, and `getFile()` |
| Loading | `setKind(string)` |
| Switch | `setCaption(string)`, `setChecked(bool)` |
| NumberEdit | `setValue(float)`, `setMin(float)`, `setMax(float)`, `setStep(float)` |
| DateEdit | `setValue(string)` |
| GUI | `setTheme("light" \| "dark" \| "system")`, `getTheme()`, `getPalette()`, `getHighContrast()`, `getThemeSetting()`: the palette shown (and the title bar) |
| GUI | `toast(text, variant string)` and `toastFor(text, variant, seconds)`: a Snackbar message at the bottom right |
| GUI and every container | `validate() bool` and `clearChecks()`: the input checks (see Checking input) |
| GUI | `setLanguage(code string) bool`: the texts of the design and the menu bar in another language |
| Window | `show()`, `close()`, `isOpen()`, `setCaption(string)`, `toast(text, variant)`, `window()`; event OnClose |
| MenuCommand (a command of the menu bar) | `setEnabled(bool)`, `getEnabled()`, `setCaption(string)`, `getCaption()` |
| Edit, Memo, ListBox, CheckBox, Switch, DateEdit, DateRange, PinInput, Autocomplete, FileChooser | also `setRequired(bool)`, `getRequired()` |
| IconButton | `setIcon(name)`, `setCaption(string)`, `setChecked(bool)` (a toggle) |
| Autocomplete | `setItems([]string)`, `setText(string)`, `getText()`, `getTyped()` (in OnType), `setPlaceholder`; events OnChange and OnType |
| ChipSet | `setItems([]string)`, `getItems()`, `setEditable(bool)` |
| ColorPicker | `setValue("#rrggbb")`, `getValue()` |
| HtmlView | `setHtml(string)` |
| Card | `setCaption(string)`, `setSubtitle(string)` |
| Drawer | as a Dialog: `show()`, `close(result)`, `isOpen()`, `getResult()`, `setCaption` |
| TreeView | `setItems([]string)` (two spaces per level), `setItemIndex(int)`, `getSelected()`, `getSelectedPath()` (`"Documents/Reports"`), `setTicked([]string)` / `getTicked()` / `isTicked(path)` (paths), `setCheckboxes`, `setExpanded`, `setIcons(bool)`; events OnChange and OnCheck |
| Chart | `setKind(string)`, `setLabels([]string)`, `setValues(name string, values []float)`, `setPoints(name string, times []string, values []float)`, `setPointsXY(name string, xs, ys []float)`, `setFlow(from, to string, value float)`, `removeSeries(name)`, `getValues(name)`, `setSeries([]string)` (lines `"Sales \| 12, 19"`), `setLegend(bool)`, `setSmooth(bool)`; event OnSelect with `getPickedSeries()` and `getPickedIndex()` |
| DataGrid | `setColumns([]string)` (`"Age \| number"`: types text, number, date, check, and readonly), `setRows([][]string)`, `setItemIndex(int)`, `setEditable`/`setSortable`/`setFilterable(bool)`, `getCell(row, column)`, `setCell(row, column, value)`, `getEditedRow()`, `getEditedColumn()`; events OnChange (row selected) and OnEdit (cell changed) |
| DateRange | `setFrom(string)`, `setTo(string)` (days as `2026-12-21`), `setPlaceholder(string)`, and their getters |
| Rating | `setValue(int)`, `setMax(int)` |
| PinInput | `setText(string)` |
| Tabs, MenuButton | `setItems([]string)`, `setItemIndex(int)`, and `getSelected()`; MenuButton also `setCaption` |
| Pagination | `setPage(int)`, `setPages(int)` |
| Link | `setCaption(string)`, `setUrl(string)` |
| Badge, Alert, Status | `setCaption(string)`, `setVariant(string)` |
| Avatar | `setSrc(string)`, `setText(string)` |
| Kbd, Divider | `setCaption(string)` |
| Stat | `setCaption(string)`, `setText(string)`, `setDescription(string)` |
| RadialProgress | `setValue(float)`, `setMax(float)` |
| Steps | `setItems([]string)`, `setCurrent(int)` |
| Table | `setColumns([]string)`, `setRows([][]string)`, `setItemIndex(int)` |
| Collapse | `setCaption(string)`, `setOpen(bool)` |
| Indicator | `setText(string)` (the badge; `""` is a dot), `setBadgeVisible(bool)` |
| Dialog | `setCaption(string)`, `show()`, `close(result string)`, `isOpen()`, `getResult()` |
| Indicator | `setText(string)` (the badge; `""` is a dot), `setBadgeVisible(bool)` |
| Dialog | `setCaption(string)`, `show()`, `close(result string)`, `isOpen()`, `getResult()` |

They work from the moment the GUI is attached to its window (`g.attach(w)` in `main.cgr`): in a handler, or later
in a coroutine of your own. Called earlier they do nothing: set the starting values in the designer instead. The
program sends each change as the event `gui:set`, which `frontend/src/gui.js` applies to the page.

### Reading items

Every setter has a getter that reads the property back: `getCaption()`, `getText()`, `getChecked()`, `getItems()`,
`getItemIndex()`, `getValue()`, `getEnabled()` and so on. ComboBox and ListBox also have `getSelected()`, the text of
the selected entry.

```go
func (g GUI) ButtonOKClick(values map<string, json.Value>) Result<bool, string> {
    if g.CheckRemember.getChecked() {
        g.app.remember(g.EditUser.getText())
    }
    return Ok(true)
}
```

Getters answer at once, without asking the page: `gui/gui.cgr` keeps a copy of every item's properties. It starts with
the values of the design, setters update it, and the page reports every change the user makes (typing, ticking,
choosing) as the event `gui:changed`. In a handler the copy is exactly what the user left: the page sends the state
of all inputs along with each event, and the GUI records it before it runs the handler. Outside a handler, for
example in a coroutine of your own, a change the user just made arrives a moment later. Each report has a sequence
number, so a late report cannot undo a newer value.

`setStyle` sets any CSS property, for example `g.Edit1.setStyle("width", "100%")`; an empty value removes it again.
`getStyle` does not exist: styles are not tracked.

Disabling a container disables everything in it. Labels, Images and ProgressBars have no disabled state of their own
and are greyed out instead.

Items become fields of `GUI` and handlers its methods, so an item cannot be named like a cgr keyword or a name cgr
reserves (`select`, `string`, `map`, `Some`, ...), like an event handler, `attach` or `app`. Handlers start with a
capital letter, which keeps them apart from the lowercase methods the generated code has. Names starting with `wgd_`
(in any case) are for the generated code (`wgd_state`, `wgd_s`, ...). The designer refuses such names. The item types
(`Label`, `Button`, ...) and `State` are types of the module `gui`, so your own types in `gui/` need other names.

The page calls one bound function, `GUI.dispatch`, which runs the right handler. So every handler of the design must
exist in `gui/handlers.cgr`: Save adds the missing ones, but if you delete or rename one there, the project does not
compile until you change it in the designer as well (the compiler names the missing method).

### How a project uses the GUI

`main.cgr` and `frontend/src/main.js` of a project made with New contain:

```go
// main.cgr
import "gui"

w := webview.openWith(webview.Options{title: gui.TITLE, width: gui.WIDTH, height: gui.HEIGHT, background: gui.BACKGROUND})?
g := gui.new(gui.App{w: w})
g.attach(w)?
w.loadAsset("index.html")?
```

```js
// frontend/src/main.js
import { mount } from './gui.js';
const gui = mount('#app');   // { root, controls, values }
```

In a project that was not made with New, add those lines yourself once.

### Projects of the first version

The first cgr version of the designer wrote `gui.cgr`, `connect.cgr` and `handlers.cgr` next to `main.cgr`, with the
handlers as methods of an `App`. Its first Save in this version removes the generated `gui.cgr` and `connect.cgr` and
says so; move your handlers from `handlers.cgr` into `gui/handlers.cgr` (as `func (g GUI) Name(values ...)`, with
`g.app` for what was `a`), update `main.cgr` as above, and delete the old `handlers.cgr`.

## Layout of this project

    main.cgr               opens the window and binds backend.App
    backend.cgr            what the page calls: new, open, save, VS Code, run and stop, translations
    codegen/design.cgr     a design as stored in the .gui file, and its properties
    codegen/css.cgr        CSS lengths, colours, the Style, border and flexbox properties, the colour theme
    codegen/generate.cgr   checks a design and writes gui.js, gui.css, gui/gui.cgr and gui/handlers.cgr
    codegen/templates/     the fixed parts of gui.js and gui.cgr
    codegen/widgets.css    look of the items, shared by designer and generated GUIs
    codegen/widgets.js     the widgets drawn by script (Switch, Table, ...), shared by designer and gui.js
    project/project.cgr    projects: create, name, load, save, find a handler, VS Code
    project/runner.cgr     runs cgrc app dev and build (in a language), stops them, and cgrc -strings
    project/templates/     the files of a new project
    e2e.cgr                end-to-end test of the designer in a window (testDesignerEndToEnd in tests/cgrc)
    examples/login/        an example app made with the designer
    examples/*.json        designs: login.json, all-items.json
    frontend/src/
      backend.ts           the bridge to backend.App (window.App) and its events (window.cgr)
      designer.svelte.ts   State and every editing operation, with undo
      widgets.ts           Control types: size, properties, events, palette icon
      layout.ts            CSS for containers, lengths and the Style properties
      Canvas.svelte        Design surface: place, select, move, reorder, resize
      Item.svelte          One control on the surface, with handles and children
      WidgetView.svelte    Renders one control (same markup as codegen/generate.cgr)
      Palette.svelte       Components panel
      Ribbon.svelte        Ribbon; its tabs and commands are defined in App.svelte
      snap.ts              Snapping and guide lines while dragging
      menu.svelte.ts       The menu bar: its entries, the editing operations, shortcuts
      MenuEditor.svelte    The menu editor

Tests: `cgrc test ./...` in this folder runs the tests of the generator and of projects (with `cgrc` on the PATH
also that a generated project compiles); `cgrc test -run DesignerEndToEnd .` in `tests/cgrc` of the cgr repository
runs the end-to-end test.
