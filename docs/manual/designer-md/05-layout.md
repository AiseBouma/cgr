# Layout {#layout}

In a **Panel**, a **GroupBox**, a **Dialog** and on the GUI itself, every item has its own Left and Top. That is quick
for a GUI of a fixed size. For a GUI that adapts to the size of the window, use a **FlexBox** or a **GridBox**: they
place their items in order, and an item in them has no Left and Top.

## FlexBox and GridBox

A **FlexBox** places its items in a row or column, in their order: Direction, Wrap, Justify content, Align items, Align
content and Gap are the CSS flexbox properties (see [FlexBox](#item-flexbox)). A new FlexBox fills its parent: Left and
Top 0, Width and Height `100%`. A **GridBox** places them in Columns of equal width ([GridBox](#item-gridbox)). Drag an
item over a neighbour, or in the object tree, to change the order.

Every item in a FlexBox has the flex item properties, in the **Flex item** section of the inspector:

| Property | CSS |
| --- | --- |
| Grow, Shrink | `flex-grow`, `flex-shrink` (both 0 unless set) |
| Basis | `flex-basis` (a length; empty for the default) |
| Align self | `align-self` |
| Order | `order` |

**Grow** lets an item take up the spare room. An item that is stretched (Align items or Align self `stretch`) gets its
size across the direction from the FlexBox, so its own Width (in a column) or Height (in a row) is not used. Use
**Padding** in the Style section for room inside the FlexBox.

A typical window is a FlexBox in a column: a toolbar row, a content area with Grow 1, and a row of buttons at the
bottom, each of which is a FlexBox in a row. A [Splitter](#item-splitter) between two items of a FlexBox lets the user
share the room between them; nest FlexBoxes for splitters both ways. A [Collapse](#item-collapse) in a FlexBox column
makes the items after it move up when it closes.
