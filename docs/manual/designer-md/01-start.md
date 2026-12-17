# Getting started {#start}

## What you need

The designer needs what every cgr desktop app needs, plus Node.js for its page:

* the cgr compiler `cgrc` on the PATH (see *Installing cgr* in the cgr Programmer's Manual);
* a C compiler: gcc or clang with WebKitGTK (`libwebkit2gtk-4.1-dev`) on Linux, MinGW-w64 with the WebView2 runtime on
  Windows;
* Node.js 20 or later, with npm;
* Visual Studio Code with the cgr extension, to write the handlers (optional, but the designer opens your code there).

`cgrc app doctor` checks all of them and says what is missing.

## Starting the designer

The release bundles of cgr have the designer as a ready program, `cgr-gui-designer` (`cgr-gui-designer.exe` on
Windows), next to `cgrc`: start that (*cgr Getting Started* shows how). Otherwise the designer is the folder
`designer/` of the cgr repository (the Windows kit has it too). Start it from there:

```sh
cd designer
cgrc app dev          # run it (the first time it runs npm install in frontend/)
cgrc app build        # or build it once, into build/, and start that program from then on
```

It reopens the project you had open last time.

## The window

{{shot:designer-window.png|The designer with the login example: components, the GUI, the object tree and the inspector.}}

* The **ribbon** at the top has the commands, on the tabs **File** (projects), **Home** (clipboard, undo, arranging,
  preview, run), **Arrange** (aligning, sizes, spacing, snapping), **Project** (run, build, VS Code, languages), **View** (panels), **Colors** (the colour theme), **Fonts** and **Borders**.
  The title bar of the window shows the full path of the design file, with `*` while there are unsaved changes.
* The **components panel** on the left lists the containers and widgets you can place.
* In the middle is the **GUI** in a window frame. Drag the round handle at its bottom right to change its size. When the
  design has dialogs or windows, tabs above it switch between the GUI and each of them.
* On the right, the **object tree** shows every item and what it is in, and the **object inspector** shows the
  properties and events of the selected item (or of the GUI when nothing is selected). Below them is a line of cgr that
  shows how the program reaches the item.
* The **status bar** at the bottom says what just happened, and the position and size of the selected item.

## A first app

This walk-through makes an app that greets the user by name.

1. **File › New** (Ctrl+N). Choose a folder (your Documents folder is suggested) and type a name, `hello`. The
   designer makes a complete cgr app project there and shows its empty GUI.
2. Click **Label** in the components panel, then click on the GUI: a Label appears. In the inspector set its
   **Caption** to `Your name:`.
3. Place an **Edit** to the right of it, and a **Button** below it with the Caption `Greet`. Place another Label
   below the button, and set its **Name** to `LabelHello` and its Caption to nothing.
4. Select the Button and open the **Events** tab of the inspector. Its **OnClick** event already has a handler,
   `Button1Click`. Double-click it: the designer saves the project and opens the handler in VS Code.
Then write the handler in VS Code:

```cgr
func (g GUI) Button1Click(values map<string, json.Value>) Result<bool, string> {
	g.LabelHello.setCaption("Hello, " + g.Edit1.getText() + "!")
	return Ok(true)
}
```

Back in the designer, press **F5** (Run). The output of `cgrc app dev` appears below the GUI, and your app opens in a
window of its own. Type a name and click Greet.

While the app runs, a change you save in VS Code rebuilds and restarts it. **Shift+F5** stops it, and **Ctrl+B**
builds the finished program into the project's `build/` folder.

`designer/examples/login` is a larger example made with the designer: open that folder with **File › Open**.
