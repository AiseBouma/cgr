# Writing the code {#code}

The designer generates the code that shows the GUI; what happens when the user does something, you write yourself, in
cgr, in the project's `gui/handlers.cgr`.

## Handlers

Every interactive item gets a handler as soon as you place it: `Button1Click` for a Button, `Edit1Change` for an
Edit, and likewise for Memo, CheckBox, RadioButton, ComboBox, ListBox, Slider and Dialog. Labels and Images get none
unless you name one on the **Events** tab. A handler follows its item when you rename it; clearing its name on the
Events tab takes it out of the GUI. Two items may share one handler: give them the same name. A command of the
menu bar runs a handler too ([The menu bar](#menubar)).

Double-click an event, or press `</>` next to it: the designer saves, generates the code and opens the handler in
VS Code. Save writes each handler into `gui/handlers.cgr` once, as a method of `GUI`:

```cgr
// Button1Click handles OnClick of Button1.
func (g GUI) Button1Click(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

`values` holds the current value of every input item, keyed by item name (a `json.Value`: `stringOr`, `boolOr`,
`numberOr`). Usually the getters of the items are simpler (below). An `Err` from a handler is shown in the console of
the page and in the output of `cgrc app dev`.

The designer never changes code you wrote: a handler you renamed or removed in the designer stays in
`gui/handlers.cgr` until you delete it there. The other way round, every handler of the design must exist there; if you
delete or rename one in `gui/handlers.cgr` only, the compiler names the missing method.

`gui/` is one module of two files, the generated `gui/gui.cgr` and your `gui/handlers.cgr`, which is why the handlers
are methods of the generated `GUI` (see *Modules of several files* in the cgr Programmer's Manual). Functions of your
own can go in `gui/handlers.cgr` or in another file in `gui/`.

## App: what the program keeps

cgr has no global variables. What the program keeps between events goes in the fields of `App`, at the top of
`gui/handlers.cgr`, which is yours too. `main.cgr` makes it, and the handlers reach it as `g.app`:

```cgr
// App holds what the program keeps between events.
type App struct {
	w     webview.Window // the window of the GUI (main.cgr fills it in)
	tries int
}

func (g GUI) ButtonOKClick(values map<string, json.Value>) Result<bool, string> {
	g.app.tries++
	if g.EditPassword.getText() != "secret" {
		g.LabelMessage.setCaption("Wrong password (" + strings.itoa(g.app.tries) + ")")
		g.EditPassword.setText("")
		return Ok(true)
	}
	g.ButtonOK.setEnabled(false)
	return Ok(true)
}
```

`g.app.w` is the window: for its message dialogs (`g.app.w.ask(...)`), file dialogs, menus and the rest of the module
*webview* in the cgr Programmer's Manual.

## Changing items

Every item is a field of `GUI`, named after the item, with methods that change it while the app runs; the change shows
at once:

```cgr
g.LabelUser.setCaption("Signing in...")
g.ButtonOK.setEnabled(false)
g.EditPassword.setText("")
```

The section of each item in the chapters [Containers](#containers), [Input items](#input) and
[Display items](#display) lists its methods; those every item has are in [Common to all items](#items-common), such as
`setStyle`, which sets any CSS property: `g.Edit1.setStyle("width", "100%")` (an empty value removes it again).

The methods work from the moment the GUI is attached to its window (`g.attach(w)` in `main.cgr`): in a handler, or
later in a coroutine of your own. Called earlier they do nothing; set the starting values in the designer instead.

## Reading items

Every setter has a getter: `getCaption()`, `getText()`, `getChecked()`, `getItems()`, `getItemIndex()`,
`getValue()`, `getEnabled()` and so on. ComboBox and ListBox also have `getSelected()`, the text of the selected
entry.

```cgr
func (g GUI) ButtonOKClick(values map<string, json.Value>) Result<bool, string> {
	if g.CheckRemember.getChecked() {
		g.app.remember(g.EditUser.getText())
	}
	return Ok(true)
}
```

Getters answer at once, without asking the page: the generated code keeps a copy of every item's properties. In a
handler the copy is exactly what the user left. Outside a handler, for example in a coroutine of your own, a change the
user just made arrives a moment later.

## Checking input {#checks}

Most forms need the same checks: a field that must be filled in, a code of the right length, an address in the
right form. The designer has them as properties, in the **Check** group of the inspector of the input items:

| Property | Items | |
| --- | --- | --- |
| Required | Edit, Memo, ListBox, CheckBox, Switch, DateEdit, DateRange, PinInput, Autocomplete, FileChooser | It must be filled in: not empty, an entry chosen, ticked, switched on, a date chosen, every box filled, a file chosen. |
| Min length, Max length | Edit, Memo | The number of characters, when something is filled in (0: no limit). The field takes no more than Max length. |
| Pattern | Edit | A regular expression, as in JavaScript, that the whole text must match when something is filled in: `[^@ ]+@[^@ ]+` for an e-mail address, `[0-9]{4} ?[A-Z]{2}` for a Dutch postcode. |
| Message | all of them | What the user is told when a check fails, instead of the designer's own message ("Please fill this in", "Please use at least 4 characters (now 2)", "This is not in the right form", ...). |

An empty field passes Min length, Max length and Pattern: give it Required too when it must be filled in. Items that
are hidden (also in a hidden container, on another page of a Pages, or in a closed dialog) or disabled are not checked.

There are two ways to run the checks:

* **Check input** on a Button: a click first checks the input items of its dialog (or, for a Button on the GUI, those
  of the GUI outside its dialogs). When one is not right, the click does nothing else: its OnClick handler does not
  run, and a Button with Close dialog leaves the dialog open. That is all a form needs, without code.
* **`validate()`** in the code: `g.validate()` checks the GUI (outside its dialogs), `g.Dialog1.validate()` a dialog,
  and every container its own items (`g.GroupAddress.validate()`). It gives whether all are right:

```cgr
func (g GUI) ButtonSaveClick(values map<string, json.Value>) Result<bool, string> {
	if !g.GroupAddress.validate() {
		return Ok(true) // the user sees what to fix
	}
	g.app.save(g.EditStreet.getText(), g.EditPostcode.getText())
	return Ok(true)
}
```

What the user sees: every item that is not right gets a red outline, the message of the first shows beside it in the
theme's error colour (`status.error`), and that item gets the focus. Focusing another marked item shows its message.
As the user changes a marked item it is checked again, and the mark goes as soon as it is right.

{{pic:items/checks.png}}

`clearChecks()` (of `GUI` and of every container) takes the marks away, for example after a form was emptied for the
next entry; a dialog that opens starts without marks. `setRequired(true)` and `getRequired()` change Required while
the app runs, say for a field that is only needed when a CheckBox is ticked. Checks run in the page, so `validate()`
gives `false` before the GUI is attached to its window. The checks are for the convenience of the user: check what
matters again where it is used (a database, a server).

The preview (F9) runs the checks too: a Button with Check input checks the page that is shown.

## Messages that go away by themselves (Snackbar) {#toast}

A short message for the user, without a dialog to close: it slides in at the bottom right of the window and goes
away after four seconds. Several stack up, the newest at the bottom.

```cgr
g.toast("Saved", "success")
g.toast("Could not reach the server", "error")
g.toastFor("Downloading…", "info", 0.0) // until the user closes it (×); toastFor(text, variant, seconds)
```

The variant gives its colour and icon: `info`, `success`, `warning`, `error`, or `""` for a plain one. `toast` and
`toastFor` are methods of `GUI`, so they work in every handler and in a coroutine of your own.

{{pic:items/toast.png}}

## Printing {#printing}

A handler prints what the window shows with `g.app.w.print()` (`w` in `App`, as above), which opens the printer
dialog of the system:

```cgr
func (g GUI) ButtonPrintClick(values map<string, json.Value>) Result<bool, string> {
	return g.app.w.print()
}
```

The **Print** property of each item (in the inspector, under Hint) decides what is on paper:

| Print | |
| --- | --- |
| always | On the screen and on paper (the default). |
| never | Only on the screen: a toolbar, the buttons, a search field. |
| only when printing | Only on paper: a heading with the date, a footer. In the designer such an item shows faded, with a dotted outline. |

The page is printed as it is laid out in the window, with its colours; what is scrolled away or on another page of a
Pages container is not printed. For a document of its own (an invoice, a report) a handler can make HTML, for example
with the module *template*, and print that with `g.app.w.printHtml(html)`, or save it with
`webview.savePdf(html, path)`, without a dialog. Both are described under *Printing and PDF* in the module *webview* of
the cgr Programmer's Manual.

## Names

Items become fields of `GUI` and handlers its methods, so an item cannot be named like a cgr keyword or a name cgr
reserves (`select`, `string`, `map`, `Some`, …), like a handler, `attach`, `app`, `toast`, `toastFor`, `setTheme`, `getTheme`, `getThemeSetting`, `getPalette`, `getHighContrast`, `validate`, `clearChecks` or `setLanguage`, and not that of a menu command. Handlers start with a capital
letter, which keeps them apart from the lowercase methods of the generated code, and names starting with `wgd_` are for
the generated code. The designer refuses such names and says why. The item types (`Label`, `Button`, …, `Dialog`) and
`State` are types of the module `gui`, so your own types in `gui/` need other names.
