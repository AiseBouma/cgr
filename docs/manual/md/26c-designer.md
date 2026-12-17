# cgr GUI Designer {#designer}

{{logo:designer.png}}

`designer/` in the cgr repository is a drag-and-drop designer for the GUI of a desktop app: components on the left,
the GUI in the middle, the object tree and properties on the right, as in Delphi and Visual Basic. It is itself a cgr
app, made with the module [webview](#mod-webview), and what it makes are ordinary `cgrc app` projects
([Making an app: cgrc app](#cgrc-app)).

**It has a manual of its own: the cgr GUI Designer Manual** (`cgr-designer-manual.pdf`, next to this one). It covers
projects, designing, every item, layout with FlexBox, GridBox and splitters, dialogs, style and colours, writing the
handlers, and how the generated code works. This chapter is a short overview of what it means for a cgr programmer.

```sh
cd designer
cgrc app dev          # run the designer (the first time it runs npm install in frontend/)
```

**What the designer writes.** A design is stored in its project as `<name>.gui`. Save generates `gui/gui.cgr` (the
type `GUI`, with a field per item and methods to change and read them) and the page code in `frontend/src/`, and adds
a method to `gui/handlers.cgr` for every event handler. `gui/` is a folder module (see
[Modules of several files](#folder-modules)), so the handlers you write in `gui/handlers.cgr` are methods of the
generated `GUI`; that file is yours, and the designer never changes code in it.

```cgr
// gui/handlers.cgr
type App struct {
	w webview.Window // the window of the GUI; add what the program keeps between events
}

func (g GUI) ButtonOKClick(values map<string, json.Value>) Result<bool, string> {
	if g.EditUser.getText() == "" {
		g.LabelMessage.setCaption("Type your name")
		return Ok(true)
	}
	g.Confirm.show() // a Dialog; its OnClose handler hears the answer
	return Ok(true)
}
```

**What it uses of cgr.** `main.cgr` opens the window with `webview.openWith`, makes the GUI with `gui.new` and
attaches it with `g.attach(w)`, which binds one function for the page and listens to its events (see
[Calls between the page and the program](#webview-calls) and [Events](#webview-events)). The window, `g.app.w`, stays
yours for menus, the tray, file and message dialogs. `designer/examples/login` is a complete app made with the
designer.
