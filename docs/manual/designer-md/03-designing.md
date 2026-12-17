# Designing the GUI {#designing}

## Placing items

* **Drag** a container or widget from the components panel onto the GUI or into a container. The container it will
  go into lights up green. In a FlexBox or GridBox it goes in front of the item you drop it on, or at the end when you
  drop it on an empty part. Esc while dragging cancels.
* Or **click** a component and then click where it goes. Esc puts it away.
* Or **double-click** it: it goes into the selected container, or onto the GUI.

The components panel has three sections, Containers, Input and Display, each sorted by name; they fold away with a
click on their header. The tooltip of each item says in a few words what it is for. The **<** button next to Pointer makes the panel narrow, with only the icons, three to a row (the
tooltip of an icon gives its name); **>** shows the names again. The designer remembers the choice. A Dialog is not
placed on the GUI: clicking it adds a dialog on a page of its own (see [Dialog](#item-dialog)).

## Selecting, moving and resizing

* Click an item to select it; **Shift+click** adds to the selection or takes an item out of it. Drag on an empty part
  of the GUI to select the items in a rectangle. **Ctrl+A** selects everything on the page that is shown.
* A click outside the GUI (the grey around it, or its title bar) selects nothing: the inspector then shows the GUI's
  own properties.
* **Drag** a selected item to move it, and the square handles to resize it. Dragging items onto a container moves them
  into it; the Parent row of the inspector does the same.
* **Arrow keys** move the selection by one pixel, **Ctrl+arrows** by ten, **Shift+arrows** resize it.
* Inside a FlexBox or GridBox the container decides where items go: drag an item over a neighbour to change the order,
  or use **To front** and **To back** (Home tab), which move it to the end or the start.
* While you drag an item, or a handle, it **snaps** to the edges and centres of the items next to it and of its
  container, and red guide lines show where (see below). Hold **Alt** to drag without snapping.
* **Cut**, **Copy**, **Paste** (Ctrl+X, C, V) and **Delete** work on the selection and everything in it. Paste puts
  the copy into the selected container, or next to the original. A copy gets handlers of its own.
* **Undo** and **Redo** (Ctrl+Z, Ctrl+Y) go back and forth through every change.

## Arranging items {#arrange}

The **Arrange** tab lines items up. It works on items placed at their own Left and Top: on the GUI, in a dialog, or
in a Panel, GroupBox, Card, Collapse or Page. The items of a FlexBox, GridBox or Pages are placed by their container,
so these commands leave them alone (and are greyed out when only such items are selected). The selected items must be
in one container, because their Left and Top count from there.

| Command | |
| --- | --- |
| Align Left, Center, Right | Gives the items the left edge, the centre or the right edge of the item selected first. |
| Align Top, Middle, Bottom | The same up and down. |
| Same width, Same height, Same size | Gives the items the width and/or the height of the item selected first. |
| Space across, Space down | Spaces three or more items evenly: the outer two stay, and the room between them is shared out equally. |
| Center across, Center down | Centres the selection, as one block, in its container (or the GUI or dialog). |
| To front, To back | As on the Home tab. |
| Snap | Switches snapping while dragging on and off (on by default; the designer remembers it). |

So select the item to line up with first, then Shift+click the others. Align left, right, top and bottom are also on
the Home tab. Every command is one step of Undo.

**Snapping.** While an item (or several) is dragged, its left edge, centre and right edge snap to those of the other
items in its container and to the edges and the centre of the container, when they come within 5 pixels; the same goes
up and down. A red dashed line across the container shows each line it snapped to. A resize handle snaps the edge it
moves in the same way. Holding **Alt** drags freely, and **Snap** on the Arrange tab turns it off altogether. Arrow
keys never snap.

{{pic:items/snap.png}}

## The object tree and the inspector

The **object tree** lists the items as they are nested; clicking one selects it (and shows its page, when it is in a
dialog).

**Hidden items.** An item whose Visible is off is not drawn on the GUI, as when the app runs (in a FlexBox or GridBox
it takes no room either), also while it is selected: the inspector still changes it. A hidden container does show,
with a dashed outline, while an item in it is selected, so you can work on that item. In the tree a hidden item is
greyed, and the **eye** at the right of every item switches Visible on and off. That makes it easy to design panels
that lie on top of each other, such as the pages of Tabs: untick all but one, and switch the eyes to the one you work
on. (A [Pages](#item-pages) container does that by itself.)

**Drag an item in the object tree** to move it: dropped on the upper or lower part of another item it goes before or
after that item, in the same container; dropped on the middle of a container (or on GUI) it goes inside, at the end. A
line or a frame shows where it will go, and a red frame where it cannot (a Splitter only goes in a FlexBox, a Dialog
stays at the top, and nothing goes inside itself). This is the easiest way to put a Splitter between two items, or to
change the order in a FlexBox or GridBox. Esc cancels; Undo puts it back.

The **object inspector** has two tabs:

* **Properties**: the item's Name, its Parent (the container it is in), the properties of its type, its position and
  size, Enabled, Visible, Hint (the tooltip), Hint place and Print, then the sections **Flex item** (in a FlexBox), **Style** and
  **Border**, which fold open with a click.
* **Events**: the events of the item, each with the name of its handler (see [Writing the code](#code)).

**Hint** is the tooltip of an item: a box in the colours of the theme, beside the item on the side **Hint place**
says, shown when the pointer rests on it a moment (and when it gets the focus from the keyboard). Try it in the
preview (F9).

{{pic:items/hint.png}}

Text properties such as Caption apply while you type. Other values apply when you press Enter or leave the field;
Save, Run and the other shortcuts also take the value that is still being typed. A value that is not valid is refused
with a message that says what is expected.

**Left, Top, Width and Height** take a number of pixels or a CSS length: `100%`, `50vw`, `2em`, `auto` or
`calc(100% - 16px)`. Dragging or resizing an item turns the value you change into pixels; a `%` width stays `%` when
you only move the item.

## The GUI itself

With nothing selected the inspector shows the properties of the GUI:

* **Caption**: the title of the app's window.
* **Color**: its background; empty means the theme's `background.primary`.
* **Width** and **Height**: the size the window starts with. The GUI fills the window, so its colour covers the whole
  window, and items sized in `%` (such as a FlexBox at `100%`) grow and shrink with it.
* **Icon**: the icon of the app (see [The icon of the app](#projects)).

## Preview

**Preview** (F9) turns the GUI into a working one: you can type in its fields, tick its boxes and drag its splitters,
to see how it behaves. Its handlers do not run; that needs **Run**. Esc or F9 goes back to designing.
