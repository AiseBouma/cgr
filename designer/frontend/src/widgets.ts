import type { Len, PropDef, PropValue, WidgetType } from './types';
import { LOADING_KINDS } from './loading';
import { ICON_NAMES, WIDGETS } from '../../codegen/widgets.js';

/** 'free' positions children by Left/Top; 'flex' and 'grid' place them in order. */
export type Layout = 'free' | 'flex' | 'grid' | 'pages';

export interface TypeDef {
  width: Len;
  height: Len;
  /** Fixed starting position; without it an item starts where it is dropped. */
  left?: Len;
  top?: Len;
  /** Type-specific properties, in inspector order. */
  props: PropDef[];
  defaults: Record<string, PropValue>;
  /** New controls of this type get their name as caption, as in Delphi. */
  captionFromName?: boolean;
  events: string[];
  /** Event that gets a handler as soon as the item is placed. */
  autoEvent?: string;
  /** Set for containers: how the children are laid out. */
  container?: Layout;
  /** The section of the components panel of a widget: input (the user acts on it), display (it shows something) or layout. */
  category?: 'input' | 'display' | 'layout';
  /** Inner markup of a 16x16 SVG palette icon. */
  icon: string;
}

const caption: PropDef = { key: 'caption', label: 'Caption', kind: 'string' };
/**
 * The words of the flexbox properties, default first ('' is "not set").
 * Same as in codegen/css.cgr; start and end become flex-start and flex-end.
 */
export const FLEX = {
  direction: ['row', 'row-reverse', 'column', 'column-reverse'],
  wrap: ['nowrap', 'wrap', 'wrap-reverse'],
  justify: ['start', 'center', 'end', 'space-between', 'space-around', 'space-evenly'],
  align: ['stretch', 'start', 'center', 'end', 'baseline'],
  content: ['', 'start', 'center', 'end', 'stretch', 'space-between', 'space-around', 'space-evenly'],
  self: ['', 'start', 'center', 'end', 'stretch', 'baseline'],
};

/** The CSS flex item properties of an item in a FlexBox. */
export const FLEX_ITEM_PROPS: PropDef[] = [
  { key: 'grow', label: 'Grow', kind: 'number' },
  { key: 'shrink', label: 'Shrink', kind: 'number' },
  { key: 'basis', label: 'Basis', kind: 'length' },
  { key: 'alignSelf', label: 'Align self', kind: 'select', options: FLEX.self },
  { key: 'order', label: 'Order', kind: 'number' },
];

/** A light border from the GUI's own style. The CSS border properties are in the Border section. */
const framedProp: PropDef = { key: 'framed', label: 'Frame', kind: 'boolean' };
const gap: PropDef = { key: 'gap', label: 'Gap', kind: 'length' };
/** What a Button in a Dialog can close it with ('' : it does not close it). Same as DIALOG_RESULTS in codegen/generate.cgr. */
export const DIALOG_RESULTS = ['', 'ok', 'cancel', 'yes', 'no', 'close'];

/** The file dialogs of a FileChooser, the default first. Same as FILE_MODES in codegen/generate.cgr. */
export const FILE_MODES = ['open', 'openMany', 'save', 'folder'];

/** Where the badge of an Indicator sits, the default first. */
export const INDICATOR_PLACES = ['top-end', 'top-center', 'top-start', 'middle-end', 'middle-center', 'middle-start', 'bottom-end', 'bottom-center', 'bottom-start'];

const frame = '<rect x="1.5" y="3.5" width="13" height="9" fill="none" stroke="currentColor"/>';

/**
 * Sample data of a Chart for each kind. A new Chart has that of a line chart; when Kind changes while a Chart still has
 * the sample of a kind, it gets the sample of the new kind (Inspector), so every kind shows something.
 */
const MONTHS = 'Jan\nFeb\nMar\nApr\nMay\nJun';
const SALES = { labels: MONTHS, series: 'Sales | 12, 19, 15, 25, 22, 30\nCosts | 8, 11, 13, 14, 18, 17' };
const SHARE = { labels: 'Chrome\nSafari\nEdge\nFirefox\nOther', series: 'Share | 64, 19, 5, 3, 9' };
export const CHART_SAMPLES: Record<string, { labels: string; series: string }> = {
  line: SALES,
  bar: SALES,
  stackedBar: SALES,
  pie: SHARE,
  donut: SHARE,
  rose: { labels: 'N\nNE\nE\nSE\nS\nSW\nW\nNW', series: 'Wind | 12, 8, 5, 3, 7, 14, 18, 10' },
  radar: { labels: 'Speed\nPower\nRange\nComfort\nPrice\nSafety', series: 'Model A | 8, 6, 7, 5, 4, 9\nModel B | 5, 9, 4, 7, 8, 6' },
  scatter: { labels: '', series: 'Men | 170 68, 175 74, 180 80, 185 85, 178 77, 168 70\nWomen | 160 55, 165 59, 158 52, 170 63, 163 58' },
  timeSeries: { labels: '2026-01-05\n2026-01-12\n2026-01-19\n2026-02-02\n2026-02-16\n2026-03-02', series: 'Visitors | 120, 135, 128, 160, 172, 190\nSign-ups | 12, 18, 15, 22, 30, 28' },
  heatMap: { labels: 'Mon\nTue\nWed\nThu\nFri', series: 'Morning | 3, 7, 2, 9, 4\nAfternoon | 8, 5, 6, 3, 10\nEvening | 1, 2, 9, 7, 5' },
  sankey: { labels: '', series: 'Salary -> Budget | 3000\nSide jobs -> Budget | 800\nBudget -> Rent | 1200\nBudget -> Food | 600\nBudget -> Savings | 900\nBudget -> Other | 1100' },
};

export const TYPES: Record<WidgetType, TypeDef> = {
  Label: {
    category: 'display',
    width: 80, height: 24, props: [caption], defaults: {}, captionFromName: true, events: ['OnClick'],
    icon: '<text x="8" y="13" text-anchor="middle" font-size="13" font-weight="bold" font-family="serif">A</text>',
  },
  Button: {
    category: 'input',
    width: 88, height: 32,
    props: [caption, { key: 'closes', label: 'Close dialog', kind: 'select', options: DIALOG_RESULTS, empty: '(does not close)' }, { key: 'check', label: 'Check input', kind: 'boolean' }],
    defaults: {}, captionFromName: true, events: ['OnClick'], autoEvent: 'OnClick',
    icon: '<rect x="1.5" y="4.5" width="13" height="7" rx="1.5" fill="none" stroke="currentColor"/><text x="8" y="10.5" text-anchor="middle" font-size="5.5" font-family="sans-serif">OK</text>',
  },
  Edit: {
    category: 'input',
    width: 136, height: 24,
    props: [
      { key: 'text', label: 'Text', kind: 'string' },
      { key: 'placeholder', label: 'Placeholder', kind: 'string' },
      { key: 'password', label: 'Password', kind: 'boolean' },
    ],
    defaults: { text: '', placeholder: '', password: false }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: frame + '<text x="3" y="10.5" font-size="6" font-family="sans-serif">ab</text><path d="M11 5v6" stroke="currentColor"/>',
  },
  Memo: {
    category: 'input',
    width: 184, height: 88,
    props: [
      { key: 'text', label: 'Text', kind: 'lines' },
      { key: 'placeholder', label: 'Placeholder', kind: 'string' },
    ],
    defaults: { text: '', placeholder: '' }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="1.5" y="1.5" width="13" height="13" fill="none" stroke="currentColor"/><path d="M4 5h8M4 8h8M4 11h5" stroke="currentColor"/>',
  },
  CheckBox: {
    category: 'input',
    width: 104, height: 24, props: [caption, { key: 'checked', label: 'Checked', kind: 'boolean' }],
    defaults: { checked: false }, captionFromName: true, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="2.5" y="2.5" width="11" height="11" fill="none" stroke="currentColor"/><path d="M5 8l2.5 2.5L11.5 5.5" fill="none" stroke="currentColor" stroke-width="1.6"/>',
  },
  RadioButton: {
    category: 'input',
    width: 112, height: 24,
    props: [caption, { key: 'checked', label: 'Checked', kind: 'boolean' }, { key: 'group', label: 'Group', kind: 'string' }],
    defaults: { checked: false, group: 'group1' }, captionFromName: true, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor"/><circle cx="8" cy="8" r="2.5"/>',
  },
  ComboBox: {
    category: 'input',
    width: 136, height: 24,
    props: [{ key: 'items', label: 'Items', kind: 'lines' }, { key: 'itemIndex', label: 'ItemIndex', kind: 'number' }],
    defaults: { items: 'Item 1\nItem 2', itemIndex: 0 }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: frame + '<path d="M10.5 3.5v9" stroke="currentColor"/><path d="M11.5 7h2l-1 1.800z"/>',
  },
  ListBox: {
    category: 'input',
    width: 136, height: 96,
    props: [{ key: 'items', label: 'Items', kind: 'lines' }, { key: 'itemIndex', label: 'ItemIndex', kind: 'number' }],
    defaults: { items: 'Item 1\nItem 2\nItem 3', itemIndex: -1 }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="1.5" y="1.5" width="13" height="13" fill="none" stroke="currentColor"/><rect x="3" y="6.5" width="10" height="3" fill="currentColor"/><path d="M3.5 4.5h7M3.5 12h6" stroke="currentColor"/>',
  },
  GroupBox: {
    width: 200, height: 120, props: [caption], defaults: {}, captionFromName: true, events: [], container: 'free',
    icon: '<path d="M4 3.5H1.5v11h13v-11H10" fill="none" stroke="currentColor"/><path d="M5.5 3.5h3" stroke="currentColor" stroke-width="2"/>',
  },
  ProgressBar: {
    category: 'display',
    width: 160, height: 16,
    props: [{ key: 'value', label: 'Value', kind: 'number' }, { key: 'max', label: 'Max', kind: 'number' }],
    defaults: { value: 40, max: 100 }, events: [],
    icon: '<rect x="1.5" y="5.5" width="13" height="5" fill="none" stroke="currentColor"/><rect x="2" y="6" width="7" height="4" fill="currentColor"/>',
  },
  Slider: {
    category: 'input',
    width: 160, height: 24,
    props: [
      { key: 'min', label: 'Min', kind: 'number' },
      { key: 'max', label: 'Max', kind: 'number' },
      { key: 'value', label: 'Value', kind: 'number' },
    ],
    defaults: { min: 0, max: 100, value: 50 }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<path d="M1.5 8h13" stroke="currentColor"/><rect x="6.5" y="3.5" width="3" height="9" fill="none" stroke="currentColor"/>',
  },
  Image: {
    category: 'display',
    width: 120, height: 96,
    props: [{ key: 'src', label: 'Src', kind: 'string' }, { key: 'alt', label: 'Alt', kind: 'string' }],
    defaults: { src: '', alt: '' }, events: ['OnClick'],
    icon: '<rect x="1.5" y="2.5" width="13" height="11" fill="none" stroke="currentColor"/><path d="M2 13l4-5 3 3 2-2 3 4z" fill="#3a7d3a"/><circle cx="11" cy="5.5" r="1.5" fill="#d9a400"/>',
  },
  FileChooser: {
    category: 'input',
    width: 280, height: 32,
    props: [
      { key: 'placeholder', label: 'Placeholder', kind: 'string' },
      { key: 'button', label: 'Button', kind: 'string' },
      { key: 'mode', label: 'Mode', kind: 'select', options: FILE_MODES },
      { key: 'filter', label: 'Filter', kind: 'lines' },
      { key: 'title', label: 'Dialog title', kind: 'string' },
    ],
    defaults: { placeholder: 'Drop a file here, or browse', button: 'Browse…', mode: 'open', filter: '', title: '' },
    events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<path d="M3.5 1.5h6l3 3v10h-9z" fill="none" stroke="currentColor"/><path d="M9.5 1.5v3h3" fill="none" stroke="currentColor"/><path d="M8 7v5M6 10l2 2 2-2" fill="none" stroke="currentColor"/>',
  },
  Loading: {
    category: 'display',
    width: 32, height: 32,
    props: [{ key: 'kind', label: 'Kind', kind: 'select', options: LOADING_KINDS }],
    defaults: { kind: 'spinner' }, events: [],
    icon: '<circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor" opacity=".3" stroke-width="1.6"/><path d="M8 2.5a5.5 5.5 0 0 1 5.5 5.5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/>',
  },
  // ---------- input (as in FlyonUI) ----------
  Switch: {
    category: 'input', width: 120, height: 24,
    props: [caption, { key: 'checked', label: 'Checked', kind: 'boolean' }],
    defaults: { checked: false }, captionFromName: true, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="1.5" y="4.5" width="13" height="7" rx="3.5" fill="none" stroke="currentColor"/><circle cx="11" cy="8" r="2"/>',
  },
  NumberEdit: {
    category: 'input', width: 130, height: 30,
    props: [
      { key: 'value', label: 'Value', kind: 'number' },
      { key: 'min', label: 'Min', kind: 'number' },
      { key: 'max', label: 'Max', kind: 'number' },
      { key: 'step', label: 'Step', kind: 'number' },
    ],
    defaults: { value: 0, min: 0, max: 100, step: 1 }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: frame + '<path d="M3.5 8h3M12.5 6.5v3M11 8h3" stroke="currentColor"/>',
  },
  DateEdit: {
    category: 'input', width: 160, height: 30,
    props: [
      { key: 'mode', label: 'Mode', kind: 'select', options: ['date', 'time', 'datetime-local', 'month', 'week'] },
      { key: 'value', label: 'Value', kind: 'string' },
    ],
    defaults: { mode: 'date', value: '' }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="2" y="3" width="12" height="11" rx="1.5" fill="none" stroke="currentColor"/><path d="M2 6.5h12M5 1.5v3M11 1.5v3" stroke="currentColor"/>',
  },
  DateRange: {
    category: 'input', width: 230, height: 30,
    props: [
      { key: 'from', label: 'From', kind: 'string' },
      { key: 'to', label: 'To', kind: 'string' },
      { key: 'placeholder', label: 'Placeholder', kind: 'string' },
      { key: 'weekStart', label: 'Week starts', kind: 'select', options: ['monday', 'sunday'] },
    ],
    defaults: { from: '', to: '', placeholder: 'Choose dates', weekStart: 'monday' }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="1.5" y="3" width="13" height="11" rx="1.5" fill="none" stroke="currentColor"/><path d="M1.5 6.5h13M4.5 1.5v3M11.5 1.5v3" stroke="currentColor"/><path d="M4 10h8" stroke="currentColor" stroke-width="2"/>',
  },
  Rating: {
    category: 'input', width: 130, height: 26,
    props: [{ key: 'value', label: 'Value', kind: 'number' }, { key: 'max', label: 'Max', kind: 'number' }],
    defaults: { value: 3, max: 5 }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<path d="M8 1.8l1.9 3.9 4.3.6-3.1 3 .7 4.3L8 11.6l-3.8 2 .7-4.3-3.1-3 4.3-.6z" fill="none" stroke="currentColor"/>',
  },
  PinInput: {
    category: 'input', width: 190, height: 40,
    props: [
      { key: 'length', label: 'Length', kind: 'number' },
      { key: 'text', label: 'Text', kind: 'string' },
      { key: 'password', label: 'Password', kind: 'boolean' },
    ],
    defaults: { length: 4, text: '', password: false }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="1" y="5" width="4" height="6" fill="none" stroke="currentColor"/><rect x="6" y="5" width="4" height="6" fill="none" stroke="currentColor"/><rect x="11" y="5" width="4" height="6" fill="none" stroke="currentColor"/>',
  },
  Tabs: {
    category: 'input', width: 280, height: 34,
    props: [{ key: 'items', label: 'Items', kind: 'lines' }, { key: 'itemIndex', label: 'ItemIndex', kind: 'number' }],
    defaults: { items: 'General\nAdvanced\nAbout', itemIndex: 0 }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<path d="M1.5 13.5V6h4V3.5h4V6h5v7.5z" fill="none" stroke="currentColor"/>',
  },
  Pagination: {
    category: 'input', width: 280, height: 32,
    props: [{ key: 'pages', label: 'Pages', kind: 'number' }, { key: 'page', label: 'Page', kind: 'number' }],
    defaults: { pages: 10, page: 1 }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<path d="M3 5L1 8l2 3M13 5l2 3-2 3" fill="none" stroke="currentColor"/><text x="8" y="10.5" text-anchor="middle" font-size="7" font-family="sans-serif">12</text>',
  },
  MenuButton: {
    category: 'input', width: 120, height: 32,
    props: [caption, { key: 'items', label: 'Items', kind: 'lines' }],
    defaults: { items: 'Open\nSave\nClose', itemIndex: -1 }, captionFromName: true, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="1.5" y="2.5" width="13" height="5" rx="1" fill="none" stroke="currentColor"/><path d="M3 10h8M3 12.5h6" stroke="currentColor"/><path d="M11.5 4.5l1 1 1-1" fill="none" stroke="currentColor"/>',
  },
  Link: {
    category: 'input', width: 100, height: 24,
    props: [caption, { key: 'url', label: 'Url', kind: 'string' }],
    defaults: { url: '' }, captionFromName: true, events: ['OnClick'],
    icon: '<path d="M7 9.5l2-2M6 6.5L4.5 8a2 2 0 0 0 2.8 2.8l1.2-1.2M10 9.5L11.5 8a2 2 0 0 0-2.8-2.8L7.5 6.4" fill="none" stroke="currentColor"/>',
  },
  // ---------- display (as in FlyonUI) ----------
  Badge: {
    category: 'display', width: 72, height: 24,
    props: [caption, { key: 'variant', label: 'Variant', kind: 'select', options: ['primary', 'secondary', 'success', 'warning', 'error', 'info', 'neutral'] },
      { key: 'look', label: 'Look', kind: 'select', options: ['solid', 'soft', 'outline'] }],
    defaults: { variant: 'primary', look: 'solid' }, captionFromName: true, events: [],
    icon: '<rect x="1.5" y="5" width="13" height="6" rx="3" fill="none" stroke="currentColor"/>',
  },
  Alert: {
    category: 'display', width: 320, height: 48,
    props: [{ key: 'caption', label: 'Caption', kind: 'lines' }, { key: 'variant', label: 'Variant', kind: 'select', options: ['info', 'success', 'warning', 'error'] },
      { key: 'closable', label: 'Closable', kind: 'boolean' }],
    defaults: { caption: 'Something you should know.', variant: 'info', closable: false }, events: ['OnClose'],
    icon: '<rect x="1.5" y="3.5" width="13" height="9" rx="1.5" fill="none" stroke="currentColor"/><path d="M5 6v2.5M5 10.5h.01M7.5 8h5" stroke="currentColor"/>',
  },
  Avatar: {
    category: 'display', width: 40, height: 40,
    props: [{ key: 'src', label: 'Src', kind: 'string' }, { key: 'text', label: 'Text', kind: 'string' },
      { key: 'shape', label: 'Shape', kind: 'select', options: ['circle', 'rounded', 'square'] }],
    defaults: { src: '', text: 'AB', shape: 'circle' }, events: ['OnClick'],
    icon: '<circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor"/><circle cx="8" cy="6.5" r="2"/><path d="M4.5 12.5a4 4 0 0 1 7 0" fill="none" stroke="currentColor"/>',
  },
  Kbd: {
    category: 'display', width: 120, height: 24,
    props: [caption], defaults: { caption: 'Ctrl+S' }, events: [],
    icon: '<rect x="2" y="3.5" width="12" height="9" rx="2" fill="none" stroke="currentColor"/><path d="M5 10h6" stroke="currentColor"/>',
  },
  Divider: {
    category: 'display', width: 240, height: 18,
    props: [caption, { key: 'orientation', label: 'Orientation', kind: 'select', options: ['horizontal', 'vertical'] }],
    defaults: { caption: '', orientation: 'horizontal' }, events: [],
    icon: '<path d="M1.5 8h4.5M10 8h4.5" stroke="currentColor"/><text x="8" y="10" text-anchor="middle" font-size="5" font-family="sans-serif">or</text>',
  },
  Stat: {
    category: 'display', width: 170, height: 84,
    props: [{ ...caption, label: 'Title' }, { key: 'text', label: 'Value', kind: 'string' }, { key: 'description', label: 'Description', kind: 'string' }],
    defaults: { caption: 'Downloads', text: '31K', description: '+12% this month' }, events: [],
    icon: '<text x="2" y="7" font-size="4.5" font-family="sans-serif">Total</text><text x="2" y="14" font-size="7.5" font-weight="bold" font-family="sans-serif">31K</text>',
  },
  Status: {
    category: 'display', width: 100, height: 22,
    props: [caption, { key: 'variant', label: 'Variant', kind: 'select', options: ['success', 'warning', 'error', 'info', 'neutral'] },
      { key: 'pulse', label: 'Pulse', kind: 'boolean' }],
    defaults: { caption: 'Online', variant: 'success', pulse: false }, events: [],
    icon: '<circle cx="4" cy="8" r="2.5"/><path d="M8.5 8h6" stroke="currentColor"/>',
  },
  Skeleton: {
    category: 'display', width: 180, height: 60,
    props: [{ key: 'shape', label: 'Shape', kind: 'select', options: ['box', 'circle', 'lines'] }],
    defaults: { shape: 'lines' }, events: [],
    icon: '<rect x="1.5" y="3" width="13" height="2.5" rx="1" opacity=".5"/><rect x="1.5" y="7" width="13" height="2.5" rx="1" opacity=".5"/><rect x="1.5" y="11" width="8" height="2.5" rx="1" opacity=".5"/>',
  },
  RadialProgress: {
    category: 'display', width: 56, height: 56,
    props: [{ key: 'value', label: 'Value', kind: 'number' }, { key: 'max', label: 'Max', kind: 'number' }, { key: 'showText', label: 'Show text', kind: 'boolean' }],
    defaults: { value: 70, max: 100, showText: true }, events: [],
    icon: '<circle cx="8" cy="8" r="5.5" fill="none" stroke="currentColor" opacity=".3" stroke-width="2"/><path d="M8 2.5a5.5 5.5 0 1 1-5.5 5.5" fill="none" stroke="currentColor" stroke-width="2"/>',
  },
  Steps: {
    category: 'display', width: 340, height: 58,
    props: [{ key: 'items', label: 'Items', kind: 'lines' }, { key: 'current', label: 'Current', kind: 'number' }, { key: 'vertical', label: 'Vertical', kind: 'boolean' }],
    defaults: { items: 'Account\nDetails\nConfirm', current: 1, vertical: false }, events: [],
    icon: '<circle cx="3" cy="8" r="2"/><circle cx="8" cy="8" r="2"/><circle cx="13" cy="8" r="2" fill="none" stroke="currentColor"/><path d="M5 8h1M10 8h1" stroke="currentColor"/>',
  },
  IconButton: {
    category: 'input', width: 32, height: 32,
    props: [
      { key: 'icon', label: 'Icon', kind: 'select', options: ICON_NAMES },
      caption,
      { key: 'look', label: 'Look', kind: 'select', options: ['ghost', 'outline', 'solid'] },
      { key: 'toggle', label: 'Toggle', kind: 'boolean' },
      { key: 'checked', label: 'Checked', kind: 'boolean' },
    ],
    defaults: { icon: 'save', caption: '', look: 'ghost', toggle: false, checked: false }, events: ['OnClick'], autoEvent: 'OnClick',
    icon: '<rect x="1.5" y="1.5" width="13" height="13" rx="3" fill="none" stroke="currentColor"/><path d="M8 4.5l1 2.2 2.4.3-1.8 1.6.5 2.4L8 9.8 5.9 11l.5-2.4-1.8-1.6 2.4-.3z"/>',
  },
  Autocomplete: {
    category: 'input', width: 220, height: 30,
    props: [
      { key: 'items', label: 'Items', kind: 'lines' },
      { key: 'text', label: 'Text', kind: 'string' },
      { key: 'placeholder', label: 'Placeholder', kind: 'string' },
      { key: 'maxShown', label: 'Max shown', kind: 'number' },
    ],
    defaults: { items: 'Amsterdam\nAntwerp\nAthens\nBerlin\nBrussels\nCopenhagen\nLisbon\nLondon\nMadrid\nParis\nRome\nVienna', text: '', placeholder: 'Search…', maxShown: 8 },
    events: ['OnChange', 'OnType'], autoEvent: 'OnChange',
    icon: '<rect x="1.5" y="4" width="13" height="8" rx="1.5" fill="none" stroke="currentColor"/><circle cx="10.5" cy="7.6" r="1.6" fill="none" stroke="currentColor"/><path d="M11.7 8.8l1.3 1.3M3.5 8h4" stroke="currentColor"/>',
  },
  ChipSet: {
    category: 'input', width: 260, height: 36,
    props: [
      { key: 'items', label: 'Items', kind: 'lines' },
      { key: 'placeholder', label: 'Placeholder', kind: 'string' },
      { key: 'editable', label: 'Editable', kind: 'boolean' },
      { key: 'variant', label: 'Variant', kind: 'select', options: ['primary', 'secondary', 'success', 'warning', 'error', 'info', 'neutral'] },
    ],
    defaults: { items: 'design\ncgr\ndesktop', placeholder: 'Add…', editable: true, variant: 'primary' }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="1" y="5.5" width="6.5" height="5" rx="2.5" fill="none" stroke="currentColor"/><rect x="8.5" y="5.5" width="6.5" height="5" rx="2.5" fill="none" stroke="currentColor"/>',
  },
  ColorPicker: {
    category: 'input', width: 130, height: 30,
    props: [{ key: 'value', label: 'Value', kind: 'string' }],
    defaults: { value: '#2563eb' }, events: ['OnChange'], autoEvent: 'OnChange',
    icon: '<rect x="1.5" y="4" width="13" height="8" rx="1.5" fill="none" stroke="currentColor"/><rect x="3" y="5.5" width="5" height="5" rx="1"/>',
  },
  HtmlView: {
    category: 'display', width: 300, height: 160,
    props: [{ key: 'html', label: 'HTML', kind: 'lines' }],
    defaults: { html: '<h2>Welcome</h2>\n<p>Text from the program, with <b>bold</b>, <i>italic</i> and <a href="https://example.com">links</a>.</p>\n<ul><li>one</li><li>two</li></ul>' },
    events: [],
    icon: '<path d="M5 4.5L1.5 8 5 11.5M11 4.5L14.5 8 11 11.5M9.2 3.5l-2.4 9" fill="none" stroke="currentColor"/>',
  },
  TreeView: {
    category: 'input', width: 220, height: 220,
    props: [
      { key: 'items', label: 'Items', kind: 'lines' },
      { key: 'itemIndex', label: 'ItemIndex', kind: 'number' },
      { key: 'expanded', label: 'Expanded', kind: 'boolean' },
      { key: 'checkboxes', label: 'Checkboxes', kind: 'boolean' },
      { key: 'ticked', label: 'Ticked', kind: 'lines' },
      { key: 'icons', label: 'Icons', kind: 'boolean' },
    ],
    defaults: {
      items: 'Documents\n  Reports\n    2025.pdf\n    2026.pdf\n  Letters\nPictures\n  Holiday\nMusic',
      itemIndex: -1, expanded: true, checkboxes: false, ticked: '', icons: true,
    },
    events: ['OnChange', 'OnCheck'], autoEvent: 'OnChange',
    icon: '<path d="M3 2.5v9.5h3M3 7h3" fill="none" stroke="currentColor"/><rect x="1.5" y="1" width="3" height="3" rx=".5" fill="currentColor"/><rect x="6.5" y="5.5" width="8" height="3" rx=".5" fill="none" stroke="currentColor"/><rect x="6.5" y="10.5" width="8" height="3" rx=".5" fill="none" stroke="currentColor"/>',
  },
  Chart: {
    category: 'display', width: 380, height: 230,
    props: [
      { key: 'kind', label: 'Kind', kind: 'select', options: ['line', 'bar', 'stackedBar', 'pie', 'donut', 'rose', 'radar', 'scatter', 'timeSeries', 'heatMap', 'sankey'] },
      { key: 'labels', label: 'Labels', kind: 'lines' },
      { key: 'series', label: 'Series', kind: 'lines' },
      { key: 'legend', label: 'Legend', kind: 'boolean' },
      { key: 'smooth', label: 'Smooth', kind: 'boolean' },
    ],
    defaults: { kind: 'line', ...CHART_SAMPLES.line, legend: true, smooth: false },
    events: ['OnSelect'],
    icon: '<path d="M2 13.5h12.5M2 2v11.5" fill="none" stroke="currentColor"/><path d="M3.5 11l3-4 2.5 2 4-5" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/>',
  },
  DataGrid: {
    category: 'display', width: 440, height: 190,
    props: [
      { key: 'columns', label: 'Columns', kind: 'lines' },
      { key: 'rows', label: 'Rows', kind: 'lines' },
      { key: 'itemIndex', label: 'ItemIndex', kind: 'number' },
      { key: 'editable', label: 'Editable', kind: 'boolean' },
      { key: 'sortable', label: 'Sortable', kind: 'boolean' },
      { key: 'filterable', label: 'Filterable', kind: 'boolean' },
      { key: 'striped', label: 'Striped', kind: 'boolean' },
    ],
    defaults: {
      columns: 'Name\nRole\nAge | number\nActive | check',
      rows: 'Ada | Admin | 36 | true\nLinus | Editor | 28 | false\nGrace | Admin | 45 | true',
      itemIndex: -1, editable: true, sortable: true, filterable: true, striped: true,
    },
    events: ['OnChange', 'OnEdit'], autoEvent: 'OnEdit',
    icon: '<rect x="1.5" y="2.5" width="13" height="11" fill="none" stroke="currentColor"/><path d="M1.5 6h13M5.5 6v7.5M10 6v7.5" stroke="currentColor"/><path d="M3 4.3l1 -1 1 1M11 3.3l1 1 1-1" fill="none" stroke="currentColor" stroke-width=".9"/>',
  },
  Table: {
    category: 'display', width: 340, height: 150,
    props: [
      { key: 'columns', label: 'Columns', kind: 'lines' },
      { key: 'rows', label: 'Rows', kind: 'lines' },
      { key: 'itemIndex', label: 'ItemIndex', kind: 'number' },
      { key: 'striped', label: 'Striped', kind: 'boolean' },
    ],
    defaults: { columns: 'Name\nRole', rows: 'Ada | Admin\nLinus | Editor', itemIndex: -1, striped: true }, events: ['OnChange'],
    icon: '<rect x="1.5" y="2.5" width="13" height="11" fill="none" stroke="currentColor"/><path d="M1.5 6h13M1.5 9.5h13M7 2.5v11" stroke="currentColor"/>',
  },

  Splitter: {
    category: 'layout',
    // Its size comes from the FlexBox it is in (layout.ts, placement): as long as the FlexBox across, and Thickness along.
    width: 6, height: 6,
    props: [
      { key: 'thickness', label: 'Thickness', kind: 'number' },
      { key: 'min', label: 'Min size', kind: 'number' },
    ],
    defaults: { thickness: 6, min: 40 }, events: [],
    icon: '<rect x="1.5" y="2.5" width="5" height="11" fill="none" stroke="currentColor"/><rect x="9.5" y="2.5" width="5" height="11" fill="none" stroke="currentColor"/><path d="M8 2v12" stroke="currentColor" stroke-width="1.6"/><path d="M6.5 8h3" stroke="currentColor"/>',
  },
  Indicator: {
    // As large as the control in it, so its badge sits on that control.
    width: 'auto', height: 'auto',
    props: [
      { key: 'text', label: 'Badge', kind: 'string' },
      { key: 'badge', label: 'Show badge', kind: 'boolean' },
      { key: 'position', label: 'Position', kind: 'select', options: INDICATOR_PLACES },
      { key: 'badgeColor', label: 'Badge color', kind: 'color' },
      { key: 'badgeTextColor', label: 'Badge text', kind: 'color' },
    ],
    defaults: { text: '1', badge: true, position: 'top-end', badgeColor: 'status.error', badgeTextColor: 'status.onError' },
    events: [], container: 'flex',
    icon: '<rect x="1.5" y="5.5" width="10" height="8" rx="1.5" fill="none" stroke="currentColor"/><circle cx="12" cy="5" r="3"/>',
  },
  Dialog: {
    // The size of its content, below its title bar. A Dialog is not placed: it is shown over the GUI.
    width: 360, height: 180,
    props: [caption, { key: 'closable', label: 'Closable', kind: 'boolean' }],
    defaults: { closable: true }, captionFromName: true, events: ['OnClose'], autoEvent: 'OnClose', container: 'free',
    icon: '<rect x="1.5" y="2.5" width="13" height="11" rx="1.5" fill="none" stroke="currentColor"/><path d="M1.5 5.5h13" stroke="currentColor"/><path d="M10.5 9.5h2.5" stroke="currentColor" stroke-width="1.6"/>',
  },
  Window: {
    // A window of its own next to that of the GUI (not modal), designed on a page of its own: g.Window1.show() opens it.
    width: 400, height: 300,
    props: [caption, { key: 'fixedSize', label: 'Fixed size', kind: 'boolean' }],
    defaults: { fixedSize: false }, captionFromName: true, events: ['OnClose'], container: 'free',
    icon: '<rect x="0.5" y="4.5" width="10" height="9" rx="1" fill="none" stroke="currentColor"/><path d="M0.5 7h10" stroke="currentColor"/><path d="M4.5 4.5V2.5h11v9h-5" fill="none" stroke="currentColor"/><path d="M4.5 4.5h11" stroke="currentColor"/>',
  },
  Card: {
    // A header with avatar, title and subtitle; the items go below it.
    width: 280, height: 180,
    props: [{ ...caption, label: 'Title' }, { key: 'subtitle', label: 'Subtitle', kind: 'string' }, { key: 'avatar', label: 'Avatar', kind: 'string' }],
    defaults: { subtitle: '', avatar: '' }, captionFromName: true, events: [], container: 'free',
    icon: '<rect x="1.5" y="2.5" width="13" height="11" rx="2" fill="none" stroke="currentColor"/><circle cx="4.5" cy="5.5" r="1.3"/><path d="M7 5h5M7 7h3.5M4 10.5h8" stroke="currentColor"/>',
  },
  Accordion: {
    // Collapses under each other; opening one closes the others (unless Multiple).
    width: 300, height: 'auto',
    props: [{ key: 'multiple', label: 'Multiple open', kind: 'boolean' }],
    defaults: { multiple: false, direction: 'column', wrap: 'nowrap', justify: 'start', align: 'stretch', gap: 0, padding: 0 }, events: [], container: 'flex',
    icon: '<rect x="1.5" y="1.5" width="13" height="3.5" rx="1" fill="none" stroke="currentColor"/><rect x="1.5" y="6.2" width="13" height="5" rx="1" fill="none" stroke="currentColor"/><rect x="1.5" y="12.4" width="13" height="2.2" rx="1" fill="none" stroke="currentColor"/>',
  },
  Toolbar: {
    // A bar of IconButtons (and Dividers), placed in a row.
    left: 0, top: 0, width: '100%', height: 40,
    props: [{ key: 'justify', label: 'Justify content', kind: 'select', options: FLEX.justify }, { ...gap, label: 'Gap' }],
    defaults: { direction: 'row', wrap: 'nowrap', justify: 'start', align: 'center', gap: 2, padding: 4 }, events: [], container: 'flex',
    icon: '<rect x="1.5" y="4" width="13" height="8" rx="1" fill="none" stroke="currentColor"/><rect x="3" y="6" width="3" height="4" rx=".5"/><rect x="7" y="6" width="3" height="4" rx=".5"/><path d="M11.5 6v4" stroke="currentColor"/>',
  },
  Drawer: {
    // A side panel over the GUI, as high as the window; like a Dialog, designed on a page of its own.
    width: 280, height: 360,
    props: [caption, { key: 'side', label: 'Side', kind: 'select', options: ['left', 'right'] }, { key: 'closable', label: 'Closable', kind: 'boolean' }],
    defaults: { side: 'left', closable: true }, captionFromName: true, events: ['OnClose'], container: 'free',
    icon: '<rect x="1.5" y="2.5" width="13" height="11" rx="1.5" fill="none" stroke="currentColor"/><rect x="1.5" y="2.5" width="5" height="11" rx="1"/>',
  },
  Collapse: {
    // A header that opens and closes it, as an accordion item; closed only the header shows.
    width: 260, height: 140,
    props: [caption, { key: 'open', label: 'Open', kind: 'boolean' }],
    defaults: { open: true }, captionFromName: true, events: ['OnChange'], container: 'free',
    icon: '<rect x="1.5" y="2.5" width="13" height="11" rx="1.5" fill="none" stroke="currentColor"/><path d="M1.5 6h13" stroke="currentColor"/><path d="M11 3.8l1 1 1-1" fill="none" stroke="currentColor"/>',
  },
  Pages: {
    // A tab per Page, and the page of the chosen tab below them; it switches pages without code.
    width: 340, height: 220,
    props: [{ key: 'itemIndex', label: 'Page', kind: 'number' }, framedProp],
    defaults: { itemIndex: 0, framed: true }, events: ['OnChange'], container: 'pages',
    icon: '<path d="M1.5 14.5V4.5h4V2h4v2.5h5v10z" fill="none" stroke="currentColor"/><path d="M1.5 6.5h13" stroke="currentColor"/>',
  },
  Page: {
    // A page of a Pages container: it fills the room below the tabs; its Caption is the text of its tab.
    width: '100%', height: '100%',
    props: [caption], defaults: {}, captionFromName: true, events: [], container: 'free',
    icon: '<path d="M3.5 1.5h6l3 3v10h-9z" fill="none" stroke="currentColor"/><path d="M5.5 8h5M5.5 10.5h5" stroke="currentColor"/>',
  },
  Panel: {
    width: 200, height: 120, props: [framedProp], defaults: { framed: true }, events: [], container: 'free',
    icon: '<rect x="1.5" y="2.5" width="13" height="11" rx="1.5" fill="none" stroke="currentColor"/>',
  },
  FlexBox: {
    // A FlexBox fills its parent unless you size it.
    left: 0, top: 0, width: '100%', height: '100%',
    // The CSS flexbox container properties (flex-direction, flex-wrap, ...).
    props: [
      { key: 'direction', label: 'Direction', kind: 'select', options: FLEX.direction },
      { key: 'wrap', label: 'Wrap', kind: 'select', options: FLEX.wrap },
      { key: 'justify', label: 'Justify content', kind: 'select', options: FLEX.justify },
      { key: 'align', label: 'Align items', kind: 'select', options: FLEX.align },
      { key: 'alignContent', label: 'Align content', kind: 'select', options: FLEX.content },
      { ...gap, label: 'Gap' },
      framedProp,
    ],
    defaults: { direction: 'row', wrap: 'nowrap', justify: 'start', align: 'center', gap: 8, padding: 8, framed: false },
    events: [], container: 'flex',
    icon: '<rect x="1.5" y="3.5" width="13" height="9" rx="1.5" fill="none" stroke="currentColor"/><rect x="3.5" y="5.5" width="2" height="5"/><rect x="7" y="5.5" width="2" height="5"/><rect x="10.5" y="5.5" width="2" height="5"/>',
  },
  GridBox: {
    width: 240, height: 120,
    props: [{ key: 'columns', label: 'Columns', kind: 'number' }, gap, framedProp],
    defaults: { columns: 2, gap: 8, padding: 8, framed: false }, events: [], container: 'grid',
    icon: '<rect x="1.5" y="1.5" width="13" height="13" rx="1.5" fill="none" stroke="currentColor"/><path d="M8 1.5v13M1.5 8h13" stroke="currentColor"/>',
  },
};

/**
 * The sections of the components panel, each sorted by name (the manual has the same order): containers (and the
 * Splitter), input widgets and display widgets. Every type is in one of them (checked below).
 */
const sorted = (names: WidgetType[]) => [...names].sort((a, b) => a.localeCompare(b));
export const CONTAINER_NAMES = sorted(['Panel', 'GroupBox', 'FlexBox', 'GridBox', 'Collapse', 'Indicator', 'Dialog', 'Splitter', 'Pages', 'Page',
  'Card', 'Accordion', 'Toolbar', 'Drawer', 'Window']);
export const INPUT_NAMES = sorted(['Button', 'Edit', 'Memo', 'NumberEdit', 'DateEdit', 'DateRange', 'PinInput', 'CheckBox', 'Switch', 'RadioButton',
  'ComboBox', 'ListBox', 'TreeView', 'IconButton', 'Autocomplete', 'ChipSet', 'ColorPicker', 'Slider', 'Rating', 'Tabs', 'Pagination', 'MenuButton', 'Link', 'FileChooser']);
export const DISPLAY_NAMES = sorted(['Label', 'Image', 'Avatar', 'Badge', 'Status', 'Kbd', 'Divider', 'Alert', 'Stat', 'ProgressBar',
  'RadialProgress', 'Loading', 'Skeleton', 'Steps', 'Table', 'DataGrid', 'Chart', 'HtmlView']);
{
  const listed = new Set<string>([...CONTAINER_NAMES, ...INPUT_NAMES, ...DISPLAY_NAMES]);
  const missing = Object.keys(TYPES).filter((t) => !listed.has(t));
  if (missing.length || listed.size !== Object.keys(TYPES).length) console.error('widgets.ts: not in a section of the components panel:', missing);
}
/** The widgets drawn by codegen/widgets.js. */
export const SCRIPTED = new Set<string>(Object.keys(WIDGETS));

/** Where a tooltip (Hint) shows; top when not set (HINT_PLACES in codegen/generate.cgr). */
export const HINT_PLACES = ['bottom', 'left', 'right'];

/** The Print property: whether an item is on paper, or only there. */
export const PRINT_MODES = ['never', 'only when printing'];

/** What each item is for, in a few words: the tooltip in the components panel. */
export const ROLES: Record<WidgetType, string> = {
  Accordion: 'Collapses under each other, one open at a time: for FAQs and settings in sections',
  Alert: 'A message box: information, success, warning or error',
  Autocomplete: 'A field that suggests items as the user types',
  Avatar: 'A round picture or initials of a person',
  Badge: 'A small coloured label, such as New or a count',
  Button: 'A button that runs a handler when it is clicked',
  Card: 'A box for one subject, with a title, subtitle and avatar: for dashboards and overviews',
  Chart: 'A chart of numbers: line, bar, pie, radar, Sankey and more',
  CheckBox: 'A box to tick on or off, with a caption',
  ChipSet: 'Tags the user can add and remove',
  Collapse: 'A section with a header that opens and closes it',
  ColorPicker: 'Lets the user choose a colour',
  ComboBox: 'A drop-down list to choose one entry from',
  DataGrid: 'A table the user can sort, filter and edit',
  DateEdit: 'A field for a date or a time, with a picker',
  DateRange: 'A field for a range of days, chosen in a calendar',
  Dialog: 'A modal window over the app, for a question or a form; designed on a page of its own',
  Divider: 'A line between parts, with an optional caption',
  Drawer: 'A side panel that slides in over the app, for a menu or settings',
  Window: 'A window of its own next to that of the app (not modal), for a tool or a second view; designed on a page of its own',
  Edit: 'A field for one line of text, or a password',
  FileChooser: 'Chooses files with the file dialog, or by dropping them on it',
  FlexBox: 'Places its items in a row or a column, and lets them grow and wrap',
  GridBox: 'Places its items in a grid of equal columns',
  GroupBox: 'A frame with a caption around related items',
  HtmlView: 'Formatted text from the program: headings, lists, links',
  IconButton: 'A button with an icon, for toolbars; it can stay pressed',
  Image: 'Shows a picture',
  Indicator: 'Puts a badge (a count or a dot) on the corner of the item in it',
  Kbd: 'Shows a key or shortcut, such as Ctrl+S',
  Label: 'Text that the user cannot change',
  Link: 'Text that opens a web address, or runs a handler',
  ListBox: 'A list that shows several entries, to choose one',
  Loading: 'An animation while the program is busy',
  Memo: 'A field for several lines of text',
  MenuButton: 'A button with a drop-down menu of choices',
  NumberEdit: 'A field for a number, with − and + buttons',
  Page: 'One page of a Pages container, with its tab',
  Pages: 'Tabs with a page each; a click on a tab shows its page',
  Pagination: 'Page numbers to move through a long list',
  Panel: 'A plain box that holds items, with an optional frame',
  PinInput: 'Boxes for a short code, one character each',
  ProgressBar: 'A bar that shows how far a task is',
  RadialProgress: 'A ring that shows a percentage',
  RadioButton: 'One choice of a group: ticking it clears the others',
  Rating: 'Stars to give a score',
  Skeleton: 'A grey placeholder while content is loading',
  Slider: 'A handle the user drags to choose a number',
  Splitter: 'A bar between two items of a FlexBox that the user drags to resize them',
  Stat: 'A large number with a title and a note, for dashboards',
  Status: 'A coloured dot with a caption: online, busy, offline',
  Steps: 'The steps of a process, with the current one marked',
  Switch: 'An on/off switch, with a caption',
  Table: 'Rows of text under column headers; a row can be selected',
  Tabs: 'A row of tabs to choose one from',
  Toolbar: 'A bar of buttons at the top of a window or panel',
  TreeView: 'A tree of items that open and close, as folders and files',
};

/** Properties every control has, shown after the type-specific ones. */
export const COMMON_PROPS: PropDef[] = [
  { key: 'enabled', label: 'Enabled', kind: 'boolean' },
  { key: 'visible', label: 'Visible', kind: 'boolean' },
  { key: 'hint', label: 'Hint', kind: 'string' },
  { key: 'hintPlace', label: 'Hint place', kind: 'select', options: HINT_PLACES, empty: 'top' },
  /** On paper (window.print, w.print()): codegen printCSS turns it into @media rules. */
  { key: 'print', label: 'Print', kind: 'select', options: PRINT_MODES, empty: 'always' },
];

/**
 * The input checks of the item types that have them, in the Check group of the inspector: Required, and for Edit
 * and Memo Min length, Max length and (Edit) Pattern; Message replaces the message shown when one is not right.
 * Same as CHECKS in codegen/generate.cgr; checkProblem in codegen/widgets.js checks them.
 */
const REQUIRED: PropDef = { key: 'required', label: 'Required', kind: 'boolean' };
const MIN_LENGTH: PropDef = { key: 'minLength', label: 'Min length', kind: 'number' };
const MAX_LENGTH: PropDef = { key: 'maxLength', label: 'Max length', kind: 'number' };
const PATTERN: PropDef = { key: 'pattern', label: 'Pattern', kind: 'string' };
const CHECK_MESSAGE: PropDef = { key: 'checkMessage', label: 'Message', kind: 'string' };
export const CHECK_PROPS: Partial<Record<WidgetType, PropDef[]>> = {
  Edit: [REQUIRED, MIN_LENGTH, MAX_LENGTH, PATTERN, CHECK_MESSAGE],
  Memo: [REQUIRED, MIN_LENGTH, MAX_LENGTH, CHECK_MESSAGE],
  ...Object.fromEntries(
    (['ListBox', 'CheckBox', 'Switch', 'DateEdit', 'DateRange', 'PinInput', 'Autocomplete', 'FileChooser'] as WidgetType[]).map((t) => [t, [REQUIRED, CHECK_MESSAGE]]),
  ),
};

/** The checks of w as the attributes of its markup (checkAttrs in codegen/generate.cgr), for the preview. */
export function checkAttrs(w: { type: WidgetType; props: Record<string, PropValue> }): Record<string, string> {
  const checks = CHECK_PROPS[w.type];
  if (!checks) return {};
  const has = (key: string) => checks.some((c) => c.key === key);
  const n = (key: string) => Math.round(Number(w.props[key] ?? 0)) || 0;
  const out: Record<string, string> = {};
  if (w.props.required === true) out['data-required'] = '';
  if (has('minLength') && n('minLength') > 0) out['data-min-length'] = String(n('minLength'));
  if (has('maxLength') && n('maxLength') > 0) out['data-max-length'] = out.maxlength = String(n('maxLength'));
  if (has('pattern') && w.props.pattern) out['data-pattern'] = String(w.props.pattern);
  if (Object.keys(out).length && w.props.checkMessage) out['data-check-message'] = String(w.props.checkMessage);
  return out;
}

/** The handler an event gets by default: Button1 + OnClick = Button1Click. */
export const defaultHandler = (name: string, event: string) => name.charAt(0).toUpperCase() + name.slice(1) + event.slice(2);

/**
 * Names an item cannot have, because items become fields of the cgr type GUI
 * (gui/gui.cgr): the keywords of cgr, the names it reserves, attach (a method
 * of GUI) and app (its field with your App). Same as KEYWORDS in
 * codegen/generate.cgr.
 */
const RESERVED = new Set(
  ('func var type struct return switch case default true false if else for break continue range run select worker ' +
    'defer import private const int byte uint float bool char string chan link yield panic make print println ' +
    'Option Result map Some None Ok Err _ attach app toast toastFor setTheme getTheme getThemeSetting getPalette getHighContrast validate clearChecks setLanguage').split(' '),
);
/**
 * The colours a new item gets, as palette names, so it follows the theme
 * (Colors tab). color is the text colour (Style), background the fill
 * (Style), borderColor the colour of the border it has of itself (Border).
 */
const TEXT = { color: 'text.primary' };
const FIELD = { color: 'text.primary', background: 'surface.default', borderColor: 'border.default' };
export const THEME_COLORS: Record<WidgetType, Record<string, string>> = {
  Label: TEXT,
  Button: FIELD,
  Edit: FIELD,
  Memo: FIELD,
  ComboBox: FIELD,
  ListBox: FIELD,
  TreeView: FIELD,
  CheckBox: TEXT,
  RadioButton: TEXT,
  GroupBox: { ...TEXT, borderColor: 'border.default' },
  Panel: { ...TEXT, borderColor: 'border.default' },
  FlexBox: TEXT,
  GridBox: TEXT,
  // These take their colour from brand.primary through the theme.
  ProgressBar: {},
  Slider: {},
  Image: {},
  Splitter: { background: 'border.default' },
  Loading: { color: 'brand.primary' },
  FileChooser: FIELD,
  Switch: TEXT,
  NumberEdit: FIELD,
  DateEdit: FIELD,
  DateRange: FIELD,
  Rating: { color: 'status.warning' },
  PinInput: TEXT,
  Tabs: TEXT,
  Pagination: TEXT,
  MenuButton: TEXT,
  Link: { color: 'brand.primary' },
  Badge: {},
  Alert: {},
  Avatar: {},
  Kbd: TEXT,
  Divider: { color: 'text.muted' },
  Stat: TEXT,
  Status: TEXT,
  Skeleton: {},
  RadialProgress: { color: 'brand.primary' },
  Steps: TEXT,
  Table: TEXT,
  DataGrid: TEXT,
  Chart: TEXT,
  Collapse: { ...TEXT, borderColor: 'border.default' },
  Pages: { ...TEXT, borderColor: 'border.default' },
  Page: {},
  Indicator: {},
  Dialog: { color: 'text.primary', background: 'surface.default' },
  Drawer: { color: 'text.primary', background: 'surface.default' },
  Window: { color: 'text.primary', background: 'background.primary' },
  Card: { ...TEXT, borderColor: 'border.default' },
  Accordion: TEXT,
  Toolbar: { ...TEXT, background: 'surface.default' },
  IconButton: TEXT,
  Autocomplete: FIELD,
  ChipSet: FIELD,
  ColorPicker: FIELD,
  HtmlView: TEXT,
};

/** Names starting with this (in any case) are for the generated code: wgd_state, ... */
export const RESERVED_PREFIX = 'wgd_';
export const reservedPrefix = (name: string) => name.toLowerCase().startsWith(RESERVED_PREFIX);
export const reservedName = (name: string) => RESERVED.has(name) || reservedPrefix(name);

export const IDENT = /^[A-Za-z_][A-Za-z0-9_]*$/;
/** Handler names become methods of GUI in gui/handlers.cgr; the capital keeps them apart from the generated lowercase ones. */
export const EXPORTED = /^[A-Z][A-Za-z0-9_]*$/;
