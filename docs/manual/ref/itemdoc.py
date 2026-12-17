#!/usr/bin/env python3
"""Writes the item reference of the cgr GUI Designer Manual (designer-md/04*.md): a section per container and widget,
with what it does, a picture, its properties, its handlers and its methods.

The properties, defaults and events come from the designer (frontend/src/widgets.ts, dumped by dump.cjs into
types.json), the methods and their descriptions from a generated gui/gui.cgr with every type (gui.cgr), and the
pictures from the generated GUI (shots.js). The descriptions below are written by hand.

    node dump.cjs && python3 designs.py && cgrc -run gen_ref.cgr && node shots.js && python3 itemdoc.py
"""
import json, re, os

REF = os.path.dirname(os.path.abspath(__file__))
OUT = os.environ.get('MANUAL', '/tmp/manual') + '/designer-md'
T = json.load(open(f'{REF}/types.json'))
TYPES = T['types']
GUI = open(f'{REF}/gui.cgr').read()

# ---------------------------------------------------------------- what each item is (by hand)
ABOUT = {
    # containers
    'GroupBox': 'A frame with a caption, around items that belong together. Its items keep their own Left and Top.',
    'Panel': 'A plain area that holds items, each at its own Left and Top. With **Frame** it has a light border; without, it only groups items (to move, hide or disable them together).',
    'FlexBox': 'Lays out its items in a row or a column, as CSS flexbox: they keep their order instead of a Left and Top, and can share the room (Grow) or wrap. A new FlexBox fills its parent (Width and Height `100%`), so a GUI that resizes with its window starts with one. See also [Layout](#layout).',
    'GridBox': 'Lays out its items in columns of equal width, row after row. An item in it is as wide as its column and keeps its own Height.',
    'Collapse': 'An accordion item: a header with its Caption that opens and closes it, and its items below the header. Closed, only the header shows; in a FlexBox column the items after it move up. Place its items below the header (36 pixels).',
    'Indicator': 'Puts a badge on a corner or side of the control inside it: a count such as `99+`, or a dot when the badge text is empty. It is sized `auto`, as large as its control, so the badge sits on that control. Put one control in it.',
    'Dialog': 'A modal dialog: a window over the app\'s window, which cannot be used until the dialog is closed. **Dialog** in the components panel adds one, on a page of its own; the tabs above the GUI switch between the pages, and selecting an item in the object tree shows its page. A Button in a dialog can close it without code (**Close dialog**). `show()` opens it; when it is closed its OnClose handler runs and `getResult()` tells how. It does not wait for the answer: a handler that waited would hold up the handlers of the dialog\'s own items. For a plain question (\"Are you sure?\") the native message dialogs of the window are enough: `g.app.w.ask(...)`.',
    'Pages': 'A tab per Page, and the page of the chosen tab below the tabs: it switches pages without code. A new Pages container has two pages; add more with **Page** from the components panel (dropped on it, or double-clicked with it selected). In the designer, click a tab to select its page and design it; the object tree shows the pages in their order, and dragging a page there changes the order of the tabs. Put the items on a page, not on the Pages container itself.',
    'Page': 'A page of a Pages container: its Caption is the text of its tab, and it fills the room below the tabs. Place items on it as on a Panel. Hiding a page (Visible off) also hides its tab.',
    'Splitter': 'A bar between two items of a FlexBox that the user drags to share the room between them: in a row it is a vertical bar, in a column a horizontal one. It resizes the item before it, unless only that one has Grow (then the one after it). It can only be placed in a FlexBox; give one of its neighbours Grow, and the FlexBox Align items `stretch`. Double-clicking Splitter in the components panel puts it right after the selected item of a FlexBox, and in the object tree you can drag it between two items.',
    # input
    'Button': 'A push button. In a Dialog, **Close dialog** makes it close the dialog with that result.',
    'Edit': 'A field for one line of text, or a password.',
    'Memo': 'A field for text of several lines.',
    'CheckBox': 'A box to tick, with a caption.',
    'Switch': 'An on/off toggle with a caption: the same as a CheckBox, in the look of a switch.',
    'RadioButton': 'One choice out of several: RadioButtons with the same **Group** form one choice, and ticking one clears the others.',
    'ComboBox': 'A drop-down list to choose one entry from. Without a choice it shows its first entry.',
    'ListBox': 'A list that shows its entries, to choose one from.',
    'Slider': 'A number chosen by dragging, in whole steps from Min to Max.',
    'NumberEdit': 'A field for a number, with − and + buttons that change it by Step. The number stays within Min and Max.',
    'TreeView': 'A tree of items that open and close, as folders and files. Each line of Items is an item; two spaces (or a tab) more than the line above put it under that line, so the indentation is the tree. A click selects an item (OnChange); its arrow, a double click or Enter opens or closes a branch; the arrow keys move through the tree, Right opens, Left closes or goes up. With Checkboxes every item has a tick box: ticking a branch ticks all below it, a branch with all its items ticked is ticked, and one with some shows a dash; after every tick OnCheck runs. The program knows an item by its path, the texts from the top joined with `/`: `getSelectedPath()` gives `Documents/Reports/2026.pdf`, `getTicked()` the paths of the ticked items, and Ticked in the designer (or `setTicked`) takes paths too.',
    'Card': 'A container for one subject, as on a dashboard: a header with an avatar (initials), a title and a subtitle, and below it the items you put in it, such as text and a row of buttons. Leave the top 56 pixels to the header.',
    'Accordion': 'Collapses under each other, joined: opening one closes the others, unless Multiple open is ticked. A new Accordion starts with three Collapses, the first open; add more by putting a Collapse in it (it takes the full width). Each Collapse keeps its own OnChange.',
    'Toolbar': 'A bar of buttons at the top of a window or panel: it places its items in a row, with a light background and a line under it. Put IconButtons in it, with a Divider (vertical) between groups; Justify content `end` puts them on the right.',
    'Drawer': 'A panel that slides in from the left or right side of the window, over the GUI, as high as the window: for a menu or settings. It works as a Dialog: **Drawer** in the components panel adds one on a page of its own, `show()` opens it, and a click beside it, Esc or its close button closes it (then OnClose runs). Width is its width; Height is only for designing it.',
    'IconButton': 'A button with an icon, and a caption if you like: for toolbars. Icon chooses one of the icons below; Look is `ghost` (no frame), `outline` or `solid`. With Toggle it stays pressed until it is clicked again (Bold, Italic): `getChecked()` tells whether it is pressed, also in OnClick.\\n\\nThe icons: ',
    'Autocomplete': 'A field that suggests as you type: the items that contain the text show in a list under it, the matching part in bold. The arrow keys and Enter, or a click, choose one; OnChange runs when an item is chosen or the typed text is kept (Enter, or leaving the field). For a list too long for the design, OnType runs a moment after the user stops typing, with `getTyped()`: the handler looks up what fits and gives it with `setItems`, and the list shows it at once.',
    'ChipSet': 'Chips with a × to remove them, and a field to add one: tags, labels, recipients. Enter or a comma adds what is typed; Backspace in the empty field removes the last chip; OnChange runs after every change and `getItems()` gives the chips. Without Editable it only shows them.',
    'ColorPicker': 'A colour: a swatch that opens the colour dialog of the system, and the colour as text (`#2563eb`) that can be typed. OnChange runs when the colour changes; `getValue()` gives it as `#rrggbb`.',
    'HtmlView': 'Formatted text from the program: headings, paragraphs, lists, tables, code, pictures, links, in the fonts and colours of the theme. `setHtml` gives it new HTML, for example made with the module *template* or converted from Markdown. Scripts and event handlers in it are left out; links open in the browser of the system, and `#name` links go to that part of the text.',
    'Chart': 'A chart of numbers, drawn for its size, in the colours of the theme; pointing at a bar, point, slice, cell or flow shows its value, and clicking it runs OnSelect. Kind chooses the chart, as in MudBlazor, and `setKind` switches it while the app runs, with the same data (what MudBlazor calls the universal chart): `line`, `bar` (the series side by side), `stackedBar` (on top of each other), `pie`, `donut` (with the total in the middle), `rose` (equal sectors whose area grows with the value), `radar` (a spoke per label, a polygon per series), `scatter` (points by x and y), `timeSeries` (a line chart along a time axis), `heatMap` (a grid of cells, darker for higher values) and `sankey` (flows between nodes).\n\nSeries has a line per series: its name, `|`, and a value per label: `Sales | 12, 19, 15`. A pie, donut or rose shows the first series, a slice per label; a heat map a row per series and a column per label. A time series takes its times from the labels (`2026-01-05`, `2026-01-05 14:30`), or each value has its own: `Temp | 2026-11-20 08:00: 4, 2026-11-20 12:00: 9`. A scatter plot has points of an x and a y: `Men | 170 68, 175 74`. A Sankey diagram has a line per flow: `Salary -> Budget | 3000`; the nodes follow from the flows, sources on the left. In the designer, a Chart that still has sample data gets a sample that fits when you change Kind (flows for a Sankey diagram, points for a scatter plot); data of your own stays. The program changes a series with `setValues(\"Sales\", values)` (a time series with `setPoints`, a scatter plot with `setPointsXY`, a flow with `setFlow`), and the whole chart with `setLabels`, `setSeries` and `setKind`.',
    'DataGrid': 'A table the user can work with: a click on a column header sorts by it (up, down, then back to the order of the data), the fields under the headers filter the rows, and a double click (or Enter, or F2, on the selected row) edits a cell in place. Enter or leaving the cell keeps the new value, Esc puts the old one back, Tab goes on to the next cell; after every change OnEdit runs. A click selects a row (OnChange); the arrow keys move the selection. Sorting and filtering only change what is shown: `getRows()` gives the rows in their own order, as the user edited them, and `getItemIndex()`, `getEditedRow()` and the rows of `getCell` count in that order.\n\nEach line of Columns is a column: its title, and after `|` its type and flags. The types are `text` (the default), `number` (right-aligned, sorted as numbers, edited in a number field), `date` (as `2026-11-25`, edited with a date picker) and `check` (a tick box, ticked with `true`, `yes`, `1` or `x`; the user ticks it in place); `readonly` keeps the user from changing the column. For example `Age | number` or `Id | number, readonly`. A filter field takes text that a cell contains (any case); for number and date columns also `> 30`, `<= 2026-06-30`, `= 5` or `!= 0`; a check column has All, yes and no. Every cell is text for the program: `setCell(row, column, "29")`.',
    'DateRange': 'A field for a range of days: from one date to another, as for a stay or a report period. A click opens a calendar of two months: the first click chooses the first day, the second the last (the days between are marked while you point), then it closes and OnChange runs. Clear empties it; Esc or a click elsewhere keeps the range it had. The field shows the dates in the language of the system; the program gets them as text: `2026-12-21`.',
    'DateEdit': 'A field for a date or time, with the date and time picker of the system. Mode chooses what is entered; the value is text in the format of HTML: `2026-11-25`, `14:30`, `2026-11-25T14:30`, `2026-11` or `2026-W48`.',
    'Rating': 'Stars to click, to give a number from 0 to Max. Clicking the stars it already has takes them away (0).',
    'PinInput': 'A code in separate boxes, such as a PIN or a code from a message. Typing moves to the next box, Backspace to the previous one, and a pasted code fills all boxes.',
    'Tabs': 'A row of tabs to choose one from. It shows only the tabs: for tabs with pages, a [Pages](#item-pages) container does everything without code. With Tabs you show the page of the chosen tab yourself, for example a Panel per tab, made visible in the OnChange handler (in the designer, untick Visible of all panels but one: the eye in the object tree shows the panel you work on).',
    'Pagination': 'Buttons to go to a page: the previous and next page, and the page numbers (with … between when there are many).',
    'MenuButton': 'A button with a drop-down menu of entries. Choosing an entry closes the menu and runs OnChange; `getSelected()` gives the entry.',
    'Link': 'Text that is clicked as a link. With a Url it opens that address in the browser of the system (`https://`, `http://` or `mailto:`); its OnClick handler runs as well.',
    'FileChooser': 'Lets the user choose files: a field that shows the names of the chosen files, with a button that opens the file dialog of the system, and onto which files can be dropped from the file manager (it lights up while they are dragged over it). Sized larger it is a drop zone. The program gets the full paths, with `/` also on Windows.',
    # display
    'Label': 'A line of text.',
    'Image': 'A picture: a file of the frontend (`frontend/src/assets`), a web address or a `data:` URL. Its OnClick handler makes it a picture to click.',
    'ProgressBar': 'How far some work has got, as a bar from 0 to Max.',
    'RadialProgress': 'How far some work has got, as a ring, with the percentage in it.',
    'Loading': 'An animation that shows that something is busy, as large as fits its box, in its Text color. Show it while work is going on with `setVisible(true)`. A disabled Loading item stands still.',
    'Badge': 'A short label in colour, such as "New" or a count: solid, soft or outlined.',
    'Status': 'A coloured dot, with an optional caption: online, busy, an error. With Pulse the dot pulses.',
    'Alert': 'A message in a coloured box with an icon: information, success, a warning or an error. Closable, it has a close button that hides it and runs OnClose.',
    'Avatar': 'A picture of a person, or initials when there is no picture: round, rounded or square.',
    'Kbd': 'Keys of the keyboard, such as a shortcut: `Ctrl+Shift+S` shows three keys.',
    'Divider': 'A line between parts of the GUI, with an optional text in the middle (such as "or").',
    'Stat': 'A number with what it means: a title, the value in large print, and a description below it.',
    'Steps': 'The steps of a process, numbered: those before Current are done (ticked), Current is highlighted.',
    'Skeleton': 'A shimmering placeholder that stands for content that is still loading: a box, a circle or lines of text.',
    'Table': 'Rows of cells under column headers; clicking a row selects it and runs OnChange. In the designer, Rows are sample rows to see the layout; the program gives it its real rows with `setRows`.',
}

# examples that show an item in use, after what it does (by hand)
EXAMPLE = {
    'Dialog': """```cgr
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
behind it is dimmed (`background.overlay`), and the keyboard stays in the dialog.""",
    'Tabs': """```cgr
func (g GUI) Tabs1Change(values map<string, json.Value>) Result<bool, string> {
	g.PanelGeneral.setVisible(g.Tabs1.getItemIndex() == 0)
	g.PanelAdvanced.setVisible(g.Tabs1.getItemIndex() == 1)
	return Ok(true)
}
```""",
    'Table': """```cgr
g.Table1.setColumns([]string{"Name", "Role"})
g.Table1.setRows([][]string{[]string{"Ada", "Admin"}, []string{"Linus", "Editor"}})
row := g.Table1.getItemIndex() // -1: none selected
```""",
    'FileChooser': """```cgr
func (g GUI) FileChooser1Change(values map<string, json.Value>) Result<bool, string> {
	text := os.readFile(g.FileChooser1.getFile())?
	g.Memo1.setText(text)
	return Ok(true)
}
```""",
    'TreeView': """```cgr
func (g GUI) TreeView1Change(values map<string, json.Value>) Result<bool, string> {
	g.Label1.setCaption(g.TreeView1.getSelectedPath()) // "Documents/Reports/2026.pdf"
	return Ok(true)
}

// the program fills the tree: two spaces per level
g.TreeView1.setItems([]string{"Documents", "  Reports", "    2026.pdf", "Music"})
```""",
    'Toolbar': """```cgr
func (g GUI) ButtonBoldClick(values map<string, json.Value>) Result<bool, string> {
	weight := ""
	if g.ButtonBold.getChecked() {
		weight = "bold"
	}
	g.Memo1.setStyle("font-weight", weight)
	return Ok(true)
}
```""",
    'Drawer': """```cgr
func (g GUI) ButtonMenuClick(values map<string, json.Value>) Result<bool, string> {
	g.Drawer1.show()
	return Ok(true)
}
```""",
    'Autocomplete': """```cgr
// a long list: look up what fits what is typed
func (g GUI) Autocomplete1Type(values map<string, json.Value>) Result<bool, string> {
	g.Autocomplete1.setItems(g.app.customers.search(g.Autocomplete1.getTyped(), 20))
	return Ok(true)
}

func (g GUI) Autocomplete1Change(values map<string, json.Value>) Result<bool, string> {
	g.Label1.setCaption("Chosen: " + g.Autocomplete1.getText())
	return Ok(true)
}
```""",
    'ChipSet': """```cgr
func (g GUI) ChipSet1Change(values map<string, json.Value>) Result<bool, string> {
	g.app.tags = g.ChipSet1.getItems()
	return Ok(true)
}
```""",
    'HtmlView': """```cgr
t := template.parseHTML("<h2>{{.name}}</h2><p>{{.text}}</p>")?
g.HtmlView1.setHtml(t.render(json.toValue(person))?)
```""",
    'IconButton': """{{pic:items/icons.png}}

```cgr
func (g GUI) IconButton1Click(values map<string, json.Value>) Result<bool, string> {
	g.app.save()?
	g.toast("Saved", "success")
	return Ok(true)
}
```""",
    'Chart': """```cgr
// in a handler, or a coroutine: new numbers for a series (the chart draws them at once)
g.Chart1.setValues("Sales", []float{12.0, 19.0, 15.0, 25.0, 22.0, 30.0})

func (g GUI) Chart1Select(values map<string, json.Value>) Result<bool, string> {
	month := g.Chart1.getLabels()[g.Chart1.getPickedIndex()]
	g.Label1.setCaption(g.Chart1.getPickedSeries() + " in " + month)
	return Ok(true)
}
```""",
    'DataGrid': """```cgr
func (g GUI) DataGrid1Edit(values map<string, json.Value>) Result<bool, string> {
	row := g.DataGrid1.getEditedRow()
	if g.DataGrid1.getEditedColumn() == 2 && conv.atoi(g.DataGrid1.getCell(row, 2)).isErr() {
		g.DataGrid1.setCell(row, 2, "0") // not a whole number: put a valid one back
	}
	g.Label1.setCaption("Changed: " + g.DataGrid1.getCell(row, 0))
	return Ok(true)
}
```""",
    'DateRange': """```cgr
func (g GUI) DateRange1Change(values map<string, json.Value>) Result<bool, string> {
	from := g.DateRange1.getFrom() // "2026-12-21", or "" when cleared
	to := g.DateRange1.getTo()
	g.Label1.setCaption("From " + from + " to " + to)
	return Ok(true)
}
```""",
    'Indicator': """```cgr
g.Indicator1.setText(conv.itoa(unread)) // "" shows a dot
g.Indicator1.setBadgeVisible(unread > 0)
```""",
    'Loading': """```cgr
g.Loading1.setVisible(true)  // while the work goes on
```""",
}

# what an event of a type means
EVENTS = {
    ('*', 'OnClick'): 'when the user clicks it',
    ('Edit', 'OnChange'): 'while the user types: after every change of the text',
    ('Memo', 'OnChange'): 'while the user types: after every change of the text',
    ('Slider', 'OnChange'): 'while the user drags it',
    ('PinInput', 'OnChange'): 'after every character typed or removed',
    ('MenuButton', 'OnChange'): 'when the user chooses an entry of the menu',
    ('Autocomplete', 'OnChange'): 'when an item is chosen, or typed text is kept with Enter or by leaving the field',
    ('*', 'OnType'): 'a moment after the user stops typing: `getTyped()` gives the text, and the handler may give new items with `setItems`',
    ('ChipSet', 'OnChange'): 'when a chip is added or removed',
    ('Drawer', 'OnClose'): 'when it is closed: by a click beside it, Esc, its close button, a Button with Close dialog, or `close`',
    ('IconButton', 'OnClick'): 'when the user clicks it (a toggle button has already changed: see `getChecked()`)',
    ('TreeView', 'OnChange'): 'when the user selects another item',
    ('*', 'OnCheck'): 'when the user ticks or unticks an item: `getTicked()` gives the ticked items',
    ('*', 'OnSelect'): 'when the user clicks a bar, point, slice, cell or flow: `getPickedSeries()` and `getPickedIndex()` say which',
    ('DataGrid', 'OnChange'): 'when the user selects another row',
    ('*', 'OnEdit'): 'when the user has changed a cell: `getEditedRow()` and `getEditedColumn()` say which',
    ('DateRange', 'OnChange'): 'when the user has chosen a range (or cleared it)',
    ('Table', 'OnChange'): 'when the user clicks a row',
    ('Collapse', 'OnChange'): 'when the user opens or closes it',
    ('Pages', 'OnChange'): 'when the user clicks the tab of another page',
    ('FileChooser', 'OnChange'): 'when files are chosen with the dialog, or dropped on it',
    ('Dialog', 'OnClose'): 'when it is closed: by a Button with Close dialog, its close button, Esc, or `close`',
    ('Alert', 'OnClose'): 'when the user closes it with its close button',
    ('*', 'OnChange'): 'when the user changes it',
}

# the properties (by type, or for every type with *)
PROPS = {
    ('*', 'caption'): 'The text it shows.',
    ('Dialog', 'caption'): 'Its title.',
    ('Collapse', 'caption'): 'The text of its header.',
    ('MenuButton', 'caption'): 'The text of the button.',
    ('Stat', 'caption'): 'The title above the value.',
    ('Alert', 'caption'): 'The message; several lines are kept.',
    ('Kbd', 'caption'): 'The keys, separated by `+`.',
    ('Divider', 'caption'): 'The text in the middle; empty for a plain line.',
    ('Status', 'caption'): 'The text next to the dot; may be empty.',
    ('Button', 'closes'): 'In a Dialog: clicking it closes the dialog with this result (`ok`, `cancel`, `yes`, `no` or `close`), which `getResult()` gives.',
    ('*', 'text'): 'The text in the field.',
    ('Memo', 'text'): 'The text in the field; several lines.',
    ('Indicator', 'text'): 'The text of the badge, such as a count; empty: a dot.',
    ('PinInput', 'text'): 'The code in the boxes.',
    ('Avatar', 'text'): 'What it shows without a picture, such as initials.',
    ('Stat', 'text'): 'The value, shown large.',
    ('*', 'placeholder'): 'The grey text shown while the field is empty.',
    ('*', 'password'): 'Hides what is typed.',
    ('*', 'checked'): 'Whether it is ticked (on).',
    ('*', 'group'): 'RadioButtons with the same group form one choice.',
    ('*', 'items'): 'The entries, one per line.',
    ('Steps', 'items'): 'The steps, one per line.',
    ('Tabs', 'items'): 'The tabs, one per line.',
    ('*', 'itemIndex'): 'The chosen entry: 0 is the first, -1 none.',
    ('Tabs', 'itemIndex'): 'The chosen tab: 0 is the first.',
    ('Table', 'itemIndex'): 'The selected row: 0 is the first, -1 none.',
    ('Pages', 'itemIndex'): 'The page shown when the GUI starts: 0 is the first.',
    ('Page', 'caption'): 'The text of its tab.',
    ('*', 'value'): 'The value.',
    ('ProgressBar', 'value'): 'How far it is, from 0 to Max.',
    ('RadialProgress', 'value'): 'How far it is, from 0 to Max.',
    ('Rating', 'value'): 'The number of stars given.',
    ('Card', 'caption'): 'The title in the header.',
    ('*', 'subtitle'): 'The line under the title (empty: none).',
    ('*', 'avatar'): 'Initials in a circle before the title (empty: none).',
    ('*', 'multiple'): 'Several Collapses may be open at the same time.',
    ('Drawer', 'side'): 'The side it slides in from: `left` or `right`.',
    ('*', 'icon'): 'The icon, by its name (see the list above).',
    ('IconButton', 'caption'): 'Text after the icon (empty: only the icon).',
    ('IconButton', 'look'): '`ghost` (no frame until the pointer is on it), `outline` or `solid` (filled with the brand colour).',
    ('*', 'toggle'): 'It stays pressed until it is clicked again.',
    ('IconButton', 'checked'): 'A toggle button is pressed.',
    ('Autocomplete', 'items'): 'What it suggests from, one per line.',
    ('Autocomplete', 'text'): 'The text in the field.',
    ('*', 'maxShown'): 'The most suggestions it shows at a time.',
    ('ChipSet', 'items'): 'The chips, one per line.',
    ('ChipSet', 'placeholder'): 'The grey text in the field to add a chip.',
    ('ChipSet', 'editable'): 'The user can remove chips and add new ones.',
    ('ChipSet', 'variant'): 'The colour of the chips, from the theme: `primary`, `secondary`, `success`, `warning`, `error`, `info` or `neutral`.',
    ('ColorPicker', 'value'): 'The colour, as `#rrggbb`.',
    ('*', 'html'): 'The HTML it shows.',
    ('TreeView', 'items'): 'One item per line, with two spaces (or a tab) per level before it: `Documents`, `  Reports`, `    2026.pdf`.',
    ('TreeView', 'itemIndex'): 'The selected item, by its line (0 is the first); -1: none.',
    ('*', 'expanded'): 'All branches open at the start (otherwise only the top items show).',
    ('*', 'checkboxes'): 'A tick box before every item.',
    ('*', 'ticked'): 'The ticked items, one path per line: `Documents/Reports`.',
    ('*', 'icons'): 'A folder icon before a branch, a file icon before the other items.',
    ('Chart', 'kind'): 'The chart: `line`, `bar`, `stackedBar`, `pie`, `donut`, `rose`, `radar`, `scatter`, `timeSeries`, `heatMap` or `sankey`.',
    ('Chart', 'labels'): 'One per line: along the x axis, of the slices of a pie, donut or rose, of the spokes of a radar, or of the columns of a heat map (a time series: times such as `2026-01-05`).',
    ('Chart', 'series'): 'A line per series: its name, `|`, and the values separated by commas: `Sales | 12, 19, 15` (scatter: `Men | 170 68, 175 74`; Sankey: `Salary -> Budget | 3000`).',
    ('*', 'legend'): 'The names of the series (of a pie, donut or rose: the labels) under the chart, with their colours.',
    ('*', 'smooth'): 'The lines of a line chart or time series as curves instead of straight lines.',
    ('DataGrid', 'columns'): 'The columns, one per line: a title, and after `|` the type (`text`, `number`, `date`, `check`) and `readonly`.',
    ('*', 'editable'): 'The user can edit the cells (except those of `readonly` columns).',
    ('*', 'sortable'): 'A click on a column header sorts by that column.',
    ('*', 'filterable'): 'A filter field under every column header.',
    ('DataGrid', 'itemIndex'): 'The selected row (in the order of Rows, 0 is the first); -1: none.',
    ('DateRange', 'from'): 'The first day, as `2026-12-21`; empty: none.',
    ('DateRange', 'to'): 'The last day, as `2026-12-27`; empty: none.',
    ('*', 'weekStart'): 'The first day of the week in the calendar: `monday` or `sunday`.',
    ('DateEdit', 'value'): 'The date or time, as text (`2026-11-25`, `14:30`, …); empty: none.',
    ('*', 'min'): 'The lowest value.',
    ('*', 'max'): 'The highest value.',
    ('Rating', 'max'): 'The number of stars.',
    ('*', 'step'): 'How much the − and + buttons change the value.',
    ('*', 'src'): 'The address of the picture: a file of the frontend (`assets/logo.png`), a web address or a `data:` URL.',
    ('*', 'alt'): 'A text that describes the picture.',
    ('*', 'framed'): 'A light border in the style of the GUI.',
    ('*', 'direction'): 'Row or column (`flex-direction`): `row`, `row-reverse`, `column`, `column-reverse`.',
    ('*', 'wrap'): 'Whether items go on to a next row or column when there is no room (`flex-wrap`).',
    ('*', 'justify'): 'Where the items go along the direction (`justify-content`): `start`, `center`, `end`, or the room spread between them.',
    ('*', 'align'): 'Where the items go across the direction (`align-items`); `stretch` makes them as wide (in a column) or high (in a row) as the FlexBox.',
    ('*', 'alignContent'): 'With Wrap: where the rows or columns go (`align-content`).',
    ('*', 'gap'): 'The room between the items: one length, or two (between rows, between columns).',
    ('*', 'columns'): 'The number of columns (1 to 24).',
    ('*', 'open'): 'Whether it is open (in the designer it always shows open).',
    ('*', 'badge'): 'Whether the badge is shown.',
    ('*', 'position'): 'Where the badge sits: `top-end` (the default) to `bottom-start`.',
    ('*', 'badgeColor'): 'The colour of the badge.',
    ('*', 'badgeTextColor'): 'The colour of the text in the badge.',
    ('*', 'closable'): 'A close button (×); in a Dialog also Esc closes it.',
    ('*', 'thickness'): 'The width of the bar, in pixels (1 to 40).',
    ('Splitter', 'min'): 'The smallest size, in pixels, it leaves either neighbour.',
    ('*', 'mode'): 'What is entered.',
    ('FileChooser', 'mode'): 'The file dialog: `open` (one file), `openMany` (several), `save` (a name for a new file) or `folder`.',
    ('DateEdit', 'mode'): '`date`, `time`, `datetime-local` (both), `month` or `week`.',
    ('*', 'filter'): 'What the file dialog shows, a line per filter: `Images: *.png *.jpg` (the user can still choose all files).',
    ('*', 'title'): 'The title of the file dialog.',
    ('*', 'button'): 'The text of the button.',
    ('*', 'kind'): 'The animation: `spinner`, `dots`, `ring`, `ball`, `bars` or `infinity`.',
    ('*', 'length'): 'The number of boxes.',
    ('*', 'pages'): 'The number of pages.',
    ('*', 'page'): 'The current page; 1 is the first.',
    ('*', 'url'): 'The address it opens: `https://…`, `http://…` or `mailto:…`; empty: none (only OnClick).',
    ('*', 'variant'): 'The colour, from the theme: `primary`, `secondary`, `success`, `warning`, `error`, `info` or `neutral`.',
    ('Alert', 'variant'): 'The kind of message, with its colour and icon: `info`, `success`, `warning` or `error`.',
    ('*', 'look'): '`solid` (filled), `soft` (a light fill) or `outline`.',
    ('*', 'shape'): 'The shape.',
    ('Avatar', 'shape'): '`circle`, `rounded` or `square`.',
    ('Skeleton', 'shape'): '`box`, `circle` or `lines` (three lines of text).',
    ('*', 'orientation'): '`horizontal` or `vertical`.',
    ('*', 'description'): 'The text below the value.',
    ('*', 'pulse'): 'The dot pulses.',
    ('*', 'showText'): 'Shows the percentage in the ring.',
    ('*', 'current'): 'The current step; 0 is the first, and the ones before it are done.',
    ('*', 'vertical'): 'The steps from top to bottom instead of left to right.',
    ('Table', 'columns'): 'The column headers, one per line.',
    ('*', 'rows'): 'Sample rows for the designer, one per line, the cells separated by `|`: `Ada | Admin`.',
    ('*', 'striped'): 'Every other row has a light background.',
}

COMMON_METHODS = {'setEnabled', 'getEnabled', 'setVisible', 'getVisible', 'setHint', 'getHint', 'setStyle', 'name'}


def prop_doc(kind, key):
    return PROPS.get((kind, key)) or PROPS.get(('*', key)) or ''


def event_doc(kind, ev):
    return EVENTS.get((kind, ev)) or EVENTS.get(('*', ev)) or ''


def show_default(v):
    if isinstance(v, bool):
        return 'true' if v else 'false'
    if isinstance(v, (int, float)):
        return str(v)
    if v == '':
        return '(empty)'
    if len(str(v)) > 36:  # (sample lines: in the picture)
        return 'samples, as in the picture'
    return '`' + str(v).replace('\n', ' / ') + '`'


def methods(kind):
    """(signature, description) of the methods of item type kind in gui.cgr, in order."""
    out = []
    for m in re.finditer(r'((?://[^\n]*\n)+)func \(i ' + re.escape(kind) + r'\) (\w+)\(([^)]*)\)\s*([^{]*)\{', GUI):
        doc = ' '.join(l[2:].strip() for l in m.group(1).strip().split('\n'))
        name = m.group(2)
        doc = doc[len(name):].strip() if doc.startswith(name) else doc
        doc = doc[0].upper() + doc[1:] if doc else doc
        sig = f'{name}({m.group(3)})' + (' ' + m.group(4).strip() if m.group(4).strip() else '')
        out.append((name, sig, doc))
    return out


def size_text(d):
    w, h = d['width'], d['height']
    return f'{w} × {h}' if isinstance(w, (int, float)) and isinstance(h, (int, float)) else f'{w} × {h}'


def section(kind):
    d = TYPES[kind]
    name = kind + '1'
    out = [f'## {kind} {{#item-{kind.lower()}}}', '', ABOUT[kind], '', f'{{{{pic:items/{kind}.png}}}}', '']
    if kind in EXAMPLE:
        out += [EXAMPLE[kind], '']
    # properties
    rows = []
    for p in d['props']:
        if p['kind'] == 'header':
            continue
        default = d['defaults'].get(p['key'], name if p['key'] == 'caption' and d.get('captionFromName') else '')
        if p['key'] == 'caption' and d.get('captionFromName'):
            default = f'its name ({name})'
        else:
            default = show_default(default)
        values = ''
        rows.append(f'| {p["label"]} | {prop_doc(kind, p["key"])} | {default} |')
    out.append('**Properties**')
    out.append('')
    if rows:
        out += ['| Property | | Default |', '| --- | --- | --- |'] + rows
        out.append('')
    if kind == 'Splitter':
        out.append(f'It takes its size from its FlexBox and its Thickness; it has no Width and Height of its own.')
    elif kind == 'Page':
        out.append('It takes its size from its Pages container; it has no position and size of its own.')
    elif kind == 'Drawer':
        out.append(f'Its Width is its width; it is as high as the window ({size_text(d)} for a new one, while you design it).')
    elif kind == 'Dialog':
        out.append(f'Its Width and Height are those of its content, below its title bar: {size_text(d)} for a new one.')
    else:
        out.append(f'A new {kind} is {size_text(d)} pixels. {"It also has" if rows else "It has"} the properties of every item: '
                   'Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections '
                   '([Common to all items](#items-common)).')
    out.append('')
    # handlers
    out.append('**Events**')
    out.append('')
    if d['events']:
        auto = d.get('autoEvent')
        lines = []
        for ev in d['events']:
            h = name + ev[2:]
            note = ' It gets this handler as soon as it is placed.' if ev == auto else ''
            lines.append(f'* **{ev}** runs {event_doc(kind, ev)}.{note}')
        out += lines + ['', '```cgr']
        for i, ev in enumerate(d['events']):
            if i:
                out.append('')
            out += [f'func (g GUI) {name}{ev[2:]}(values map<string, json.Value>) Result<bool, string> {{', '\treturn Ok(true)', '}']
        out += ['```', '']
    else:
        out += [f'A {kind} has no events.', '']
    # methods
    ms = [m for m in methods(kind) if m[0] not in COMMON_METHODS]
    out.append('**Methods**')
    out.append('')
    if ms:
        out += ['| Method | |', '| --- | --- |']
        out += [f'| `{sig}` | {doc.replace('|', chr(92) + '|')} |' for _, sig, doc in ms]
        out.append('')
        out.append(f'And those of every item ([Common to all items](#items-common)). In the code: `g.{name}.{ms[0][0]}(…)`.')
    else:
        out.append(f'Only those of every item ([Common to all items](#items-common)): `g.{name}.setVisible(false)`, …')
    out.append('')
    return '\n'.join(out)


def chapter(file, title, anchor, intro, kinds):
    text = f'# {title} {{#{anchor}}}\n\n{intro}\n\n' + '\n'.join(section(k) for k in kinds)
    open(f'{OUT}/{file}', 'w').write(text)


common_methods = [m for m in methods('Button') if m[0] in COMMON_METHODS]
COMMON = f'''# Items: what they share {{#items}}

The next three chapters describe every item: the **containers**, which hold other items, the **input** items, which
the user acts on, and the **display** items, which show something. The components panel has the same three sections.
Each item has a section with what it does, a picture, its properties with their defaults, its events with the handler
they get, and its methods. Many items follow the components of FlyonUI and take the colours of the theme.

## Common to all items {{#items-common}}

Every item has these properties:

| Property | |
| --- | --- |
| Name | Its name, also in the code: `g.ButtonOK`. Letters, digits and `_`, not a keyword of cgr. |
| Parent | The container it is in, or the GUI (or the Dialog it is on). |
| Left, Top | Its place in its container, in pixels or as a CSS length; not in a FlexBox or GridBox, which place their items. |
| Width, Height | Its size, in pixels or as a CSS length (`100%`, `auto`, `calc(100% - 16px)`). |
| Enabled | Whether it can be used; a disabled item is greyed out. Disabling a container disables what is in it. |
| Visible | Whether it is shown. |
| Hint | A tooltip: a box beside the item, in the colours of the theme, shown when the pointer rests on it a moment, or when the item gets the focus from the keyboard. `setHint` may give it several lines (`\\n`). |\n| Hint place | Where the tooltip shows: top (the default), bottom, left or right; the other side when there is no room. |
| Print | Whether it is on paper when the window is printed: always, never (a toolbar, the buttons) or only when printing (a heading for the paper). See [Printing](#printing). |
| Style | Margin, Padding, Font, Font size, Font weight, Text color, Background, Text align ([Style, fonts, borders and colours](#look)). |
| Border | Every CSS border property ([Borders](#look)). |
| Flex item | In a FlexBox: Grow, Shrink, Basis, Align self, Order ([Layout](#layout)). |

and these methods (each item is a field of `GUI`: `g.ButtonOK.setEnabled(false)`):

| Method | |
| --- | --- |
''' + '\n'.join(f'| `{sig}` | {doc} |' for _, sig, doc in common_methods) + '''

The methods work from the moment the GUI is attached to its window (`g.attach(w)` in `main.cgr`): in a handler, or
later in a coroutine of your own. Every setter has a getter that answers at once: the generated code keeps a copy of
every item's properties, which the page keeps up to date (in a handler it is exactly what the user left).

An event runs a **handler**: a method of `GUI` in `gui/handlers.cgr`, which Save adds when an item gets an event. It
gets the values of the input items (`values`, keyed by item name), and returns `Ok(true)`, or an `Err` that shows in
the console of the page. [Writing the code](#code) tells more.
'''

open(f'{OUT}/04-items.md', 'w').write(COMMON)
chapter('04a-containers.md', 'Containers', 'containers',
        'Containers hold other items. Panel, GroupBox, Collapse and Dialog place them freely, each at its own Left and '
        'Top; FlexBox and GridBox place them in order, and Pages shows one Page at a time. The Splitter is listed here too: it is not a container, but it '
        'shares the room of a FlexBox between two items.', T['containers'])
chapter('04b-input.md', 'Input items', 'input', 'The items the user acts on: to type, choose, tick, click or drop.',
        T['input'])
chapter('04c-display.md', 'Display items', 'display', 'The items that show something: text, pictures, progress, '
        'messages and data.', T['display'])
print('written:', ', '.join(sorted(f for f in os.listdir(OUT) if f.startswith('04'))))
