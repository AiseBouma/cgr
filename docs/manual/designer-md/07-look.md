# Style, fonts, borders and colours {#look}

## Style

The **Style** section of the inspector has CSS-like properties for every item. Leave one empty to keep the item's own
look.

| Property | CSS | Example |
| --- | --- | --- |
| Margin, Padding | `margin`, `padding` | `8`, `4px 8px`, `0 auto` |
| Font | `font` | a font of the Fonts tab: `heading`, `mono`, … (below) |
| Font size | `font-size` | `14`, `1.2em` |
| Font weight | `font-weight` | `bold` |
| Text color, Background | `color`, `background` | `#2563eb`, `red`, `rgb(37, 99, 235)`, `brand.primary` |
| Text align (Label, Button, Edit, Memo) | `text-align` | `center` |

A plain number is pixels. Every colour can also be a colour of the theme, such as `brand.primary` (below).

## Fonts

The **Fonts** tab holds the fonts of the GUI: named text styles, each with a **family**, a **size** and a **weight**.
Items take them by role, so changing one font changes every item of that role at once:

| Font | Used for | Default |
| --- | --- | --- |
| `body` | the text of the GUI: Labels, CheckBoxes, RadioButtons, and everything without a font of its own | system font, 13 px |
| `input` | what the user types and chooses: Edit, Memo, ComboBox, ListBox, FileChooser, NumberEdit, DateEdit, PinInput | as body, 13 px |
| `button` | Buttons, MenuButtons, and the button of a FileChooser | as body, 13 px |
| `title` | the title of a Dialog, the caption of a GroupBox and the header of a Collapse | as body, 13 px, semibold |
| `heading` | headings: give a Label the Font heading | as body, 20 px, semibold |
| `note` | small print: the badge of an Indicator, Badges, the title of a Stat, hints and status lines | as body, 11 px |
| `mono` | code, paths and numbers in columns | a monospaced font, 12 px |
| `extra1` … `extra3` | fonts of your own | as body, 13 px |

The family is written as in CSS (`Georgia, "Times New Roman", serif`); the field suggests common ones. The size is a
number of pixels, from 6 to 200. An empty
family means the family of `body`, so changing body's family changes all of them. **Reset fonts** puts the defaults
back.

The **Font** property in the Style section of an item names one of these fonts. On a widget it sets the font of that
widget, for example `heading` for a Label that is a heading, or `mono` for a Memo with code. On a container it sets
the font of everything in it: also of its fields and buttons, which otherwise keep their role's font. Font size and
Font weight, below it, change a part of the chosen font for that item only.

In the generated GUI the fonts are CSS variables in `gui.css` (`--wgd-font-body`, `--wgd-font-heading`, …), on
`.wf-gui`. While the app runs, `g.Label1.setStyle("font", "var(--wgd-font-heading)")` gives an item another font.

## Borders

The **Border** group, below all other properties, has every CSS border property, in parts that fold open with a click:
**All sides** (`border`, `border-width`, `border-style`, `border-color`), **Top**, **Right**, **Bottom** and **Left**
(each with its width, style and colour), **Radius** (`border-radius` and the four corners), **Image** (`border-image`
and its parts) and **Logical** (`border-block`, `border-inline`, their start and end sides, and the logical corner
radii). A number next to a part says how many of its properties are set. Values are written as in CSS
(`1px solid #94a3b8`, `4px 8px`, `10px / 20px`, `url(frame.png) 30 round`). Later properties win over earlier ones,
as in CSS, so `border-top-color` changes the top of a `border`.

The **Borders** tab of the ribbon is a quicker way, for all selected items at once. It has a section for **All**
sides and one each for **Top**, **Bottom**, **Left** and **Right**:

* **All** has four choices: **No border** (also not the border an item has of itself, such as an Edit's),
  **Default** (the item's own border), **Adjusted** and **Per side**.
* With **Per side**, the side sections are on and All's own settings are off; switching to it keeps the look.
* Each side has **No border**, **Default** and **Adjusted**. Only **Adjusted** makes the style, width and colour
  usable; they start as a solid 1 px line in `border.default`.
* **Corners** rounds the corners of the selected items.

## The colour theme

The **Colors** tab holds the colour theme of the GUI: six palettes, and which one the GUI shows.

* **Theme** chooses the palette you see and edit, and with it what the GUI shows when it runs:

  | Theme | When the GUI runs |
  | --- | --- |
  | light | your light palette |
  | dark | your dark palette |
  | system – light | the GUI follows the system: this palette when the system is light |
  | system – light – high contrast | … when the system has a light contrast theme |
  | system – dark | … when the system is dark |
  | system – dark – high contrast | … when the system has a dark contrast theme |

  A new GUI starts with the system palette your computer has now, so by default an app follows the system, as a
  window of the module *webview* does. Choose light or dark when the app should always look the same.

  Choosing one of the four system palettes means the GUI follows the system, and chooses among the four itself
  (also when the user switches the system while the app runs). Choose each of them in turn to edit its colours.
* In the system palettes some colours come from the system, so their pickers are greyed out: the **accent colour**
  the user chose for the system (Brand primary, primary hover, on primary, and Border focus) in system – light and
  system – dark, and in the **high-contrast** palettes nearly all: background, surface, brand, text and border,
  from the colours of the contrast theme. The designer shows them as the computer it runs on has them now; where the
  system has none (high contrast that is not on, or a system without an accent colour), the colour shown is the one
  used, a sensible default. The status and user-defined colours stay yours in every palette.
* The defaults of the system palettes follow the look of Windows 11: its light and dark greys, and for high contrast
  its *Desert* and *Night sky* contrast themes.
* The groups are **Background** (primary, secondary, overlay), **Surface** (default, elevated, hover, active),
  **Brand** (primary, primary hover, on primary, secondary, secondary hover, on secondary), **Text** (primary,
  secondary, muted, disabled), **Border** (default, subtle, focus), **Status** (success, warning, error and info, each
  with its "on" colour) and **User defined** (extra 1 to 10).
* **Reset colors** puts the default colours back in the palette being shown.
* **Apply to items** gives the selected items the theme's colours a new item gets (with nothing selected: all items,
  and the GUI its background), for designs made before, or to undo your own colour choices.

Every colour property can name a palette colour as `group.name`: `brand.primary`, `status.error`,
`userdefined.extra3`, also in borders (`2px solid border.focus`). Every colour box opens the palette, with
**Custom…** for any other colour. An item with palette colours follows the theme, light or dark.

New items get the theme's colours:

| Item | Text color | Background | Border color |
| --- | --- | --- | --- |
| Label, CheckBox, RadioButton, FlexBox, GridBox | `text.primary` | | |
| Button, Edit, Memo, ComboBox, ListBox, FileChooser | `text.primary` | `surface.default` | `border.default` |
| GroupBox, Panel | `text.primary` | | `border.default` |
| Dialog | `text.primary` | `surface.default` | |
| Loading | `brand.primary` | | |
| Splitter | | `border.default` | |

The items' own look uses the palette too: hover, pressed and disabled looks of buttons and fields (`surface.hover`,
`surface.active`, `text.disabled`), the focus ring (`border.focus`), placeholders (`text.muted`), and the tick, slider
and progress colour (`brand.primary`).

In the generated GUI the palettes are CSS variables in `gui.css` (`--wgd-brand-primary`, `--wgd-status-on-error`, …),
the light one on `.wf-gui` and the others on `.wf-gui[data-theme="dark"]`, `[data-theme="system-light-hc"]` and so on; the colours the system gives are set on the GUI itself. Your own CSS can use them too.

### Switching the theme in the program {#set-theme}

The program switches the GUI at once, for example from a menu or a setting:

```cgr
g.setTheme("dark")    // "light", "dark", or "system": as the system, also when the user switches it later
g.getTheme()          // how it looks now: "light" or "dark"
g.getPalette()        // the palette shown: light, dark, system-light, system-light-hc, system-dark or system-dark-hc
g.getHighContrast()   // whether that is a high-contrast palette
g.getThemeSetting()   // what was asked for: "light", "dark" or "system"
```

A GUI starts as Theme says: a system palette (where a new design starts) as `setTheme("system")`, light or dark as
`setTheme("light")` or `setTheme("dark")`. The window follows the GUI: its title bar on
Windows, and GTK's light or dark preference on Linux (so file and message dialogs match). The window module has the
same for a window of your own, `w.setTheme`, and `webview.systemColors()` gives the colours of the system itself (see
*webview* in the cgr Programmer's Manual).

High contrast is read from Windows (its contrast themes) and on Linux from the desktop (the high-contrast setting of
GNOME and the desktop portal) or a HighContrast GTK theme.
