# Items: what they share {#items}

The next three chapters describe every item: the **containers**, which hold other items, the **input** items, which
the user acts on, and the **display** items, which show something. The components panel has the same three sections.
Each item has a section with what it does, a picture, its properties with their defaults, its events with the handler
they get, and its methods. Many items follow the components of FlyonUI and take the colours of the theme.

## Common to all items {#items-common}

Every item has these properties:

| Property | |
| --- | --- |
| Name | Its name, also in the code: `g.ButtonOK`. Letters, digits and `_`, not a keyword of cgr. |
| Parent | The container it is in, or the GUI (or the Dialog it is on). |
| Left, Top | Its place in its container, in pixels or as a CSS length; not in a FlexBox or GridBox, which place their items. |
| Width, Height | Its size, in pixels or as a CSS length (`100%`, `auto`, `calc(100% - 16px)`). |
| Enabled | Whether it can be used; a disabled item is greyed out. Disabling a container disables what is in it. |
| Visible | Whether it is shown. |
| Hint | A tooltip: a box beside the item, in the colours of the theme, shown when the pointer rests on it a moment, or when the item gets the focus from the keyboard. `setHint` may give it several lines (`\n`). |
| Hint place | Where the tooltip shows: top (the default), bottom, left or right; the other side when there is no room. |
| Print | Whether it is on paper when the window is printed: always, never (a toolbar, the buttons) or only when printing (a heading for the paper). See [Printing](#printing). |
| Style | Margin, Padding, Font, Font size, Font weight, Text color, Background, Text align ([Style, fonts, borders and colours](#look)). |
| Border | Every CSS border property ([Borders](#look)). |
| Flex item | In a FlexBox: Grow, Shrink, Basis, Align self, Order ([Layout](#layout)). |
| Check | Input items only: Required and, for Edit and Memo, Min length, Max length and Pattern, with a Message ([Checking input](#checks)). |

and these methods (each item is a field of `GUI`: `g.ButtonOK.setEnabled(false)`):

| Method | |
| --- | --- |
| `name() string` | Gives the name of the item in the designer. |
| `setEnabled(enabled bool)` | Makes the item usable (true) or greys it out (false). |
| `getEnabled() bool` | Reports whether the item can be used. |
| `setVisible(visible bool)` | Shows (true) or hides (false) the item. |
| `getVisible() bool` | Reports whether the item is shown. |
| `setHint(hint string)` | Sets the tooltip shown when the pointer rests on the item. |
| `getHint() string` | Gives the tooltip shown when the pointer rests on the item. |
| `setStyle(property, value string)` | Sets a CSS property of the item, for example setStyle("width", "100%") or setStyle("background", "#fde68a"). An empty value removes the property again. |

The methods work from the moment the GUI is attached to its window (`g.attach(w)` in `main.cgr`): in a handler, or
later in a coroutine of your own. Every setter has a getter that answers at once: the generated code keeps a copy of
every item's properties, which the page keeps up to date (in a handler it is exactly what the user left).

An event runs a **handler**: a method of `GUI` in `gui/handlers.cgr`, which Save adds when an item gets an event. It
gets the values of the input items (`values`, keyed by item name), and returns `Ok(true)`, or an `Err` that shows in
the console of the page (a panic also shows in a red bar at the bottom of the window). [Writing the code](#code)
tells more.
