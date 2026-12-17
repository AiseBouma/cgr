# About this manual {#about}

{{logo:designer.png}}

This is the manual of **cgr GUI Designer**, a drag-and-drop designer for the graphical user interface of desktop apps
written in cgr. You lay out the GUI as in Delphi or Visual Basic: components on the left, the GUI in the middle, the
object tree and the properties on the right. The designer writes the code that shows the GUI and connects it to your
program; you write what happens when the user clicks, types or chooses, in cgr.

The designer is itself a cgr desktop app. Everything it makes is an ordinary `cgrc app` project, which you can run,
build and change without the designer.

**Companion manual.** This manual covers the designer and the code it generates. The language, its standard library
and the tools are described in the **cgr Programmer's Manual** (`cgr-manual.pdf`). Where this manual relies on it, it
names the chapter there, for example *Modules of several files* (how the generated `gui/` folder is one module),
*webview* (the window, its dialogs and the module the generated code uses) and *Making an app: cgrc app* (the
`cgrc app dev` and `cgrc app build` commands the designer runs for you).

The manual has these chapters:

* **Getting started** installs nothing new: it shows how to start the designer, what is in its window, and walks
  through a first app, from an empty project to a running program.
* **Projects** explains how a design belongs to a cgr app project: New, Open, Save and Save As, the icon of the app,
  and running and building it.
* **Designing the GUI** covers placing, selecting, moving and resizing items, the object inspector, and the preview.
* **Items: what they share** lists the properties and methods every item has, and the chapters **Containers**,
  **Input items** and **Display items** have a section per item: what it does, a picture, its properties, its events
  with their handlers, and its methods.
* **Layout** explains how FlexBox and GridBox arrange their items, and how splitters share the room.
* **Style, fonts, borders and colours** covers the CSS-like style of items, the fonts, borders, and the colour theme.
* **Writing the code** explains the handlers of events, the `App` that keeps your data, and the methods that change
  and read items while the app runs.
* **How it works** shows what Save writes and how the generated code, the page and your program work together.

**Conventions.** Names of commands and properties are in **bold**, code and file names in a fixed-width font.
Shortcuts are written for Windows and Linux (Ctrl); on a Mac the designer also takes Cmd.
