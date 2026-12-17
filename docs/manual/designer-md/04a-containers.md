# Containers {#containers}

Containers hold other items. Panel, GroupBox, Collapse, Dialog and Window place them freely, each at its own Left and Top; FlexBox and GridBox place them in order, and Pages shows one Page at a time. The Splitter is listed here too: it is not a container, but it shares the room of a FlexBox between two items. Every container also has the methods `validate() bool` and `clearChecks()`, which check the input items in it ([Checking input](#checks)).

## Accordion {#item-accordion}

Collapses under each other, joined: opening one closes the others, unless Multiple open is ticked. A new Accordion starts with three Collapses, the first open; add more by putting a Collapse in it (it takes the full width). Each Collapse keeps its own OnChange.

{{pic:items/Accordion.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Multiple open | Several Collapses may be open at the same time. | false |

A new Accordion is 300 × auto pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Accordion has no events.

**Methods**

Only those of every item ([Common to all items](#items-common)): `g.Accordion1.setVisible(false)`, …

## Card {#item-card}

A container for one subject, as on a dashboard: a header with an avatar (initials), a title and a subtitle, and below it the items you put in it, such as text and a row of buttons. Leave the top 56 pixels to the header.

{{pic:items/Card.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Title | The title in the header. | its name (Card1) |
| Subtitle | The line under the title (empty: none). | (empty) |
| Avatar | Initials in a circle before the title (empty: none). | (empty) |

A new Card is 280 × 180 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Card has no events.

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the title of the card. |
| `getCaption() string` | Gives the title of the card. |
| `setSubtitle(subtitle string)` | Sets the line under the title ("": none). |
| `getSubtitle() string` | Gives the line under the title. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Card1.setCaption(…)`.

## Collapse {#item-collapse}

An accordion item: a header with its Caption that opens and closes it, and its items below the header. Closed, only the header shows; in a FlexBox column the items after it move up. Place its items below the header (36 pixels).

{{pic:items/Collapse.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text of its header. | its name (Collapse1) |
| Open | Whether it is open (in the designer it always shows open). | true |

A new Collapse is 260 × 140 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user opens or closes it.

```cgr
func (g GUI) Collapse1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setOpen(open bool)` | Opens (true) or closes (false) it. |
| `getOpen() bool` | Gives opens (true) or closes (false) it. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Collapse1.setCaption(…)`.

## Dialog {#item-dialog}

A modal dialog: a window over the app's window, which cannot be used until the dialog is closed. **Dialog** in the components panel adds one, on a page of its own; the tabs above the GUI switch between the pages, and selecting an item in the object tree shows its page. A Button in a dialog can close it without code (**Close dialog**). `show()` opens it; when it is closed its OnClose handler runs and `getResult()` tells how. It does not wait for the answer: a handler that waited would hold up the handlers of the dialog's own items. For a plain question ("Are you sure?") the native message dialogs of the window are enough: `g.app.w.ask(...)`.

{{pic:items/Dialog.png}}

```cgr
func (g GUI) ButtonDeleteClick(values map<string, json.Value>) Result<bool, string> {
	g.Dialog1.show()
	return Ok(true)
}

func (g GUI) Dialog1Close(values map<string, json.Value>) Result<bool, string> {
	if g.Dialog1.getResult() == "yes" {
		// delete it
	}
	return Ok(true)
}
```

The items of a dialog are fields of `GUI` like all others, so the program can fill in its fields before `show()` and
read them in OnClose. It is shown as an HTML `<dialog>` in the app's window, with the theme of the GUI: the window
behind it is dimmed (`background.overlay`), and the keyboard stays in the dialog.

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | Its title. | its name (Dialog1) |
| Closable | A close button (×); in a Dialog also Esc closes it. | true |

Its Width and Height are those of its content, below its title bar: 360 × 180 for a new one.

**Events**

* **OnClose** runs when it is closed: by a Button with Close dialog, its close button, Esc, or `close`. It gets this handler as soon as it is placed.

```cgr
func (g GUI) Dialog1Close(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `show()` | Opens the dialog over the GUI. It is modal: the rest of the window cannot be used until it is closed, by a Button with Close dialog set, the close button, Esc, or close. Then its OnClose handler runs, and getResult gives how it was closed. |
| `close(result string)` | Closes the dialog with result, which getResult gives (and its OnClose handler runs). |
| `isOpen() bool` | Reports whether the dialog is shown. |
| `getResult() string` | Gives how the dialog was closed the last time: the Close dialog of the Button that closed it ("ok", "cancel", ...), the result given to close, or "" for the close button and Esc. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Dialog1.setCaption(…)`.

## Drawer {#item-drawer}

A panel that slides in from the left or right side of the window, over the GUI, as high as the window: for a menu or settings. It works as a Dialog: **Drawer** in the components panel adds one on a page of its own, `show()` opens it, and a click beside it, Esc or its close button closes it (then OnClose runs). Width is its width; Height is only for designing it.

{{pic:items/Drawer.png}}

```cgr
func (g GUI) ButtonMenuClick(values map<string, json.Value>) Result<bool, string> {
	g.Drawer1.show()
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text it shows. | its name (Drawer1) |
| Side | The side it slides in from: `left` or `right`. | `left` |
| Closable | A close button (×); in a Dialog also Esc closes it. | true |

Its Width is its width; it is as high as the window (280 × 360 for a new one, while you design it).

**Events**

* **OnClose** runs when it is closed: by a click beside it, Esc, its close button, a Button with Close dialog, or `close`.

```cgr
func (g GUI) Drawer1Close(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `show()` | Opens the drawer over the GUI. It is modal: the rest of the window cannot be used until it is closed, by a Button with Close dialog set, the close button, Esc, or close. Then its OnClose handler runs, and getResult gives how it was closed. |
| `close(result string)` | Closes the drawer with result, which getResult gives (and its OnClose handler runs). |
| `isOpen() bool` | Reports whether the drawer is shown. |
| `getResult() string` | Gives how the drawer was closed the last time: the Close dialog of the Button that closed it ("ok", "cancel", ...), the result given to close, or "" for the close button and Esc. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Drawer1.setCaption(…)`.

## FlexBox {#item-flexbox}

Lays out its items in a row or a column, as CSS flexbox: they keep their order instead of a Left and Top, and can share the room (Grow) or wrap. A new FlexBox fills its parent (Width and Height `100%`), so a GUI that resizes with its window starts with one. See also [Layout](#layout).

{{pic:items/FlexBox.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Direction | Row or column (`flex-direction`): `row`, `row-reverse`, `column`, `column-reverse`. | `row` |
| Wrap | Whether items go on to a next row or column when there is no room (`flex-wrap`). | `nowrap` |
| Justify content | Where the items go along the direction (`justify-content`): `start`, `center`, `end`, or the room spread between them. | `start` |
| Align items | Where the items go across the direction (`align-items`); `stretch` makes them as wide (in a column) or high (in a row) as the FlexBox. | `center` |
| Align content | With Wrap: where the rows or columns go (`align-content`). | (empty) |
| Gap | The room between the items: one length, or two (between rows, between columns). | 8 |
| Frame | A light border in the style of the GUI. | false |

A new FlexBox is 100% × 100% pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A FlexBox has no events.

**Methods**

Only those of every item ([Common to all items](#items-common)): `g.FlexBox1.setVisible(false)`, …

## GridBox {#item-gridbox}

Lays out its items in columns of equal width, row after row. An item in it is as wide as its column and keeps its own Height.

{{pic:items/GridBox.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Columns | The number of columns (1 to 24). | 2 |
| Gap | The room between the items: one length, or two (between rows, between columns). | 8 |
| Frame | A light border in the style of the GUI. | false |

A new GridBox is 240 × 120 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A GridBox has no events.

**Methods**

Only those of every item ([Common to all items](#items-common)): `g.GridBox1.setVisible(false)`, …

## GroupBox {#item-groupbox}

A frame with a caption, around items that belong together. Its items keep their own Left and Top.

{{pic:items/GroupBox.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text it shows. | its name (GroupBox1) |

A new GroupBox is 200 × 120 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A GroupBox has no events.

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |

And those of every item ([Common to all items](#items-common)). In the code: `g.GroupBox1.setCaption(…)`.

## Indicator {#item-indicator}

Puts a badge on a corner or side of the control inside it: a count such as `99+`, or a dot when the badge text is empty. It is sized `auto`, as large as its control, so the badge sits on that control. Put one control in it.

{{pic:items/Indicator.png}}

```cgr
g.Indicator1.setText(strings.itoa(unread)) // "" shows a dot
g.Indicator1.setBadgeVisible(unread > 0)
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Badge | The text of the badge, such as a count; empty: a dot. | `1` |
| Show badge | Whether the badge is shown. | true |
| Position | Where the badge sits: `top-end` (the default) to `bottom-start`. | `top-end` |
| Badge color | The colour of the badge. | `status.error` |
| Badge text | The colour of the text in the badge. | `status.onError` |

A new Indicator is auto × auto pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Indicator has no events.

**Methods**

| Method | |
| --- | --- |
| `setText(text string)` | Sets the text of the badge, such as a count ("": a dot). |
| `getText() string` | Gives the text of the badge, such as a count ("": a dot). |
| `setBadgeVisible(visible bool)` | Shows (true) or hides (false) the badge. |
| `getBadgeVisible() bool` | Reports whether the badge is shown. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Indicator1.setText(…)`.

## MenuBar {#item-menubar}

The menu bar of the window: File, Edit, Help, with commands, shortcuts and separators. It is not placed on the GUI:
**MenuBar** in the components panel opens the menu editor (with a File menu to start with), and the designer shows the
menu bar above the GUI. Its commands run handlers and are fields of `GUI` (`g.MenuOpen.setEnabled(false)`). See
[The menu bar](#menubar).

## Page {#item-page}

A page of a Pages container: its Caption is the text of its tab, and it fills the room below the tabs. Place items on it as on a Panel. Hiding a page (Visible off) also hides its tab.

{{pic:items/Page.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text of its tab. | its name (Page1) |

It takes its size from its Pages container; it has no position and size of its own.

**Events**

A Page has no events.

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text of its tab. |
| `getCaption() string` | Gives the text of its tab. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Page1.setCaption(…)`.

## Pages {#item-pages}

A tab per Page, and the page of the chosen tab below the tabs: it switches pages without code. A new Pages container has two pages; add more with **Page** from the components panel (dropped on it, or double-clicked with it selected). In the designer, click a tab to select its page and design it; the object tree shows the pages in their order, and dragging a page there changes the order of the tabs. Put the items on a page, not on the Pages container itself.

{{pic:items/Pages.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Page | The page shown when the GUI starts: 0 is the first. | 0 |
| Frame | A light border in the style of the GUI. | true |

A new Pages is 340 × 220 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user clicks the tab of another page.

```cgr
func (g GUI) Pages1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setItemIndex(index int)` | Shows the page at index (0 is the first). |
| `getItemIndex() int` | Gives the index of the page shown (0 is the first). |

And those of every item ([Common to all items](#items-common)). In the code: `g.Pages1.setItemIndex(…)`.

## Panel {#item-panel}

A plain area that holds items, each at its own Left and Top. With **Frame** it has a light border; without, it only groups items (to move, hide or disable them together).

{{pic:items/Panel.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Frame | A light border in the style of the GUI. | true |

A new Panel is 200 × 120 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Panel has no events.

**Methods**

Only those of every item ([Common to all items](#items-common)): `g.Panel1.setVisible(false)`, …

## Splitter {#item-splitter}

A bar between two items of a FlexBox that the user drags to share the room between them: in a row it is a vertical bar, in a column a horizontal one. It resizes the item before it, unless only that one has Grow (then the one after it). It can only be placed in a FlexBox; give one of its neighbours Grow, and the FlexBox Align items `stretch`. Double-clicking Splitter in the components panel puts it right after the selected item of a FlexBox, and in the object tree you can drag it between two items.

{{pic:items/Splitter.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Thickness | The width of the bar, in pixels (1 to 40). | 6 |
| Min size | The smallest size, in pixels, it leaves either neighbour. | 40 |

It takes its size from its FlexBox and its Thickness; it has no Width and Height of its own.

**Events**

A Splitter has no events.

**Methods**

Only those of every item ([Common to all items](#items-common)): `g.Splitter1.setVisible(false)`, …

## Toolbar {#item-toolbar}

A bar of buttons at the top of a window or panel: it places its items in a row, with a light background and a line under it. Put IconButtons in it, with a Divider (vertical) between groups; Justify content `end` puts them on the right.

{{pic:items/Toolbar.png}}

```cgr
func (g GUI) ButtonBoldClick(values map<string, json.Value>) Result<bool, string> {
	weight := ""
	if g.ButtonBold.getChecked() {
		weight = "bold"
	}
	g.Memo1.setStyle("font-weight", weight)
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Justify content | Where the items go along the direction (`justify-content`): `start`, `center`, `end`, or the room spread between them. | `start` |
| Gap | The room between the items: one length, or two (between rows, between columns). | 2 |

A new Toolbar is 100% × 40 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Toolbar has no events.

**Methods**

Only those of every item ([Common to all items](#items-common)): `g.Toolbar1.setVisible(false)`, …

## Window {#item-window}

A window of its own, next to the window of the app: a tool window, a second view, settings that stay open while the
user works. Unlike a Dialog it is not modal: both windows can be used at the same time. **Window** in the components
panel (or **+ Window** above the GUI) adds one, on a page of its own, designed like the GUI; the tabs above the GUI
switch between the pages.

{{pic:items/Window.png}}

```cgr
func (g GUI) ButtonSettingsClick(values map<string, json.Value>) Result<bool, string> {
	g.EditName.setText(g.app.name) // its items can be filled in before it opens
	return g.Settings.show()
}

func (g GUI) ButtonCloseClick(values map<string, json.Value>) Result<bool, string> {
	g.app.name = g.EditName.getText()
	g.Settings.close()
	return Ok(true)
}
```

The items of a Window are fields of `GUI` like all others, and their handlers are methods of `GUI` too: a handler of
an item in the Window can change the GUI, and the other way round. Their getters and setters work also while the
Window is closed: it shows them when it opens, and opened again it has what the user typed before. The `values` of a
handler hold the input items of all windows.

`show()` opens the Window in a window of its own (or brings it to the front when it is open), centred on the screen,
with the size of its page and its Caption as title. The window has the icon and the theme of the app. It does not
wait: the program goes on while it is open. When the window of the app closes, the program ends, and its Windows close
with it. Dialogs and Drawers open over the window of the app; the menu bar is that of the window of the app too.

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The title of the window. | its name (Window1) |
| Fixed size | The user cannot change its size. | false |

Its Width and Height are those of its page, the window's inside: 400 × 300 for a new one. In the Style section,
Background is the colour of its page (the theme's `background.primary`, as the GUI).

**Events**

* **OnClose** runs when the user closes the window (its close button, Alt+F4), after it closed. `close()` in the
  program does not run it.

```cgr
func (g GUI) Window1Close(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the title of the window. |
| `getCaption() string` | Gives the title of the window. |
| `show() Result<bool, string>` | Opens the window (or brings it to the front), with its items as they are now. An error when the GUI is not attached yet. |
| `close()` | Closes the window; its items keep their values. |
| `isOpen() bool` | Reports whether the window is open. |
| `toast(text, variant string)`, `toastFor(text, variant string, seconds float)` | A Snackbar message in the window, as `g.toast` in that of the app. |
| `window() Option<webview.Window>` | The window itself while it is open, for the rest of `webview.Window`: `bounds`, `setPosition`, `maximize`, its file and message dialogs, ... |
| `validate() bool`, `clearChecks()` | The input checks of its items ([Checking input](#checks)). |

`setVisible(false)` hides an open Window without closing it, `setVisible(true)` shows it again. And those of every
item ([Common to all items](#items-common)). In the code: `g.Window1.show()`.
