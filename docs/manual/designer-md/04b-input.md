# Input items {#input}

The items the user acts on: to type, choose, tick, click or drop.

## Autocomplete {#item-autocomplete}

A field that suggests as you type: the items that contain the text show in a list under it, the matching part in bold. The arrow keys and Enter, or a click, choose one; OnChange runs when an item is chosen or the typed text is kept (Enter, or leaving the field). For a list too long for the design, OnType runs a moment after the user stops typing, with `getTyped()`: the handler looks up what fits and gives it with `setItems`, and the list shows it at once.

{{pic:items/Autocomplete.png}}

```cgr
// a long list: look up what fits what is typed
func (g GUI) Autocomplete1Type(values map<string, json.Value>) Result<bool, string> {
	g.Autocomplete1.setItems(g.app.customers.search(g.Autocomplete1.getTyped(), 20))
	return Ok(true)
}

func (g GUI) Autocomplete1Change(values map<string, json.Value>) Result<bool, string> {
	g.Label1.setCaption("Chosen: " + g.Autocomplete1.getText())
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Items | What it suggests from, one per line. | samples, as in the picture |
| Text | The text in the field. | (empty) |
| Placeholder | The grey text shown while the field is empty. | `Search…` |
| Max shown | The most suggestions it shows at a time. | 8 |
| Required | It must be filled in: not empty ([Checking input](#checks)). | false |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new Autocomplete is 220 × 30 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when an item is chosen, or typed text is kept with Enter or by leaving the field. It gets this handler as soon as it is placed.
* **OnType** runs a moment after the user stops typing: `getTyped()` gives the text, and the handler may give new items with `setItems`.

```cgr
func (g GUI) Autocomplete1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}

func (g GUI) Autocomplete1Type(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setItems(items []string)` | Replaces the items it suggests from (in an OnType handler: those that fit what is typed). |
| `getItems() []string` | Gives the items it suggests from (in an OnType handler: those that fit what is typed). |
| `setText(text string)` | Sets the text in the field. |
| `getText() string` | Gives the text in the field, as chosen or typed. |
| `setPlaceholder(placeholder string)` | Sets the grey text shown while the field is empty. |
| `getPlaceholder() string` | Gives the grey text shown while the field is empty. |
| `getTyped() string` | Gives the text typed so far (in an OnType handler: what to look up), also before it is chosen. |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Autocomplete1.setItems(…)`.

## Button {#item-button}

A push button. In a Dialog, **Close dialog** makes it close the dialog with that result.

{{pic:items/Button.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text it shows. | its name (Button1) |
| Close dialog | In a Dialog: clicking it closes the dialog with this result (`ok`, `cancel`, `yes`, `no` or `close`), which `getResult()` gives. | (empty) |
| Check input | First checks the input items of its dialog (or of the GUI): when one is not right, they are marked and the click does nothing else: no OnClick, and the dialog stays open ([Checking input](#checks)). | false |

A new Button is 88 × 32 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnClick** runs when the user clicks it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) Button1Click(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Button1.setCaption(…)`.

## CheckBox {#item-checkbox}

A box to tick, with a caption.

{{pic:items/CheckBox.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text it shows. | its name (CheckBox1) |
| Checked | Whether it is ticked (on). | false |
| Required | It must be filled in: ticked (I agree to ...) ([Checking input](#checks)). | false |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new CheckBox is 104 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) CheckBox1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setChecked(checked bool)` | Ticks (true) or clears (false) the item. |
| `getChecked() bool` | Reports whether the item is ticked. |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.CheckBox1.setCaption(…)`.

## ChipSet {#item-chipset}

Chips with a × to remove them, and a field to add one: tags, labels, recipients. Enter or a comma adds what is typed; Backspace in the empty field removes the last chip; OnChange runs after every change and `getItems()` gives the chips. Without Editable it only shows them.

{{pic:items/ChipSet.png}}

```cgr
func (g GUI) ChipSet1Change(values map<string, json.Value>) Result<bool, string> {
	g.app.tags = g.ChipSet1.getItems()
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Items | The chips, one per line. | `design / cgr / desktop` |
| Placeholder | The grey text in the field to add a chip. | `Add…` |
| Editable | The user can remove chips and add new ones. | true |
| Variant | The colour of the chips, from the theme: `primary`, `secondary`, `success`, `warning`, `error`, `info` or `neutral`. | `primary` |

A new ChipSet is 260 × 36 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when a chip is added or removed. It gets this handler as soon as it is placed.

```cgr
func (g GUI) ChipSet1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setItems(items []string)` | Replaces the chips. |
| `getItems() []string` | Gives the chips, as the user left them. |
| `setEditable(editable bool)` | Lets the user remove and add chips (true) or not (false). |
| `getEditable() bool` | Reports whether the user can change the cells. |

And those of every item ([Common to all items](#items-common)). In the code: `g.ChipSet1.setItems(…)`.

## ColorPicker {#item-colorpicker}

A colour: a swatch that opens the colour dialog of the system, and the colour as text (`#2563eb`) that can be typed. OnChange runs when the colour changes; `getValue()` gives it as `#rrggbb`.

{{pic:items/ColorPicker.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Value | The colour, as `#rrggbb`. | `#2563eb` |

A new ColorPicker is 130 × 30 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) ColorPicker1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setValue(value string)` | Sets the colour, as #rrggbb. |
| `getValue() string` | Gives the colour, as #rrggbb. |

And those of every item ([Common to all items](#items-common)). In the code: `g.ColorPicker1.setValue(…)`.

## ComboBox {#item-combobox}

A drop-down list to choose one entry from. Without a choice it shows its first entry.

{{pic:items/ComboBox.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Items | The entries, one per line. | `Item 1 / Item 2` |
| ItemIndex | The chosen entry: 0 is the first, -1 none. | 0 |

A new ComboBox is 136 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) ComboBox1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setItems(items []string)` | Replaces the entries of the list. |
| `getItems() []string` | Gives the entries of the list. |
| `setItemIndex(index int)` | Selects the entry at index (0 is the first, -1 selects none). |
| `getItemIndex() int` | Gives the index of the selected entry (0 is the first, -1 when none is selected). |
| `getSelected() string` | Gives the text of the selected entry, "" when none is selected. |

And those of every item ([Common to all items](#items-common)). In the code: `g.ComboBox1.setItems(…)`.

## DateEdit {#item-dateedit}

A field for a date or time, with the date and time picker of the system. Mode chooses what is entered; the value is text in the format of HTML: `2026-11-25`, `14:30`, `2026-11-25T14:30`, `2026-11` or `2026-W48`.

{{pic:items/DateEdit.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Mode | `date`, `time`, `datetime-local` (both), `month` or `week`. | `date` |
| Value | The date or time, as text (`2026-11-25`, `14:30`, …); empty: none. | (empty) |
| Required | It must be filled in: a date or time chosen ([Checking input](#checks)). | false |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new DateEdit is 160 × 30 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) DateEdit1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setValue(value string)` | Sets the date or time, as "2026-11-25", "14:30" or "2026-11-25T14:30" ("": none). |
| `getValue() string` | Gives the date or time, as "2026-11-25", "14:30" or "2026-11-25T14:30" ("": none). |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.DateEdit1.setValue(…)`.

## DateRange {#item-daterange}

A field for a range of days: from one date to another, as for a stay or a report period. A click opens a calendar of two months: the first click chooses the first day, the second the last (the days between are marked while you point), then it closes and OnChange runs. Clear empties it; Esc or a click elsewhere keeps the range it had. The field shows the dates in the language of the system; the program gets them as text: `2026-12-21`.

{{pic:items/DateRange.png}}

```cgr
func (g GUI) DateRange1Change(values map<string, json.Value>) Result<bool, string> {
	from := g.DateRange1.getFrom() // "2026-12-21", or "" when cleared
	to := g.DateRange1.getTo()
	g.Label1.setCaption("From " + from + " to " + to)
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| From | The first day, as `2026-12-21`; empty: none. | (empty) |
| To | The last day, as `2026-12-27`; empty: none. | (empty) |
| Placeholder | The grey text shown while the field is empty. | `Choose dates` |
| Week starts | The first day of the week in the calendar: `monday` or `sunday`. | `monday` |
| Required | It must be filled in: a first and a last day chosen ([Checking input](#checks)). | false |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new DateRange is 230 × 30 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user has chosen a range (or cleared it). It gets this handler as soon as it is placed.

```cgr
func (g GUI) DateRange1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setFrom(from string)` | Sets the first day of the range, as "2026-11-25" ("": none). |
| `getFrom() string` | Gives the first day of the range, as "2026-11-25" ("": none). |
| `setTo(to string)` | Sets the last day of the range, as "2026-12-02" ("": none). |
| `getTo() string` | Gives the last day of the range, as "2026-12-02" ("": none). |
| `setPlaceholder(placeholder string)` | Sets the grey text shown while the field is empty. |
| `getPlaceholder() string` | Gives the grey text shown while the field is empty. |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.DateRange1.setFrom(…)`.

## Edit {#item-edit}

A field for one line of text, or a password.

{{pic:items/Edit.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Text | The text in the field. | (empty) |
| Placeholder | The grey text shown while the field is empty. | (empty) |
| Password | Hides what is typed. | false |
| Required | It must be filled in: not empty ([Checking input](#checks)). | false |
| Min length | At least this many characters, when something is filled in (0: no limit). | 0 |
| Max length | At most this many characters (0: no limit); the field takes no more either. | 0 |
| Pattern | A regular expression, as in JavaScript, that the whole text must match when something is filled in: `[0-9]{4} ?[A-Z]{2}` for a Dutch postcode. | (empty) |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new Edit is 136 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs while the user types: after every change of the text. It gets this handler as soon as it is placed.

```cgr
func (g GUI) Edit1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setText(text string)` | Sets the text in the field. |
| `getText() string` | Gives the text in the field. |
| `setPlaceholder(placeholder string)` | Sets the grey text shown while the field is empty. |
| `getPlaceholder() string` | Gives the grey text shown while the field is empty. |
| `setPassword(password bool)` | Hides the typed text (true) or shows it (false). |
| `getPassword() bool` | Reports whether the typed text is hidden. |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Edit1.setText(…)`.

## FileChooser {#item-filechooser}

Lets the user choose files: a field that shows the names of the chosen files, with a button that opens the file dialog of the system, and onto which files can be dropped from the file manager (it lights up while they are dragged over it). Sized larger it is a drop zone. The program gets the full paths, with `/` also on Windows.

{{pic:items/FileChooser.png}}

```cgr
func (g GUI) FileChooser1Change(values map<string, json.Value>) Result<bool, string> {
	text := os.readFile(g.FileChooser1.getFile())?
	g.Memo1.setText(text)
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Placeholder | The grey text shown while the field is empty. | `Drop a file here, or browse` |
| Button | The text of the button. | `Browse…` |
| Mode | The file dialog: `open` (one file), `openMany` (several), `save` (a name for a new file) or `folder`. | `open` |
| Filter | What the file dialog shows, a line per filter: `Images: *.png *.jpg` (the user can still choose all files). | (empty) |
| Dialog title | The title of the file dialog. | (empty) |
| Required | It must be filled in: a file (or folder) chosen ([Checking input](#checks)). | false |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new FileChooser is 280 × 32 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when files are chosen with the dialog, or dropped on it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) FileChooser1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setFiles(files []string)` | Sets the chosen files (paths with /; an empty list: none). |
| `getFiles() []string` | Gives the chosen files: paths with /, also on Windows (empty when none). |
| `setPlaceholder(placeholder string)` | Sets the grey text shown while the field is empty. |
| `getPlaceholder() string` | Gives the grey text shown while the field is empty. |
| `getFile() string` | Gives the first chosen file, "" when none. |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.FileChooser1.setFiles(…)`.

## IconButton {#item-iconbutton}

A button with an icon, and a caption if you like: for toolbars. Icon chooses one of the icons below; Look is `ghost` (no frame), `outline` or `solid`. With Toggle it stays pressed until it is clicked again (Bold, Italic): `getChecked()` tells whether it is pressed, also in OnClick.\n\nThe icons: 

{{pic:items/IconButton.png}}

{{pic:items/icons.png}}

```cgr
func (g GUI) IconButton1Click(values map<string, json.Value>) Result<bool, string> {
	g.app.save()?
	g.toast("Saved", "success")
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Icon | The icon, by its name (see the list above). | `save` |
| Caption | Text after the icon (empty: only the icon). | (empty) |
| Look | `ghost` (no frame until the pointer is on it), `outline` or `solid` (filled with the brand colour). | `ghost` |
| Toggle | It stays pressed until it is clicked again. | false |
| Checked | A toggle button is pressed. | false |

A new IconButton is 32 × 32 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnClick** runs when the user clicks it (a toggle button has already changed: see `getChecked()`). It gets this handler as soon as it is placed.

```cgr
func (g GUI) IconButton1Click(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setIcon(icon string)` | Sets the icon by its name ("save", "print", ...; see ICON_NAMES in the designer manual). |
| `getIcon() string` | Gives the name of the icon. |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setChecked(checked bool)` | Ticks (true) or clears (false) the item. |
| `getChecked() bool` | Reports whether a toggle button is pressed. |

And those of every item ([Common to all items](#items-common)). In the code: `g.IconButton1.setIcon(…)`.

## Link {#item-link}

Text that is clicked as a link. With a Url it opens that address in the browser of the system (`https://`, `http://` or `mailto:`); its OnClick handler runs as well.

{{pic:items/Link.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text it shows. | its name (Link1) |
| Url | The address it opens: `https://…`, `http://…` or `mailto:…`; empty: none (only OnClick). | (empty) |

A new Link is 100 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnClick** runs when the user clicks it.

```cgr
func (g GUI) Link1Click(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setUrl(url string)` | Sets the address it opens in the browser (https://..., mailto:...; "": none). |
| `getUrl() string` | Gives the address it opens in the browser (https://..., mailto:...; "": none). |

And those of every item ([Common to all items](#items-common)). In the code: `g.Link1.setCaption(…)`.

## ListBox {#item-listbox}

A list that shows its entries, to choose one from.

{{pic:items/ListBox.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Items | The entries, one per line. | `Item 1 / Item 2 / Item 3` |
| ItemIndex | The chosen entry: 0 is the first, -1 none. | -1 |
| Required | It must be filled in: an entry chosen ([Checking input](#checks)). | false |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new ListBox is 136 × 96 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) ListBox1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setItems(items []string)` | Replaces the entries of the list. |
| `getItems() []string` | Gives the entries of the list. |
| `setItemIndex(index int)` | Selects the entry at index (0 is the first, -1 selects none). |
| `getItemIndex() int` | Gives the index of the selected entry (0 is the first, -1 when none is selected). |
| `getSelected() string` | Gives the text of the selected entry, "" when none is selected. |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.ListBox1.setItems(…)`.

## Memo {#item-memo}

A field for text of several lines.

{{pic:items/Memo.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Text | The text in the field; several lines. | (empty) |
| Placeholder | The grey text shown while the field is empty. | (empty) |
| Required | It must be filled in: not empty ([Checking input](#checks)). | false |
| Min length | At least this many characters, when something is filled in (0: no limit). | 0 |
| Max length | At most this many characters (0: no limit); the field takes no more either. | 0 |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new Memo is 184 × 88 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs while the user types: after every change of the text. It gets this handler as soon as it is placed.

```cgr
func (g GUI) Memo1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setText(text string)` | Sets the text in the field. |
| `getText() string` | Gives the text in the field. |
| `setPlaceholder(placeholder string)` | Sets the grey text shown while the field is empty. |
| `getPlaceholder() string` | Gives the grey text shown while the field is empty. |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Memo1.setText(…)`.

## MenuButton {#item-menubutton}

A button with a drop-down menu of entries. Choosing an entry closes the menu and runs OnChange; `getSelected()` gives the entry.

{{pic:items/MenuButton.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text of the button. | its name (MenuButton1) |
| Items | The entries, one per line. | `Open / Save / Close` |

A new MenuButton is 120 × 32 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user chooses an entry of the menu. It gets this handler as soon as it is placed.

```cgr
func (g GUI) MenuButton1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setItems(items []string)` | Replaces the entries of the list. |
| `getItems() []string` | Gives the entries of the list. |
| `setItemIndex(index int)` | Selects the entry at index (0 is the first, -1 selects none). |
| `getItemIndex() int` | Gives the index of the selected entry (0 is the first, -1 when none is selected). |
| `getSelected() string` | Gives the text of the selected entry, "" when none is selected. |

And those of every item ([Common to all items](#items-common)). In the code: `g.MenuButton1.setCaption(…)`.

## NumberEdit {#item-numberedit}

A field for a number, with − and + buttons that change it by Step. The number stays within Min and Max.

{{pic:items/NumberEdit.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Value | The value. | 0 |
| Min | The lowest value. | 0 |
| Max | The highest value. | 100 |
| Step | How much the − and + buttons change the value. | 1 |

A new NumberEdit is 130 × 30 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) NumberEdit1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setValue(value float)` | Sets the current value. |
| `getValue() float` | Gives the current value. |
| `setMin(min float)` | Sets the lowest value. |
| `getMin() float` | Gives the lowest value. |
| `setMax(max float)` | Sets the highest value. |
| `getMax() float` | Gives the highest value. |
| `setStep(step float)` | Sets how much the buttons add or take away. |
| `getStep() float` | Gives how much the buttons add or take away. |

And those of every item ([Common to all items](#items-common)). In the code: `g.NumberEdit1.setValue(…)`.

## Pagination {#item-pagination}

Buttons to go to a page: the previous and next page, and the page numbers (with … between when there are many).

{{pic:items/Pagination.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Pages | The number of pages. | 10 |
| Page | The current page; 1 is the first. | 1 |

A new Pagination is 280 × 32 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) Pagination1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setPage(page int)` | Sets the current page (1 is the first). |
| `getPage() int` | Gives the current page (1 is the first). |
| `setPages(pages int)` | Sets the number of pages. |
| `getPages() int` | Gives the number of pages. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Pagination1.setPage(…)`.

## PinInput {#item-pininput}

A code in separate boxes, such as a PIN or a code from a message. Typing moves to the next box, Backspace to the previous one, and a pasted code fills all boxes.

{{pic:items/PinInput.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Length | The number of boxes. | 4 |
| Text | The code in the boxes. | (empty) |
| Password | Hides what is typed. | false |
| Required | It must be filled in: every box filled ([Checking input](#checks)). | false |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new PinInput is 190 × 40 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs after every character typed or removed. It gets this handler as soon as it is placed.

```cgr
func (g GUI) PinInput1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setText(text string)` | Sets the code in the boxes. |
| `getText() string` | Gives the code in the boxes. |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.PinInput1.setText(…)`.

## RadioButton {#item-radiobutton}

One choice out of several: RadioButtons with the same **Group** form one choice, and ticking one clears the others.

{{pic:items/RadioButton.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text it shows. | its name (RadioButton1) |
| Checked | Whether it is ticked (on). | false |
| Group | RadioButtons with the same group form one choice. | `group1` |

A new RadioButton is 112 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) RadioButton1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setChecked(checked bool)` | Ticks (true) or clears (false) the item. |
| `getChecked() bool` | Reports whether the item is ticked. |

And those of every item ([Common to all items](#items-common)). In the code: `g.RadioButton1.setCaption(…)`.

## Rating {#item-rating}

Stars to click, to give a number from 0 to Max. Clicking the stars it already has takes them away (0).

{{pic:items/Rating.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Value | The number of stars given. | 3 |
| Max | The number of stars. | 5 |

A new Rating is 130 × 26 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) Rating1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setValue(value int)` | Sets the number of stars given. |
| `getValue() int` | Gives the number of stars given. |
| `setMax(max int)` | Sets the number of stars. |
| `getMax() int` | Gives the number of stars. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Rating1.setValue(…)`.

## Slider {#item-slider}

A number chosen by dragging, in whole steps from Min to Max.

{{pic:items/Slider.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Min | The lowest value. | 0 |
| Max | The highest value. | 100 |
| Value | The value. | 50 |

A new Slider is 160 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs while the user drags it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) Slider1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setValue(value float)` | Sets the current value. |
| `getValue() float` | Gives the current value. |
| `setMin(min float)` | Sets the lowest value. |
| `getMin() float` | Gives the lowest value. |
| `setMax(max float)` | Sets the highest value. |
| `getMax() float` | Gives the highest value. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Slider1.setValue(…)`.

## Switch {#item-switch}

An on/off toggle with a caption: the same as a CheckBox, in the look of a switch.

{{pic:items/Switch.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text it shows. | its name (Switch1) |
| Checked | Whether it is ticked (on). | false |
| Required | It must be filled in: switched on ([Checking input](#checks)). | false |
| Message | The message shown when a check fails, instead of the designer's own. | (empty) |

A new Switch is 120 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) Switch1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setChecked(checked bool)` | Ticks (true) or clears (false) the item. |
| `getChecked() bool` | Reports whether the item is ticked. |
| `setRequired(required bool)` | Makes the item one that must be filled in (true) or not (false), as Required in the designer. |
| `getRequired() bool` | Reports whether the item must be filled in. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Switch1.setCaption(…)`.

## Tabs {#item-tabs}

A row of tabs to choose one from. It shows only the tabs: for tabs with pages, a [Pages](#item-pages) container does everything without code. With Tabs you show the page of the chosen tab yourself, for example a Panel per tab, made visible in the OnChange handler (in the designer, untick Visible of all panels but one: the eye in the object tree shows the panel you work on).

{{pic:items/Tabs.png}}

```cgr
func (g GUI) Tabs1Change(values map<string, json.Value>) Result<bool, string> {
	g.PanelGeneral.setVisible(g.Tabs1.getItemIndex() == 0)
	g.PanelAdvanced.setVisible(g.Tabs1.getItemIndex() == 1)
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Items | The tabs, one per line. | `General / Advanced / About` |
| ItemIndex | The chosen tab: 0 is the first. | 0 |

A new Tabs is 280 × 34 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user changes it. It gets this handler as soon as it is placed.

```cgr
func (g GUI) Tabs1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setItems(items []string)` | Replaces the entries of the list. |
| `getItems() []string` | Gives the entries of the list. |
| `setItemIndex(index int)` | Selects the entry at index (0 is the first, -1 selects none). |
| `getItemIndex() int` | Gives the index of the chosen tab (0 is the first). |
| `getSelected() string` | Gives the text of the selected entry, "" when none is selected. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Tabs1.setItems(…)`.

## TreeView {#item-treeview}

A tree of items that open and close, as folders and files. Each line of Items is an item; two spaces (or a tab) more than the line above put it under that line, so the indentation is the tree. A click selects an item (OnChange); its arrow, a double click or Enter opens or closes a branch; the arrow keys move through the tree, Right opens, Left closes or goes up. With Checkboxes every item has a tick box: ticking a branch ticks all below it, a branch with all its items ticked is ticked, and one with some shows a dash; after every tick OnCheck runs. The program knows an item by its path, the texts from the top joined with `/`: `getSelectedPath()` gives `Documents/Reports/2026.pdf`, `getTicked()` the paths of the ticked items, and Ticked in the designer (or `setTicked`) takes paths too.

{{pic:items/TreeView.png}}

```cgr
func (g GUI) TreeView1Change(values map<string, json.Value>) Result<bool, string> {
	g.Label1.setCaption(g.TreeView1.getSelectedPath()) // "Documents/Reports/2026.pdf"
	return Ok(true)
}

// the program fills the tree: two spaces per level
g.TreeView1.setItems([]string{"Documents", "  Reports", "    2026.pdf", "Music"})
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Items | One item per line, with two spaces (or a tab) per level before it: `Documents`, `  Reports`, `    2026.pdf`. | samples, as in the picture |
| ItemIndex | The selected item, by its line (0 is the first); -1: none. | -1 |
| Expanded | All branches open at the start (otherwise only the top items show). | true |
| Checkboxes | A tick box before every item. | false |
| Ticked | The ticked items, one path per line: `Documents/Reports`. | (empty) |
| Icons | A folder icon before a branch, a file icon before the other items. | true |

A new TreeView is 220 × 220 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user selects another item. It gets this handler as soon as it is placed.
* **OnCheck** runs when the user ticks or unticks an item: `getTicked()` gives the ticked items.

```cgr
func (g GUI) TreeView1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}

func (g GUI) TreeView1Check(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setItems(items []string)` | Replaces the items, one per entry; two spaces before an item per level put it under the item above it. |
| `getItems() []string` | Gives the items, one per entry, with two spaces per level before them. |
| `setItemIndex(index int)` | Selects the item at index in getItems (0 is the first, -1 selects none). |
| `getItemIndex() int` | Gives the index in getItems of the selected item (0 is the first, -1 when none is selected). |
| `setTicked(paths []string)` | Ticks the items with these paths ("Documents/Reports"; a ticked branch ticks all below it). |
| `getTicked() []string` | Gives the paths of the ticked items ("Documents/Reports"), branches included. |
| `setCheckboxes(checkboxes bool)` | Shows (true) or hides (false) a tick box before every item. |
| `getCheckboxes() bool` | Reports whether there are tick boxes. |
| `setExpanded(expanded bool)` | Opens (true) or closes (false) all branches. |
| `getExpanded() bool` | Reports whether all branches were last opened (true) or closed (false) with setExpanded or the designer. |
| `setIcons(icons bool)` | Shows (true) or hides (false) a folder or file icon before every item. |
| `getIcons() bool` | Reports whether there are folder and file icons. |
| `getSelected() string` | Gives the text of the selected item (without its indentation), "" when none is selected. |
| `getSelectedPath() string` | Gives the path of the selected item: the texts from the top down to it, joined with / ("Documents/Reports/2026.pdf"); "" when none is selected. |
| `isTicked(path string) bool` | Reports whether the item with path is ticked. |

And those of every item ([Common to all items](#items-common)). In the code: `g.TreeView1.setItems(…)`.
