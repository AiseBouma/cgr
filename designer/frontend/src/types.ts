export type WidgetType =
  | 'Label'
  | 'Button'
  | 'Edit'
  | 'Memo'
  | 'CheckBox'
  | 'RadioButton'
  | 'ComboBox'
  | 'ListBox'
  | 'GroupBox'
  | 'ProgressBar'
  | 'Slider'
  | 'Image'
  | 'Splitter'
  | 'Loading'
  | 'Indicator'
  | 'Dialog'
  | 'FileChooser'
  | 'Switch'
  | 'NumberEdit'
  | 'DateEdit'
  | 'DateRange'
  | 'DataGrid'
  | 'Chart'
  | 'TreeView'
  | 'Card'
  | 'Accordion'
  | 'Toolbar'
  | 'Drawer'
  | 'IconButton'
  | 'Autocomplete'
  | 'ChipSet'
  | 'ColorPicker'
  | 'HtmlView'
  | 'Rating'
  | 'PinInput'
  | 'Tabs'
  | 'Pagination'
  | 'MenuButton'
  | 'Link'
  | 'Badge'
  | 'Alert'
  | 'Avatar'
  | 'Kbd'
  | 'Divider'
  | 'Stat'
  | 'Status'
  | 'Skeleton'
  | 'RadialProgress'
  | 'Steps'
  | 'Table'
  | 'Collapse'
  | 'Pages'
  | 'Page'
  | 'Panel'
  | 'FlexBox'
  | 'GridBox'
  | 'Window';

export type PropValue = string | number | boolean;

/** A position or size: pixels, or a CSS length such as '100%' or 'auto'. */
export type Len = number | string;

export interface Widget {
  id: string;
  type: WidgetType;
  name: string;
  /** Id of the container this control sits in, '' for the GUI. */
  parent: string;
  left: Len;
  top: Len;
  width: Len;
  height: Len;
  props: Record<string, PropValue>;
  events: Record<string, string>;
}

/** Properties of the GUI as a whole. */
export interface GuiProps {
  caption: string;
  width: number;
  height: number;
  color: string;
}

/** The GUI as the designer holds it. The JSON in a .gui file is the same without the
 *  ids and with `parent` as a control name; see docText() and loadDoc(). */
import type { Theme } from './theme';
import type { Fonts } from './fonts';

export interface GuiDoc {
  version: 1;
  gui: GuiProps;
  /** The colour theme: a light and a dark palette (Colors tab). */
  theme: Theme;
  /** The fonts: named text styles (Fonts tab). */
  fonts: Fonts;
  widgets: Widget[];
  /** The menu bar of the window: its menus (empty: none). */
  menu: MenuEntry[];
}

/**
 * An entry of the menu bar: a menu with entries, a command (it becomes a field of GUI, MenuCommand, and runs its
 * handler) or a separator. The .gui file has the same without the ids.
 */
export interface MenuEntry {
  id: string;
  kind: 'menu' | 'command' | 'separator';
  /** & marks the letter for Alt: "&File". */
  caption: string;
  /** A command: its name in the code (g.MenuOpen). */
  name: string;
  /** A command: "Ctrl+O", '' for none. */
  shortcut: string;
  /** A command: the method of GUI it runs (MenuOpenClick), '' for none. */
  handler: string;
  enabled: boolean;
  /** A menu: its entries. */
  items: MenuEntry[];
}

export type PropKind = 'string' | 'number' | 'boolean' | 'lines' | 'color' | 'select' | 'length' | 'header' | 'icon';

export interface PropDef {
  key: string;
  label: string;
  kind: PropKind;
  /** Choices of a 'select' property. */
  options?: string[];
  /** How a 'select' shows its empty choice ('(default)' when not given). */
  empty?: string;
}
