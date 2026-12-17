# Display items {#display}

The items that show something: text, pictures, progress, messages and data.

## Alert {#item-alert}

A message in a coloured box with an icon: information, success, a warning or an error. Closable, it has a close button that hides it and runs OnClose.

{{pic:items/Alert.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The message; several lines are kept. | `Something you should know.` |
| Variant | The kind of message, with its colour and icon: `info`, `success`, `warning` or `error`. | `info` |
| Closable | A close button (×); in a Dialog also Esc closes it. | false |

A new Alert is 320 × 48 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnClose** runs when the user closes it with its close button.

```cgr
func (g GUI) Alert1Close(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setVariant(variant string)` | Sets the colour: "primary", "success", "warning", "error", "info", .... |
| `getVariant() string` | Gives the colour: "primary", "success", "warning", "error", "info", .... |

And those of every item ([Common to all items](#items-common)). In the code: `g.Alert1.setCaption(…)`.

## Avatar {#item-avatar}

A picture of a person, or initials when there is no picture: round, rounded or square.

{{pic:items/Avatar.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Src | The address of the picture: a file of the frontend (`assets/logo.png`), a web address or a `data:` URL. | (empty) |
| Text | What it shows without a picture, such as initials. | `AB` |
| Shape | `circle`, `rounded` or `square`. | `circle` |

A new Avatar is 40 × 40 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnClick** runs when the user clicks it.

```cgr
func (g GUI) Avatar1Click(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setSrc(src string)` | Sets the address of the picture ("": the text instead). |
| `getSrc() string` | Gives the address of the picture ("": the text instead). |
| `setText(text string)` | Sets the text shown without a picture, such as initials. |
| `getText() string` | Gives the text shown without a picture, such as initials. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Avatar1.setSrc(…)`.

## Badge {#item-badge}

A short label in colour, such as "New" or a count: solid, soft or outlined.

{{pic:items/Badge.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text it shows. | its name (Badge1) |
| Variant | The colour, from the theme: `primary`, `secondary`, `success`, `warning`, `error`, `info` or `neutral`. | `primary` |
| Look | `solid` (filled), `soft` (a light fill) or `outline`. | `solid` |

A new Badge is 72 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Badge has no events.

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setVariant(variant string)` | Sets the colour: "primary", "success", "warning", "error", "info", .... |
| `getVariant() string` | Gives the colour: "primary", "success", "warning", "error", "info", .... |

And those of every item ([Common to all items](#items-common)). In the code: `g.Badge1.setCaption(…)`.

## Chart {#item-chart}

A chart of numbers, drawn for its size, in the colours of the theme; pointing at a bar, point, slice, cell or flow shows its value, and clicking it runs OnSelect. Kind chooses the chart, as in MudBlazor, and `setKind` switches it while the app runs, with the same data (what MudBlazor calls the universal chart): `line`, `bar` (the series side by side), `stackedBar` (on top of each other), `pie`, `donut` (with the total in the middle), `rose` (equal sectors whose area grows with the value), `radar` (a spoke per label, a polygon per series), `scatter` (points by x and y), `timeSeries` (a line chart along a time axis), `heatMap` (a grid of cells, darker for higher values) and `sankey` (flows between nodes).

Series has a line per series: its name, `|`, and a value per label: `Sales | 12, 19, 15`. A pie, donut or rose shows the first series, a slice per label; a heat map a row per series and a column per label. A time series takes its times from the labels (`2026-01-05`, `2026-01-05 14:30`), or each value has its own: `Temp | 2026-11-20 08:00: 4, 2026-11-20 12:00: 9`. A scatter plot has points of an x and a y: `Men | 170 68, 175 74`. A Sankey diagram has a line per flow: `Salary -> Budget | 3000`; the nodes follow from the flows, sources on the left. In the designer, a Chart that still has sample data gets a sample that fits when you change Kind (flows for a Sankey diagram, points for a scatter plot); data of your own stays. The program changes a series with `setValues("Sales", values)` (a time series with `setPoints`, a scatter plot with `setPointsXY`, a flow with `setFlow`), and the whole chart with `setLabels`, `setSeries` and `setKind`.

{{pic:items/Chart.png}}

```cgr
// in a handler, or a coroutine: new numbers for a series (the chart draws them at once)
g.Chart1.setValues("Sales", []float{12.0, 19.0, 15.0, 25.0, 22.0, 30.0})

func (g GUI) Chart1Select(values map<string, json.Value>) Result<bool, string> {
	month := g.Chart1.getLabels()[g.Chart1.getPickedIndex()]
	g.Label1.setCaption(g.Chart1.getPickedSeries() + " in " + month)
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Kind | The chart: `line`, `bar`, `stackedBar`, `pie`, `donut`, `rose`, `radar`, `scatter`, `timeSeries`, `heatMap` or `sankey`. | `line` |
| Labels | One per line: along the x axis, of the slices of a pie, donut or rose, of the spokes of a radar, or of the columns of a heat map (a time series: times such as `2026-01-05`). | `Jan / Feb / Mar / Apr / May / Jun` |
| Series | A line per series: its name, `|`, and the values separated by commas: `Sales | 12, 19, 15` (scatter: `Men | 170 68, 175 74`; Sankey: `Salary -> Budget | 3000`). | samples, as in the picture |
| Legend | The names of the series (of a pie, donut or rose: the labels) under the chart, with their colours. | true |
| Smooth | The lines of a line chart or time series as curves instead of straight lines. | false |

A new Chart is 380 × 230 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnSelect** runs when the user clicks a bar, point, slice, cell or flow: `getPickedSeries()` and `getPickedIndex()` say which.

```cgr
func (g GUI) Chart1Select(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setKind(kind string)` | Sets the kind of chart: line, bar, stackedBar, pie, donut, timeSeries, heatMap, radar, rose, scatter or sankey. |
| `getKind() string` | Gives the kind of chart: line, bar, stackedBar, pie, donut, timeSeries, heatMap, radar, rose, scatter or sankey. |
| `setLabels(labels []string)` | Replaces the labels: along the x axis, of the slices of a pie or donut, or of the columns of a heat map. |
| `getLabels() []string` | Gives the labels: along the x axis, of the slices of a pie or donut, or of the columns of a heat map. |
| `setSeries(series []string)` | Replaces the series, a line each: "Sales \| 12, 19, 15" (setValues is easier). |
| `getSeries() []string` | Gives the series, a line each: "Sales \| 12, 19, 15". |
| `setLegend(legend bool)` | Shows (true) or hides (false) the legend. |
| `getLegend() bool` | Reports whether the legend is shown. |
| `setSmooth(smooth bool)` | Draws the lines of a line chart or time series as curves (true) or straight (false). |
| `getSmooth() bool` | Reports whether the lines are drawn as curves. |
| `setValues(name string, values []float)` | Gives the series name these values (one per label), in place of the values it had; a series that is not there yet is added after the others. |
| `setPoints(name string, times []string, values []float)` | Gives the series name of a time series these points: a time ("2026-01-05" or "2026-01-05 14:30") and a value each, in place of the points it had. |
| `setPointsXY(name string, xs, ys []float)` | Gives the series name of a scatter plot these points: xs[k], ys[k] each, in place of the points it had. |
| `setFlow(from, to string, value float)` | Sets the flow of a Sankey diagram from one node to another (value 0 or less: no flow); nodes come and go with their flows. |
| `removeSeries(name string)` | Takes the series name out of the chart. |
| `getValues(name string) []float` | Gives the values of the series name (of a time series without their times, of a scatter plot the ys), empty when it is not there. |
| `getPickedSeries() string` | Gives the name of the series of the point (bar, slice, cell) the user clicked last, "" before the first click. In an OnSelect handler it is the one just clicked. |
| `getPickedIndex() int` | Gives the index of the point the user clicked last in its series (0 is the first; for a pie or donut the slice, for a heat map the column), -1 before the first click. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Chart1.setKind(…)`.

## DataGrid {#item-datagrid}

A table the user can work with: a click on a column header sorts by it (up, down, then back to the order of the data), the fields under the headers filter the rows, and a double click (or Enter, or F2, on the selected row) edits a cell in place. Enter or leaving the cell keeps the new value, Esc puts the old one back, Tab goes on to the next cell; after every change OnEdit runs. A click selects a row (OnChange); the arrow keys move the selection. Sorting and filtering only change what is shown: `getRows()` gives the rows in their own order, as the user edited them, and `getItemIndex()`, `getEditedRow()` and the rows of `getCell` count in that order.

Each line of Columns is a column: its title, and after `|` its type and flags. The types are `text` (the default), `number` (right-aligned, sorted as numbers, edited in a number field), `date` (as `2026-11-25`, edited with a date picker) and `check` (a tick box, ticked with `true`, `yes`, `1` or `x`; the user ticks it in place); `readonly` keeps the user from changing the column. For example `Age | number` or `Id | number, readonly`. A filter field takes text that a cell contains (any case); for number and date columns also `> 30`, `<= 2026-06-30`, `= 5` or `!= 0`; a check column has All, yes and no. Every cell is text for the program: `setCell(row, column, "29")`.

{{pic:items/DataGrid.png}}

```cgr
func (g GUI) DataGrid1Edit(values map<string, json.Value>) Result<bool, string> {
	row := g.DataGrid1.getEditedRow()
	if g.DataGrid1.getEditedColumn() == 2 && strings.atoi(g.DataGrid1.getCell(row, 2)).isErr() {
		g.DataGrid1.setCell(row, 2, "0") // not a whole number: put a valid one back
	}
	g.Label1.setCaption("Changed: " + g.DataGrid1.getCell(row, 0))
	return Ok(true)
}
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Columns | The columns, one per line: a title, and after `|` the type (`text`, `number`, `date`, `check`) and `readonly`. | samples, as in the picture |
| Rows | Sample rows for the designer, one per line, the cells separated by `|`: `Ada | Admin`. | samples, as in the picture |
| ItemIndex | The selected row (in the order of Rows, 0 is the first); -1: none. | -1 |
| Editable | The user can edit the cells (except those of `readonly` columns). | true |
| Sortable | A click on a column header sorts by that column. | true |
| Filterable | A filter field under every column header. | true |
| Striped | Every other row has a light background. | true |

A new DataGrid is 440 × 190 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user selects another row.
* **OnEdit** runs when the user has changed a cell: `getEditedRow()` and `getEditedColumn()` say which. It gets this handler as soon as it is placed.

```cgr
func (g GUI) DataGrid1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}

func (g GUI) DataGrid1Edit(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setColumns(columns []string)` | Replaces the columns: a title each, with its type and flags after \| ("Age \| number", "Id \| number, readonly"). |
| `getColumns() []string` | Gives the columns: a title each, with its type and flags after \| ("Age \| number", "Id \| number, readonly"). |
| `setRows(rows [][]string)` | Replaces the rows: a list of cells per row. |
| `getRows() [][]string` | Gives the rows, as the user edited them, in their own order (not as sorted or filtered). |
| `setItemIndex(index int)` | Selects the entry at index (0 is the first, -1 selects none). |
| `getItemIndex() int` | Gives the index in getRows of the selected row (0 is the first, -1 when none is selected). |
| `setEditable(editable bool)` | Lets the user change the cells (true) or not (false). |
| `getEditable() bool` | Reports whether the user can change the cells. |
| `setSortable(sortable bool)` | Lets the user sort by clicking a column header (true) or not (false). |
| `getSortable() bool` | Reports whether the user can sort by a column. |
| `setFilterable(filterable bool)` | Shows (true) or hides (false) the filter fields under the headers. |
| `getFilterable() bool` | Reports whether the filter fields are shown. |
| `getCell(row, column int) string` | Gives the cell at row and column of getRows (0 is the first), "" when there is none. |
| `setCell(row, column int, value string)` | Changes the cell at row and column of getRows (0 is the first); a row or column that is not there is left alone. |
| `getEditedRow() int` | Gives the row (in getRows) of the cell the user changed last, -1 before the first change. In an OnEdit handler it is the row just changed. |
| `getEditedColumn() int` | Gives the column of the cell the user changed last (0 is the first), -1 before the first change. |

And those of every item ([Common to all items](#items-common)). In the code: `g.DataGrid1.setColumns(…)`.

## Divider {#item-divider}

A line between parts of the GUI, with an optional text in the middle (such as "or").

{{pic:items/Divider.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text in the middle; empty for a plain line. | (empty) |
| Orientation | `horizontal` or `vertical`. | `horizontal` |

A new Divider is 240 × 18 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Divider has no events.

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Divider1.setCaption(…)`.

## HtmlView {#item-htmlview}

Formatted text from the program: headings, paragraphs, lists, tables, code, pictures, links, in the fonts and colours of the theme. `setHtml` gives it new HTML, for example made with the module *template* or converted from Markdown. Scripts and event handlers in it are left out; links open in the browser of the system, and `#name` links go to that part of the text.

{{pic:items/HtmlView.png}}

```cgr
t := template.parseHTML("<h2>{{.name}}</h2><p>{{.text}}</p>")?
g.HtmlView1.setHtml(t.render(json.toValue(person))?)
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| HTML | The HTML it shows. | samples, as in the picture |

A new HtmlView is 300 × 160 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A HtmlView has no events.

**Methods**

| Method | |
| --- | --- |
| `setHtml(html string)` | Shows this HTML (scripts and event handlers are left out; links open in the browser). |
| `getHtml() string` | Gives the HTML it shows. |

And those of every item ([Common to all items](#items-common)). In the code: `g.HtmlView1.setHtml(…)`.

## Image {#item-image}

A picture: a file of the frontend (`frontend/src/assets`), a web address or a `data:` URL. Its OnClick handler makes it a picture to click.

{{pic:items/Image.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Src | The address of the picture: a file of the frontend (`assets/logo.png`), a web address or a `data:` URL. | (empty) |
| Alt | A text that describes the picture. | (empty) |

A new Image is 120 × 96 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnClick** runs when the user clicks it.

```cgr
func (g GUI) Image1Click(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setSrc(src string)` | Sets the address of the picture, for example a file in frontend/src/assets or a data: URL. |
| `getSrc() string` | Gives the address of the picture, for example a file in frontend/src/assets or a data: URL. |
| `setAlt(alt string)` | Sets the text that describes the picture. |
| `getAlt() string` | Gives the text that describes the picture. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Image1.setSrc(…)`.

## Kbd {#item-kbd}

Keys of the keyboard, such as a shortcut: `Ctrl+Shift+S` shows three keys.

{{pic:items/Kbd.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The keys, separated by `+`. | `Ctrl+S` |

A new Kbd is 120 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Kbd has no events.

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Kbd1.setCaption(…)`.

## Label {#item-label}

A line of text.

{{pic:items/Label.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text it shows. | its name (Label1) |

A new Label is 80 × 24 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnClick** runs when the user clicks it.

```cgr
func (g GUI) Label1Click(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Label1.setCaption(…)`.

## Loading {#item-loading}

An animation that shows that something is busy, as large as fits its box, in its Text color. Show it while work is going on with `setVisible(true)`. A disabled Loading item stands still.

{{pic:items/Loading.png}}

```cgr
g.Loading1.setVisible(true)  // while the work goes on
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Kind | The animation: `spinner`, `dots`, `ring`, `ball`, `bars` or `infinity`. | `spinner` |

A new Loading is 32 × 32 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Loading has no events.

**Methods**

| Method | |
| --- | --- |
| `setKind(kind string)` | Sets the animation: "spinner", "dots", "ring", "ball", "bars" or "infinity". |
| `getKind() string` | Gives the animation: "spinner", "dots", "ring", "ball", "bars" or "infinity". |

And those of every item ([Common to all items](#items-common)). In the code: `g.Loading1.setKind(…)`.

## ProgressBar {#item-progressbar}

How far some work has got, as a bar from 0 to Max.

{{pic:items/ProgressBar.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Value | How far it is, from 0 to Max. | 40 |
| Max | The highest value. | 100 |

A new ProgressBar is 160 × 16 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A ProgressBar has no events.

**Methods**

| Method | |
| --- | --- |
| `setValue(value float)` | Sets the current value. |
| `getValue() float` | Gives the current value. |
| `setMax(max float)` | Sets the highest value. |
| `getMax() float` | Gives the highest value. |

And those of every item ([Common to all items](#items-common)). In the code: `g.ProgressBar1.setValue(…)`.

## RadialProgress {#item-radialprogress}

How far some work has got, as a ring, with the percentage in it.

{{pic:items/RadialProgress.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Value | How far it is, from 0 to Max. | 70 |
| Max | The highest value. | 100 |
| Show text | Shows the percentage in the ring. | true |

A new RadialProgress is 56 × 56 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A RadialProgress has no events.

**Methods**

| Method | |
| --- | --- |
| `setValue(value float)` | Sets the current value. |
| `getValue() float` | Gives the current value. |
| `setMax(max float)` | Sets the highest value. |
| `getMax() float` | Gives the highest value. |

And those of every item ([Common to all items](#items-common)). In the code: `g.RadialProgress1.setValue(…)`.

## Skeleton {#item-skeleton}

A shimmering placeholder that stands for content that is still loading: a box, a circle or lines of text.

{{pic:items/Skeleton.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Shape | `box`, `circle` or `lines` (three lines of text). | `lines` |

A new Skeleton is 180 × 60 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Skeleton has no events.

**Methods**

Only those of every item ([Common to all items](#items-common)): `g.Skeleton1.setVisible(false)`, …

## Stat {#item-stat}

A number with what it means: a title, the value in large print, and a description below it.

{{pic:items/Stat.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Title | The title above the value. | `Downloads` |
| Value | The value, shown large. | `31K` |
| Description | The text below the value. | `+12% this month` |

A new Stat is 170 × 84 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Stat has no events.

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setText(text string)` | Sets the value shown large. |
| `getText() string` | Gives the value shown large. |
| `setDescription(description string)` | Sets the text below the value. |
| `getDescription() string` | Gives the text below the value. |

And those of every item ([Common to all items](#items-common)). In the code: `g.Stat1.setCaption(…)`.

## Status {#item-status}

A coloured dot, with an optional caption: online, busy, an error. With Pulse the dot pulses.

{{pic:items/Status.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Caption | The text next to the dot; may be empty. | `Online` |
| Variant | The colour, from the theme: `primary`, `secondary`, `success`, `warning`, `error`, `info` or `neutral`. | `success` |
| Pulse | The dot pulses. | false |

A new Status is 100 × 22 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Status has no events.

**Methods**

| Method | |
| --- | --- |
| `setCaption(caption string)` | Sets the text the item shows. |
| `getCaption() string` | Gives the text the item shows. |
| `setVariant(variant string)` | Sets the colour: "primary", "success", "warning", "error", "info", .... |
| `getVariant() string` | Gives the colour: "primary", "success", "warning", "error", "info", .... |

And those of every item ([Common to all items](#items-common)). In the code: `g.Status1.setCaption(…)`.

## Steps {#item-steps}

The steps of a process, numbered: those before Current are done (ticked), Current is highlighted.

{{pic:items/Steps.png}}

**Properties**

| Property | | Default |
| --- | --- | --- |
| Items | The steps, one per line. | `Account / Details / Confirm` |
| Current | The current step; 0 is the first, and the ones before it are done. | 1 |
| Vertical | The steps from top to bottom instead of left to right. | false |

A new Steps is 340 × 58 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

A Steps has no events.

**Methods**

| Method | |
| --- | --- |
| `setItems(items []string)` | Replaces the entries of the list. |
| `getItems() []string` | Gives the entries of the list. |
| `setCurrent(current int)` | Sets the current step (0 is the first; the ones before it are done). |
| `getCurrent() int` | Gives the current step (0 is the first; the ones before it are done). |

And those of every item ([Common to all items](#items-common)). In the code: `g.Steps1.setItems(…)`.

## Table {#item-table}

Rows of cells under column headers; clicking a row selects it and runs OnChange. In the designer, Rows are sample rows to see the layout; the program gives it its real rows with `setRows`.

{{pic:items/Table.png}}

```cgr
g.Table1.setColumns([]string{"Name", "Role"})
g.Table1.setRows([][]string{[]string{"Ada", "Admin"}, []string{"Linus", "Editor"}})
row := g.Table1.getItemIndex() // -1: none selected
```

**Properties**

| Property | | Default |
| --- | --- | --- |
| Columns | The column headers, one per line. | `Name / Role` |
| Rows | Sample rows for the designer, one per line, the cells separated by `|`: `Ada | Admin`. | `Ada | Admin / Linus | Editor` |
| ItemIndex | The selected row: 0 is the first, -1 none. | -1 |
| Striped | Every other row has a light background. | true |

A new Table is 340 × 150 pixels. It also has the properties of every item: Name, Parent, the position and size, Enabled, Visible, Hint, Hint place, Print, and the Style and Border sections ([Common to all items](#items-common)).

**Events**

* **OnChange** runs when the user clicks a row.

```cgr
func (g GUI) Table1Change(values map<string, json.Value>) Result<bool, string> {
	return Ok(true)
}
```

**Methods**

| Method | |
| --- | --- |
| `setColumns(columns []string)` | Replaces the column headers. |
| `getColumns() []string` | Gives the column headers. |
| `setRows(rows [][]string)` | Replaces the rows: a list of cells per row. |
| `getRows() [][]string` | Gives the rows: a list of cells per row. |
| `setItemIndex(index int)` | Selects the entry at index (0 is the first, -1 selects none). |
| `getItemIndex() int` | Gives the index of the selected row (0 is the first, -1 when none is selected). |

And those of every item ([Common to all items](#items-common)). In the code: `g.Table1.setColumns(…)`.
