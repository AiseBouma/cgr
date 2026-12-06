// The designer's state and every operation that changes the GUI.
// Components read `ed` and call these functions; they never edit the
// document without going through checkpoint(), so undo always works.
import type { GuiDoc, Len, MenuEntry, Widget, WidgetType } from './types';
import { cssColor, cssLength, layoutOf } from './layout';
import { newTheme, readTheme } from './theme';
import { defaultFonts, readFonts, validFamily } from './fonts';
import { EXPORTED, IDENT, RESERVED_PREFIX, THEME_COLORS, TYPES, defaultHandler, reservedName, reservedPrefix } from './widgets';

function blankDoc(): GuiDoc {
  return {
    version: 1,
    // The theme's background, by name: it follows the theme.
    gui: { caption: 'My app', width: 480, height: 320, color: 'background.primary' },
    // A new GUI follows the theme of the system (light, dark, high contrast).
    theme: newTheme(),
    fonts: defaultFonts(),
    widgets: [],
    menu: [],
  };
}

/**
 * What the design surface offers the components panel while a component is
 * dragged from it. Canvas.svelte fills it in.
 */
export const surface = {
  /** The container under the point ('' is the GUI), or null outside the GUI. */
  containerAt: (_x: number, _y: number): string | null => null,
  /** Screen rectangle of a container ('' is the GUI). */
  boxOf: (_id: string): DOMRect | null => null,
  /** Places a new item where it was dropped. Returns false outside the GUI. */
  drop: (_type: WidgetType, _x: number, _y: number): boolean => false,
};

const COMPACT_KEY = 'cgr-designer-compact-palette';
function readCompact(): boolean {
  try {
    return localStorage.getItem(COMPACT_KEY) === '1';
  } catch {
    return false;
  }
}

const SNAP_KEY = 'cgr-designer-snap';
function readSnap(): boolean {
  try {
    return localStorage.getItem(SNAP_KEY) !== '0';
  } catch {
    return true;
  }
}

/** Switches snapping while dragging on or off. */
export function setSnap(on: boolean) {
  ed.snap = on;
  try {
    localStorage.setItem(SNAP_KEY, on ? '1' : '0');
  } catch {
    // (no storage: the choice lasts until the designer closes)
  }
}

export const ed = $state({
  doc: blankDoc(),
  selection: [] as string[],
  /** Control type armed in the palette; the next click on the GUI places it. */
  tool: null as WidgetType | null,
  /** Container a drag would drop into ('' is the GUI), null when none. */
  dropTarget: null as string | null,
  filePath: '',
  dirty: false,
  preview: false,
  /** The page the canvas shows: '' for the GUI, or the id of a Dialog. */
  page: '',
  showPalette: true,
  /** The components panel with only the icons, three to a row (the < button); remembered between runs. */
  compactPalette: readCompact(),
  showInspector: true,
  /** Items snap to the edges and centres of the items around them while dragged (Alt held: not); remembered between runs. */
  snap: readSnap(),
  status: 'Ready',
  canUndo: false,
  canRedo: false,
});

/** Shows the components panel narrow, with only icons (true), or with the names (false). */
export function setCompactPalette(on: boolean) {
  ed.compactPalette = on;
  try {
    localStorage.setItem(COMPACT_KEY, on ? '1' : '0');
  } catch {
    // (no storage: the choice lasts until the designer closes)
  }
}

const undoStack: string[] = [];
const redoStack: string[] = [];
let clipboard: Widget[] = [];
/** Controls a paste must not land inside: the copied ones and the last pasted. */
let pasteExclude = new Set<string>();
let nextId = 1;

const newId = () => `w${Date.now().toString(36)}${nextId++}`;
const serialise = () => JSON.stringify(ed.doc);

function syncHistory() {
  ed.canUndo = undoStack.length > 0;
  ed.canRedo = redoStack.length > 0;
}

/** Edits with the same key in a row (typing in one field) are one undo step. */
let coalesceKey = '';

/** Ends the run of edits that share one undo step, see checkpoint. */
export function endCoalesce() {
  coalesceKey = '';
}

/**
 * Call before changing the document. Records the state to return to on
 * undo. Calls with the same `key` in a row record only the first.
 */
export function checkpoint(key = '') {
  if (key && key === coalesceKey) {
    ed.dirty = true;
    return;
  }
  coalesceKey = key;
  undoStack.push(serialise());
  if (undoStack.length > 200) undoStack.shift();
  redoStack.length = 0;
  ed.dirty = true;
  syncHistory();
}

function restore(snapshot: string) {
  coalesceKey = '';
  ed.doc = JSON.parse(snapshot);
  ed.selection = ed.selection.filter((id) => ed.doc.widgets.some((w) => w.id === id));
  ed.dirty = true;
  syncHistory();
}

export function undo() {
  const s = undoStack.pop();
  if (s === undefined) return;
  redoStack.push(serialise());
  restore(s);
}

export function redo() {
  const s = redoStack.pop();
  if (s === undefined) return;
  undoStack.push(serialise());
  restore(s);
}

// ---- The control tree ----
// Controls are one flat list; `parent` links a control to its container.
// The order in the list is the order among siblings.

export const byId = (id: string) => (id ? ed.doc.widgets.find((w) => w.id === id) : undefined);
export const childrenOf = (id: string) => ed.doc.widgets.filter((w) => w.parent === id);
export const isContainer = (w: Widget) => TYPES[w.type].container !== undefined;
/** Whether item id is selected, or contains a selected item: then it shows on the canvas even when it is not Visible. */
export function onSelectionPath(id: string): boolean {
  for (const s of ed.selection) for (let w = byId(s); w; w = byId(w.parent)) if (w.id === id) return true;
  return false;
}

/** Whether something inside id (not id itself) is selected. */
export function selectedInside(id: string): boolean {
  for (const s of ed.selection) for (let w = byId(byId(s)?.parent ?? ''); w; w = byId(w.parent)) if (w.id === id) return true;
  return false;
}

/** Switches the Visible property of w (one undo step). */
export function toggleVisible(w: Widget) {
  checkpoint();
  w.props.visible = w.props.visible === false;
  ed.status = `${w.name} is ${w.props.visible ? 'visible' : 'hidden'}`;
}

/**
 * Whether items of type are designed on a page of their own, at the top of the design: a Dialog or a Drawer (shown
 * over the GUI), or a Window (a window of its own).
 */
export const isDialogType = (type: string) => type === 'Dialog' || type === 'Drawer' || type === 'Window';
/** The Dialogs and Drawers of the design: top-level items, each designed on a page of its own. */
export const dialogs = () => ed.doc.widgets.filter((w) => isDialogType(w.type));
/** The items at the top of a page: of the GUI ('') without the Dialogs, or of a Dialog. */
export const pageItems = (page: string) => childrenOf(page).filter((w) => !isDialogType(w.type));
/** The page an item is on: the Dialog it is in (or is), '' for the GUI. */
export function pageOf(w: Widget): string {
  let top = w;
  for (let p = byId(w.parent); p; p = byId(p.parent)) top = p;
  return isDialogType(top.type) ? top.id : '';
}
/**
 * Position and size of w in pixels. Lengths given as CSS (such as '100%')
 * are measured on the design surface; numbers are used as they are.
 */
export function measure(w: Widget): { left: number; top: number; width: number; height: number } {
  const el = document.querySelector<HTMLElement>(`.item[data-id="${w.id}"]`);
  const style = el ? getComputedStyle(el) : null;
  const px = (v: Len, dom: () => number) => (typeof v === 'number' ? v : el ? Math.round(dom()) : 0);
  return {
    left: px(w.left, () => el!.offsetLeft - parseFloat(style!.marginLeft || '0')),
    top: px(w.top, () => el!.offsetTop - parseFloat(style!.marginTop || '0')),
    width: px(w.width, () => el!.offsetWidth),
    height: px(w.height, () => el!.offsetHeight),
  };
}

/** Blurs the field being edited in the inspector, so its change is committed now. */
export function flushEdits() {
  const el = document.activeElement;
  if (el instanceof HTMLElement && el.matches('input, textarea, select') && el.closest('aside')) el.blur();
}

export const selected = () => ed.doc.widgets.filter((w) => ed.selection.includes(w.id));

/** The given controls plus everything inside them. */
export function withDescendants(ids: string[]): Set<string> {
  const all = new Set(ids);
  let grew = true;
  while (grew) {
    grew = false;
    for (const w of ed.doc.widgets) {
      if (!all.has(w.id) && all.has(w.parent)) {
        all.add(w.id);
        grew = true;
      }
    }
  }
  return all;
}

/** Selected controls that are not inside another selected control. */
export function selectedRoots(): Widget[] {
  const sel = selected();
  return sel.filter((w) => {
    for (let p = byId(w.parent); p; p = byId(p.parent)) if (ed.selection.includes(p.id)) return false;
    return true;
  });
}

/** All controls depth-first, for the object tree. */
export function treeList(): { w: Widget; depth: number }[] {
  const out: { w: Widget; depth: number }[] = [];
  const walk = (parent: string, depth: number) => {
    for (const w of childrenOf(parent)) {
      out.push({ w, depth });
      walk(w.id, depth + 1);
    }
  };
  walk('', 0);
  return out;
}

export function uniqueName(base: string, taken: Set<string>): string {
  for (let n = 1; ; n++) {
    const name = `${base}${n}`;
    if (!taken.has(name.toLowerCase())) return name;
  }
}

/** The commands of the menu bar, also those in menus inside menus. */
export function menuCommands(entries: MenuEntry[] = ed.doc.menu ?? []): MenuEntry[] {
  return entries.flatMap((e) => (e.kind === 'command' ? [e] : menuCommands(e.items)));
}

/** The names of the items and of the menu commands (lower case: two may not differ only in case). */
export const takenNames = () => new Set([...ed.doc.widgets.map((w) => w.name), ...menuCommands().map((c) => c.name)].map((n) => n.toLowerCase()));

/** The handlers of the design: of the items' events and of the menu commands. */
export const allHandlers = () => [...ed.doc.widgets.flatMap((o) => Object.values(o.events)), ...menuCommands().map((c) => c.handler)].filter((m) => m);

/** Changes one part of a font of the Fonts tab (one undo step while the same part is changed). */
export function setFont(name: string, key: 'family' | 'size' | 'weight', value: string | number): string {
  const f = ed.doc.fonts[name];
  if (!f || f[key] === value) return '';
  if (key === 'family' && !validFamily(String(value))) return `"${value}" is not a font family. Write it as in CSS: Georgia, "Times New Roman", serif`;
  checkpoint(`font.${name}.${key}`);
  (f[key] as string | number) = key === 'family' ? String(value).trim() : Number(value);
  return '';
}

/** Puts the default fonts back. */
export function resetFonts() {
  checkpoint();
  ed.doc.fonts = defaultFonts();
}

/** A Splitter sits between two items of a FlexBox. */
export const SPLITTER_PLACE = 'A Splitter goes between two items in a FlexBox: put it in a FlexBox';

/** Why an item of type cannot go into parent ('' is the GUI), or '' when it can. */
export function placeProblem(type: WidgetType, parent: string): string {
  const p = byId(parent)?.type;
  if (isDialogType(type)) return parent === '' ? '' : `A ${type} is always at the top of the design`;
  if (type === 'Splitter' && p !== 'FlexBox') return SPLITTER_PLACE;
  if (type === 'Page' && p !== 'Pages') return 'A Page goes in a Pages container: put it in one';
  if (type !== 'Page' && p === 'Pages') return 'A Pages container holds Pages: put it on one of its pages';
  return '';
}
const fits = (type: WidgetType, parent: string) => placeProblem(type, parent) === '';

/** The Pages of a Pages container, in order. */
export const pagesOf = (p: Widget) => childrenOf(p.id).filter((w) => w.type === 'Page');

/**
 * The page a Pages container shows in the designer: the one with the selection in it, else the one of its Page
 * property (the page it starts with).
 */
export function shownPage(p: Widget): string {
  const pages = pagesOf(p);
  const sel = pages.find((pg) => onSelectionPath(pg.id));
  if (sel) return sel.id;
  return (pages[Math.round(Number(p.props.itemIndex ?? 0))] ?? pages[0])?.id ?? '';
}

/**
 * Adds a control at (x, y) inside parent ('' for the GUI) and selects it.
 * Returns false (and says why) if it cannot go there.
 */
export function addWidget(type: WidgetType, x: number, y: number, parent = ''): boolean {
  // A Page dropped on a page goes into its Pages container.
  if (type === 'Page' && byId(parent)?.type === 'Page') parent = byId(parent)!.parent;
  const problem = placeProblem(type, parent);
  if (problem) {
    ed.status = problem;
    return false;
  }
  const def = TYPES[type];
  const name = uniqueName(type, takenNames());
  checkpoint();
  const w: Widget = {
    id: newId(),
    type,
    name,
    parent,
    left: def.left ?? Math.max(0, Math.round(x)),
    top: def.top ?? Math.max(0, Math.round(y)),
    width: def.width,
    height: def.height,
    // Colours as palette names: the item follows the theme.
    props: { ...def.defaults, ...(def.captionFromName ? { caption: name } : {}), enabled: true, visible: true, hint: '', ...THEME_COLORS[type] },
    // Interactive items get their handler straight away.
    events: def.autoEvent ? { [def.autoEvent]: defaultHandler(name, def.autoEvent) } : {},
  };
  // In an Accordion a Collapse is as wide as the Accordion.
  if (type === 'Collapse' && byId(parent)?.type === 'Accordion') w.width = '100%';
  ed.doc.widgets.push(w);
  // A new Pages container starts with two pages, a new Accordion with three Collapses (the first open).
  if (type === 'Pages') for (let i = 0; i < 2; i++) newPage(w);
  if (type === 'Accordion') for (let i = 0; i < 3; i++) newCollapse(w, i === 0);
  ed.selection = [w.id];
  ed.status = `Added ${name}`;
  return true;
}

/** Adds a Collapse at the end of Accordion a (without an undo step of its own). */
function newCollapse(a: Widget, open: boolean) {
  const name = uniqueName('Collapse', takenNames());
  ed.doc.widgets.push({
    id: newId(), type: 'Collapse', name, parent: a.id, left: 0, top: 0, width: '100%', height: 140,
    props: { ...TYPES.Collapse.defaults, caption: name, open, enabled: true, visible: true, hint: '', ...THEME_COLORS.Collapse }, events: {},
  });
}

/** Adds a Page at the end of Pages container p (without an undo step of its own). */
function newPage(p: Widget): Widget {
  const name = uniqueName('Page', takenNames());
  const def = TYPES.Page;
  const pg: Widget = {
    id: newId(), type: 'Page', name, parent: p.id, left: 0, top: 0, width: def.width, height: def.height,
    props: { ...def.defaults, caption: name, enabled: true, visible: true, hint: '', ...THEME_COLORS.Page }, events: {},
  };
  ed.doc.widgets.push(pg);
  return pg;
}

/** Adds a Dialog (or a Drawer) and shows its page. */
export function addDialog(type: 'Dialog' | 'Drawer' | 'Window' = 'Dialog') {
  addWidget(type, 0, 0, '');
  ed.page = ed.selection[0];
  ed.tool = null;
  const name = byId(ed.page)!.name;
  ed.status = type === 'Window'
    ? `Added ${name}: design it here; g.${name}.show() opens it in a window of its own`
    : `Added ${name}: design it here, and open it with g.${name}.show()`;
}

/**
 * Gives the selected items the theme colours a new item gets, replacing
 * their own text, fill and border colour. With nothing selected: all items,
 * and the GUI its background. Returns how many items (and GUI) changed.
 */
export function applyThemeColors(): number {
  const all = ed.selection.length === 0;
  const items = all ? ed.doc.widgets : selected();
  const changes = items.filter((w) => Object.entries(THEME_COLORS[w.type]).some(([k, v]) => w.props[k] !== v));
  // With nothing selected the GUI itself too: its background by name.
  const gui = all && ed.doc.gui.color !== 'background.primary';
  if (!changes.length && !gui) return 0;
  checkpoint();
  for (const w of changes) Object.assign(w.props, THEME_COLORS[w.type]);
  if (gui) ed.doc.gui.color = 'background.primary';
  return changes.length + (gui ? 1 : 0);
}

export function deleteSelection() {
  if (!ed.selection.length) return;
  checkpoint();
  const gone = withDescendants(ed.selection);
  ed.doc.widgets = ed.doc.widgets.filter((w) => !gone.has(w.id));
  ed.selection = [];
}

export function copySelection() {
  const roots = selectedRoots();
  if (!roots.length) return false;
  const ids = withDescendants(roots.map((w) => w.id));
  clipboard = JSON.parse(JSON.stringify(ed.doc.widgets.filter((w) => ids.has(w.id))));
  pasteExclude = new Set(roots.map((w) => w.id));
  return true;
}

export function cutSelection() {
  if (copySelection()) deleteSelection();
}

/** Pastes into the selected container, else next to the originals. */
export function paste() {
  if (!clipboard.length) return;
  checkpoint();
  const sel = selected();
  const into = sel.length === 1 && isContainer(sel[0]) && !pasteExclude.has(sel[0].id) ? sel[0].id : null;
  const copiedIds = new Set(clipboard.map((c) => c.id));
  const taken = takenNames();
  const idMap = new Map<string, string>();
  for (const c of clipboard) idMap.set(c.id, newId());
  const roots: string[] = [];
  for (const c of clipboard) {
    const copy: Widget = JSON.parse(JSON.stringify(c));
    copy.id = idMap.get(c.id)!;
    copy.name = uniqueName(copy.type, taken);
    taken.add(copy.name.toLowerCase());
    if (copy.props.caption === c.name) copy.props.caption = copy.name;
    // A copy gets handlers of its own: two items sharing one by accident is
    // a surprise, and sharing on purpose is one edit in the Events tab.
    copy.events = Object.fromEntries(Object.keys(c.events).map((ev) => [ev, defaultHandler(copy.name, ev)]));
    if (copiedIds.has(c.parent)) {
      copy.parent = idMap.get(c.parent)!;
    } else {
      // A Dialog stays at the top; anything else goes into the page that is shown.
      copy.parent = isDialogType(copy.type) ? '' : (into ?? (byId(c.parent) ? c.parent : ed.page));
      // Next to the original; a position in % or the like stays as it is.
      copy.left = into !== null ? 8 : typeof c.left === 'number' ? c.left + 16 : c.left;
      copy.top = into !== null ? 8 : typeof c.top === 'number' ? c.top + 16 : c.top;
      roots.push(copy.id);
    }
    ed.doc.widgets.push(copy);
  }
  for (const id of roots) pasteExclude.add(id);
  ed.selection = roots;
}

/** Selects everything on the page that is shown. */
export function selectAll() {
  ed.selection = [...withDescendants(pageItems(ed.page).map((w) => w.id))];
}

export function nudge(dx: number, dy: number, resize = false) {
  const roots = selectedRoots();
  if (!roots.length) return;
  checkpoint();
  for (const w of roots) {
    const m = measure(w);
    if (resize) {
      w.width = Math.max(4, m.width + dx);
      w.height = Math.max(4, m.height + dy);
    } else {
      w.left = m.left + dx;
      w.top = m.top + dy;
    }
  }
}

// ---- Arrange: align, same size, spacing, centre ----
// Only for items placed at their own Left and Top: an item in a FlexBox, GridBox or Pages is placed by its container.

/** Whether w is placed at its own Left and Top (not by a FlexBox, GridBox or Pages; not a Dialog or Drawer). */
export const placedFreely = (w: Widget) => !isDialogType(w.type) && layoutOf(byId(w.parent)) === 'free';

/** The room in pixels that the Left and Top of w count in: the inside of its container (or of the GUI or Dialog). */
export function roomOf(w: Widget): { width: number; height: number } {
  const el = document.querySelector<HTMLElement>(`.item[data-id="${w.id}"]`);
  const p = el?.offsetParent;
  if (p instanceof HTMLElement) return { width: p.clientWidth, height: p.clientHeight };
  const parent = byId(w.parent);
  if (!parent) return { width: ed.doc.gui.width, height: ed.doc.gui.height };
  const m = measure(parent);
  return { width: m.width, height: m.height };
}

/**
 * The selected items to arrange: the outermost selected ones that are placed freely, in the order they were
 * selected. null (and the reason in the status bar) when there are fewer than min, or they are in different
 * containers.
 */
function arrangeable(min: number, doing: string): Widget[] | null {
  const roots = selectedRoots();
  const free = roots.filter(placedFreely).sort((a, b) => ed.selection.indexOf(a.id) - ed.selection.indexOf(b.id));
  if (new Set(free.map((w) => w.parent)).size > 1) {
    ed.status = `To ${doing}, select items in one container: their Left and Top count from different places`;
    return null;
  }
  if (free.length < min) {
    ed.status =
      roots.length > free.length
        ? `Only items placed at their own Left and Top can be arranged: a FlexBox, GridBox or Pages places its items itself`
        : `Select ${min === 1 ? 'an item' : `at least ${min} items`} to ${doing}`;
    return null;
  }
  return free;
}

/** How many selected items the Arrange commands work on (0 when they are in different containers). */
export function arrangeCount(): number {
  const free = selectedRoots().filter(placedFreely);
  return new Set(free.map((w) => w.parent)).size > 1 ? 0 : free.length;
}

/** The note for the status bar when some selected items were left alone. */
function skippedNote(done: Widget[]): string {
  const n = selectedRoots().length - done.length;
  return n > 0 ? ` (${n} item(s) left alone: their container places them)` : '';
}

export type AlignKind = 'left' | 'center' | 'right' | 'top' | 'middle' | 'bottom';

/** Aligns the selection to the item that was selected first: an edge, or the centre (center across, middle up and down). */
export function align(kind: AlignKind) {
  const items = arrangeable(2, 'align');
  if (!items) return;
  const sizes = new Map(items.map((w) => [w, measure(w)]));
  const a = sizes.get(items[0])!;
  checkpoint();
  for (const w of items) {
    const m = sizes.get(w)!;
    if (kind === 'left') w.left = a.left;
    if (kind === 'center') w.left = Math.round(a.left + (a.width - m.width) / 2);
    if (kind === 'right') w.left = a.left + a.width - m.width;
    if (kind === 'top') w.top = a.top;
    if (kind === 'middle') w.top = Math.round(a.top + (a.height - m.height) / 2);
    if (kind === 'bottom') w.top = a.top + a.height - m.height;
  }
  ed.status = `Aligned ${items.length} items to ${items[0].name}` + skippedNote(items);
}

export type SizeKind = 'width' | 'height' | 'both';

/** Gives the selection the width, the height or both of the item that was selected first. */
export function sameSize(kind: SizeKind) {
  const items = arrangeable(2, 'give items the same size');
  if (!items) return;
  const a = measure(items[0]);
  checkpoint();
  for (const w of items.slice(1)) {
    if (kind !== 'height') w.width = a.width;
    if (kind !== 'width') w.height = a.height;
  }
  ed.status = `Gave ${items.length - 1} item(s) the ${kind === 'both' ? 'size' : kind} of ${items[0].name}` + skippedNote(items);
}

/**
 * Spaces the selection evenly, across (h) or up and down (v): the first and the last item stay where they are, and
 * the room between them is shared out equally.
 */
export function distribute(dir: 'h' | 'v') {
  const items = arrangeable(3, 'space items evenly');
  if (!items) return;
  const h = dir === 'h';
  const boxes = items.map((w) => ({ w, ...measure(w) })).sort((a, b) => (h ? a.left - b.left : a.top - b.top));
  const start = (b: (typeof boxes)[0]) => (h ? b.left : b.top);
  const size = (b: (typeof boxes)[0]) => (h ? b.width : b.height);
  const first = boxes[0];
  const last = boxes[boxes.length - 1];
  const used = boxes.reduce((n, b) => n + size(b), 0);
  const gap = (start(last) + size(last) - start(first) - used) / (boxes.length - 1);
  checkpoint();
  let at = start(first);
  for (const b of boxes) {
    if (h) b.w.left = Math.round(at);
    else b.w.top = Math.round(at);
    at += size(b) + gap;
  }
  ed.status = `Spaced ${items.length} items evenly, ${Math.round(gap)} pixels apart` + skippedNote(items);
}

/** Centres the selection (as one block) in its container: across (h) or up and down (v). */
export function centerInContainer(dir: 'h' | 'v') {
  const items = arrangeable(1, 'centre it in its container');
  if (!items) return;
  const room = roomOf(items[0]);
  const boxes = items.map((w) => ({ w, ...measure(w) }));
  const h = dir === 'h';
  const from = Math.min(...boxes.map((b) => (h ? b.left : b.top)));
  const to = Math.max(...boxes.map((b) => (h ? b.left + b.width : b.top + b.height)));
  const shift = Math.round(((h ? room.width : room.height) - (to - from)) / 2 - from);
  checkpoint();
  for (const b of boxes) {
    if (h) b.w.left = b.left + shift;
    else b.w.top = b.top + shift;
  }
  ed.status = `Centred ${items.length === 1 ? items[0].name : `${items.length} items`} ${h ? 'across' : 'up and down'} in ${byId(items[0].parent)?.name ?? (ed.page ? byId(ed.page)!.name : 'the GUI')}` + skippedNote(items);
}

/** Moves the selection to the end (front) or start (back) of its siblings. */
export function reorder(toFront: boolean) {
  const sel = selected();
  if (!sel.length) return;
  checkpoint();
  const rest = ed.doc.widgets.filter((w) => !ed.selection.includes(w.id));
  ed.doc.widgets = toFront ? [...rest, ...sel] : [...sel, ...rest];
}

/** Moves w into another container. Does not checkpoint: callers do. */
export function reparent(w: Widget, parent: string, left: number, top: number) {
  if (parent === w.id || withDescendants([w.id]).has(parent)) return;
  if (!fits(w.type, parent)) return void (ed.status = placeProblem(w.type, parent));
  const list = ed.doc.widgets;
  list.splice(list.indexOf(w), 1);
  list.push(w);
  w.parent = parent;
  w.left = Math.max(0, Math.round(left));
  w.top = Math.max(0, Math.round(top));
}

/** Moves w next to sibling in the order: past it if w came before, else in front. */
export function moveNextTo(w: Widget, siblingId: string) {
  const list = ed.doc.widgets;
  const from = list.indexOf(w);
  const sibling = list.findIndex((o) => o.id === siblingId);
  if (from < 0 || sibling < 0) return;
  list.splice(from, 1);
  list.splice(sibling, 0, w);
}

/** Where an item is dropped in the object tree: before or after another item, or inside a container (or the GUI). */
export type TreePlace = 'before' | 'after' | 'inside';

/**
 * Why w cannot go there in the object tree, or '' if it can. target is the
 * item dropped on, undefined for the GUI (then place is 'inside').
 */
export function treeMoveProblem(w: Widget, target: Widget | undefined, place: TreePlace): string {
  if (target?.id === w.id) return place === 'inside' ? `${w.name} cannot go inside itself` : '';
  const parent = place === 'inside' ? (target?.id ?? '') : target!.parent;
  if (place === 'inside' && target && !isContainer(target)) return `A ${target.type} cannot contain items`;
  if (withDescendants([w.id]).has(parent)) return `${w.name} cannot go inside itself`;
  if (isDialogType(w.type) && parent !== '') return `A ${w.type} is always at the top of the design`;
  if (!fits(w.type, parent)) return placeProblem(w.type, parent);
  return '';
}

/**
 * Moves w in the object tree: before or after target, among its siblings, or
 * at the end inside target (the GUI when target is undefined). Returns an
 * error message, or '' when it moved (or stayed where it was).
 */
export function moveInTree(w: Widget, target: Widget | undefined, place: TreePlace): string {
  const problem = treeMoveProblem(w, target, place);
  if (problem) return problem;
  if (target?.id === w.id) return '';
  const parent = place === 'inside' ? (target?.id ?? '') : target!.parent;
  checkpoint();
  const list = ed.doc.widgets;
  if (parent !== w.parent) {
    // Into a container that places items freely: near its top left corner.
    w.parent = parent;
    w.left = 8;
    w.top = 8;
  }
  list.splice(list.indexOf(w), 1);
  if (place === 'inside') list.push(w);
  else list.splice(list.indexOf(target!) + (place === 'after' ? 1 : 0), 0, w);
  ed.selection = [w.id];
  ed.status = place === 'inside' ? `Moved ${w.name} into ${target?.name ?? 'the GUI'}` : `Moved ${w.name} ${place} ${target!.name}`;
  return '';
}

/** Containers w can be moved into, for the inspector's Parent row. */
export function possibleParents(w: Widget): Widget[] {
  if (isDialogType(w.type)) return [];
  const inside = withDescendants([w.id]);
  return ed.doc.widgets.filter((o) => isContainer(o) && !inside.has(o.id) && fits(w.type, o.id));
}

/** Renames a control. Returns an error message, or '' on success. */
export function rename(w: Widget, name: string): string {
  name = name.trim();
  if (name === w.name) return '';
  if (!IDENT.test(name)) return `"${name}" is not a valid name. Use letters, digits and underscores, and do not start with a digit.`;
  if (reservedPrefix(name)) return `"${name}" cannot be a name: names starting with ${RESERVED_PREFIX} are for the generated code.`;
  if (reservedName(name)) return `"${name}" cannot be a name: cgr uses it already. Every item is a field of the GUI, such as g.${w.name}.`;
  if (ed.doc.widgets.some((o) => o !== w && o.name.toLowerCase() === name.toLowerCase())) return `An item named "${name}" already exists.`;
  if (menuCommands().some((c) => c.name.toLowerCase() === name.toLowerCase())) return `A menu command named "${name}" already exists.`;
  // The handlers as they will be after the rename: this item's default
  // handlers follow its name, see below.
  const after = [
    ...ed.doc.widgets.flatMap((o) => Object.entries(o.events).map(([ev, m]) => (o === w && m === defaultHandler(w.name, ev) ? defaultHandler(name, ev) : m))),
    ...menuCommands().map((c) => c.handler),
  ];
  if (after.includes(name)) return `"${name}" is the name of an event handler. Items are fields and handlers methods of GUI, so they need different names.`;
  checkpoint();
  // A caption that still shows the old name follows the rename.
  if (w.props.caption === w.name) w.props.caption = name;
  // So does a handler that still has its default name.
  for (const ev of Object.keys(w.events)) {
    if (w.events[ev] === defaultHandler(w.name, ev)) w.events[ev] = defaultHandler(name, ev);
  }
  w.name = name;
  return '';
}

export function setHandler(w: Widget, event: string, method: string): string {
  method = method.trim();
  if (method === (w.events[event] ?? '')) return '';
  if (method && !EXPORTED.test(method)) return `"${method}" is not a valid handler name. It becomes a method of GUI in gui/handlers.cgr, so start with a capital letter and use only letters, digits and underscores.`;
  if (method && reservedPrefix(method)) return `"${method}" cannot be a handler name: names starting with ${RESERVED_PREFIX} are for the generated code.`;
  if (method && ed.doc.widgets.some((o) => o.name === method)) return `"${method}" is the name of an item. Items are fields and handlers methods of GUI, so they need different names.`;
  if (method && menuCommands().some((c) => c.name === method)) return `"${method}" is the name of a menu command. Commands are fields and handlers methods of GUI, so they need different names.`;
  checkpoint();
  if (method) w.events[event] = method;
  else delete w.events[event];
  return '';
}

export function newDoc() {
  resetTo(blankDoc(), '');
}

function resetTo(doc: GuiDoc, path: string) {
  ed.doc = doc;
  ed.selection = [];
  ed.tool = null;
  ed.filePath = path;
  ed.dirty = false;
  ed.preview = false;
  ed.page = '';
  undoStack.length = 0;
  redoStack.length = 0;
  syncHistory();
}

/** Loads a design (JSON). Throws with a readable message if it is unusable. */
export function loadDoc(text: string, path: string) {
  let raw: any;
  try {
    raw = JSON.parse(text);
  } catch {
    throw new Error('This is not a GUI design: it does not contain valid JSON.');
  }
  if (!raw || typeof raw !== 'object' || !raw.gui || !Array.isArray(raw.widgets)) {
    throw new Error('This is not a GUI design: it has no "gui" and "widgets" sections.');
  }
  const base = blankDoc().gui;
  const num = (v: unknown, d: number) => (typeof v === 'number' && isFinite(v) ? Math.round(v) : d);
  const len = (v: unknown, d: Len): Len => (typeof v === 'string' && cssLength(v) !== null ? v : typeof v === 'number' && isFinite(v) ? Math.round(v) : d);
  const doc: GuiDoc = {
    version: 1,
    gui: {
      caption: typeof raw.gui.caption === 'string' ? raw.gui.caption : base.caption,
      width: num(raw.gui.width, base.width),
      height: num(raw.gui.height, base.height),
      color: typeof raw.gui.color === 'string' ? raw.gui.color : base.color,
    },
    theme: readTheme(raw.theme, (c) => cssColor(c) !== null),
    fonts: readFonts(raw.fonts),
    widgets: [],
    menu: [],
  };
  const skipped: string[] = [];
  const taken = new Set<string>();
  const parentNames: string[] = [];
  for (const r of raw.widgets) {
    const def = TYPES[r?.type as WidgetType];
    if (!def) {
      skipped.push(String(r?.type));
      continue;
    }
    let name = typeof r.name === 'string' && IDENT.test(r.name) && !reservedName(r.name) ? r.name : uniqueName(r.type, taken);
    if (taken.has(name.toLowerCase())) name = uniqueName(r.type, taken);
    taken.add(name.toLowerCase());
    parentNames.push(typeof r.parent === 'string' ? r.parent : '');
    doc.widgets.push({
      id: newId(),
      type: r.type,
      name,
      parent: '',
      left: len(r.left, 0),
      top: len(r.top, 0),
      width: len(r.width, def.width),
      height: len(r.height, def.height),
      props: { ...def.defaults, enabled: true, visible: true, hint: '', ...(r.props ?? {}) },

      events: { ...(r.events ?? {}) },
    });
  }
  // Older designs store a container's Frame as border: true or false.
  for (const w of doc.widgets) {
    if (typeof w.props.border === 'boolean') {
      w.props.framed = w.props.border;
      delete w.props.border;
    }
  }
  // Older designs store a FlexBox's Wrap as true or false.
  for (const w of doc.widgets) if (typeof w.props.wrap === 'boolean') w.props.wrap = w.props.wrap ? 'wrap' : 'nowrap';
  // The file names each control's parent; the designer links by id. A parent
  // that is missing, not a container, or part of a loop puts the control on the GUI.
  doc.widgets.forEach((w, i) => {
    const p = doc.widgets.find((o) => o.name === parentNames[i]);
    if (p && p !== w && TYPES[p.type].container) w.parent = p.id;
  });
  for (const w of doc.widgets) {
    let steps = 0;
    for (let p = doc.widgets.find((o) => o.id === w.parent); p; p = doc.widgets.find((o) => o.id === p!.parent)) {
      if (++steps > doc.widgets.length) {
        w.parent = '';
        break;
      }
    }
  }
  doc.menu = readMenu(raw.menu, taken);
  // (the menu bar holds menus: a command at the top goes into a menu of its own)
  doc.menu = doc.menu.map((e) => (e.kind === 'menu' ? e : { ...newEntry('menu'), caption: 'Menu', items: [e] }));
  resetTo(doc, path);
  ed.status = skipped.length
    ? `Opened, but skipped ${skipped.length} control(s) of unknown type: ${[...new Set(skipped)].join(', ')}`
    : 'Opened';
}

/** A new menu entry of kind, without a caption or name yet. */
export function newEntry(kind: MenuEntry['kind']): MenuEntry {
  return { id: newId(), kind, caption: '', name: '', shortcut: '', handler: '', enabled: true, items: [] };
}

/** Reads the menu bar of a design file; a command gets a name of its own when it has none or its name is taken. */
function readMenu(raw: unknown, taken: Set<string>): MenuEntry[] {
  if (!Array.isArray(raw)) return [];
  const str = (v: unknown) => (typeof v === 'string' ? v : '');
  return raw
    .filter((r) => r && typeof r === 'object')
    .map((r: any) => {
      const kind: MenuEntry['kind'] = ['menu', 'command', 'separator'].includes(r.kind) ? r.kind : Array.isArray(r.items) ? 'menu' : 'command';
      const e: MenuEntry = { ...newEntry(kind), caption: str(r.caption), shortcut: str(r.shortcut), handler: str(r.handler), enabled: r.enabled !== false };
      if (kind === 'command') {
        let name = str(r.name);
        if (!IDENT.test(name) || reservedName(name) || taken.has(name.toLowerCase())) name = uniqueName('MenuCommand', taken);
        taken.add(name.toLowerCase());
        e.name = name;
        if (e.handler && !EXPORTED.test(e.handler)) e.handler = '';
      }
      if (kind === 'menu') e.items = readMenu(r.items, taken);
      return e;
    });
}

/** The menu bar as written to a .gui file: without ids, and only what each kind of entry has. */
function menuText(entries: MenuEntry[]): unknown[] {
  return entries.map((e) =>
    e.kind === 'separator'
      ? { kind: e.kind }
      : e.kind === 'menu'
        ? { kind: e.kind, caption: e.caption, items: menuText(e.items) }
        : { kind: e.kind, caption: e.caption, name: e.name, shortcut: e.shortcut, handler: e.handler, enabled: e.enabled },
  );
}

/** The document as it is written to a .gui file: no ids, parents by name. */
export function docText(): string {
  const widgets = ed.doc.widgets.map(({ id: _id, parent, ...rest }) => ({ ...rest, parent: byId(parent)?.name ?? '' }));
  const { menu, ...rest } = ed.doc;
  return JSON.stringify({ ...rest, widgets, ...(menu?.length ? { menu: menuText(menu) } : {}) }, null, 2) + '\n';
}
