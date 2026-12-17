# The menu bar {#menubar}

A window can have a **menu bar**: File, Edit, Help, with their commands, shortcuts and separators. **MenuBar** in the
Containers of the components panel opens the menu editor; without a menu bar yet it starts one with a File menu. A
click on a menu of the menu bar, which the designer shows above the GUI once it has one, opens the editor too.

{{pic:items/menueditor.png}}

The editor shows the menus and their entries as a tree. Its buttons:

| Button | |
| --- | --- |
| + Menu | A menu of the menu bar (File, Edit, ...), after the one that holds the selection. |
| + Command | A command: into the selected menu, or after the selected entry. |
| + Separator | A line between commands. |
| + Submenu | A menu inside the selected menu (Recent ▸). |
| ↑ ↓ | Moves the entry up or down among its neighbours (also Alt+Up and Alt+Down). |
| ← → | Moves the entry out of its menu, or into the menu just above it (Alt+Left, Alt+Right). |
| Delete | Deletes the entry, a menu with everything in it (also the Delete key). |

The menu bar holds menus only: a command goes into a menu. The arrow keys select another entry, Esc closes the editor,
and Undo and Redo work as everywhere else.

**Properties** of a command:

| Property | |
| --- | --- |
| Caption | Its text. `&` before a letter makes it the one for Alt: `&Open…` opens with Alt+F, O (`&&` is an `&` itself). Menus have a caption too. |
| Name | Its name in the code: `g.MenuOpen`. It follows the caption (`&Save as…` gives `MenuSaveAs`) until you change it yourself; it cannot be the name of an item. |
| Shortcut | Keys that run it from anywhere in the window, also while a field in the page has the focus: Ctrl+O, Ctrl+Shift+S, Alt+Enter, F5, Ctrl+Plus. Press the keys in the field, or type them. Two commands cannot have the same one. |
| Handler | The method of `GUI` it runs, `MenuOpenClick` by default; empty for none. `</>` opens it in VS Code. |
| Enabled | Whether it can be used; a disabled command is grey, and its shortcut does nothing either. |

A command runs its handler, as a Button does, in `gui/handlers.cgr`:

```cgr
// MenuOpenClick handles OnClick of MenuOpen.
func (g GUI) MenuOpenClick(values map<string, json.Value>) Result<bool, string> {
	files := g.app.w.openFiles("Open")
	...
	return Ok(true)
}
```

`values` holds the values of the input items, as for a Button. A Button and a command can share one handler: give
both the same handler name (Save in a toolbar and File ▸ Save, say).

In the code every command is a field of `GUI` of the type `MenuCommand`:

| Method | |
| --- | --- |
| `name() string` | Gives the name of the command in the designer. |
| `setEnabled(enabled bool)` | Makes the command usable (true) or greys it out (false), with its shortcut. |
| `getEnabled() bool` | Reports whether the command can be used. |
| `setCaption(caption string)` | Sets its text in the menu (`&` marks the letter for Alt). |
| `getCaption() string` | Gives its text in the menu. |

```cgr
g.MenuSave.setEnabled(g.app.changed)
```

The menu bar is the native one of the window: on Windows and in GTK it is above the page, so the window is that much
higher than the GUI. The generated code gives the window the menu bar when the GUI is attached
(`webview.Window.setMenu`); a design without one leaves the menu of the window alone, so a menu made in `main.cgr` keeps
working. Context menus and the tray are made in the code (`w.onContextMenu`, `w.setTray` in the module *webview* of the
cgr Programmer's Manual).
