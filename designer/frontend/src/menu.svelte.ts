// The menu bar of the design and its editor (MenuEditor.svelte): menus with commands and separators, a command
// being a field of GUI (MenuCommand) that runs its handler. Every change goes through checkpoint(), so undo works.
import { allHandlers, checkpoint, ed, menuCommands, newEntry, takenNames, uniqueName } from './designer.svelte';
import type { MenuEntry } from './types';
import { EXPORTED, IDENT, RESERVED_PREFIX, reservedName, reservedPrefix } from './widgets';

export const menuEd = $state({
  /** The editor is open. */
  open: false,
  /** The entry selected in the editor. */
  selected: '',
});

/** Opens the menu editor; with nothing in the menu bar yet, it starts with a File menu. */
export function openMenuEditor(select = '') {
  if (!ed.doc.menu) ed.doc.menu = [];
  menuEd.selected = select || menuEd.selected;
  if (!find(menuEd.selected)) menuEd.selected = ed.doc.menu[0]?.id ?? '';
  menuEd.open = true;
}

/** Where entry id is: its list, its place in it, and the menu that list belongs to (undefined: the menu bar). */
export function find(id: string, list: MenuEntry[] = ed.doc.menu ?? [], parent?: MenuEntry): { list: MenuEntry[]; index: number; entry: MenuEntry; parent?: MenuEntry } | null {
  for (let i = 0; i < list.length; i++) {
    if (list[i].id === id) return { list, index: i, entry: list[i], parent };
    const inner = find(id, list[i].items, list[i]);
    if (inner) return inner;
  }
  return null;
}

/** The entries as a list with their depth, as the editor shows them. */
export function flatMenu(list: MenuEntry[] = ed.doc.menu ?? [], depth = 0): { e: MenuEntry; depth: number }[] {
  return list.flatMap((e) => [{ e, depth }, ...flatMenu(e.items, depth + 1)]);
}

/** The menu bar as the window shows it: the captions with the letters for Alt. */
export const plainCaption = (c: string) => c.replace(/&(.)/g, '$1');

/** The name a command gets from its caption: Menu + its words ("&Save as..." gives MenuSaveAs). */
export function nameFromCaption(caption: string): string {
  const words = plainCaption(caption)
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .split(/[^A-Za-z0-9]+/)
    .filter((w) => w);
  return 'Menu' + words.map((w) => w[0].toUpperCase() + w.slice(1)).join('');
}

/**
 * Adds an entry of kind: a menu at the top goes after the selected menu (or at the end); anything else into the
 * selected menu, or after the selected entry. Selects it.
 */
export function addEntry(kind: MenuEntry['kind']) {
  if (!ed.doc.menu) ed.doc.menu = [];
  const at = find(menuEd.selected);
  const captions = new Set(flatMenu().map((f) => plainCaption(f.e.caption).toLowerCase()));
  const e = newEntry(kind);
  if (kind === 'command') {
    e.caption = uniqueName('Command', captions);
    e.name = uniqueName('MenuCommand', takenNames());
    e.handler = `${e.name}Click`;
  } else if (kind === 'menu') {
    e.caption = uniqueName('Menu', captions);
  }
  checkpoint();
  if (kind === 'menu') {
    // A menu of the menu bar, after the one that holds the selection.
    const top = at ? topOf(at.entry.id) : undefined;
    ed.doc.menu.splice(top ? ed.doc.menu.indexOf(top) + 1 : ed.doc.menu.length, 0, e);
  } else if (!at) {
    // Nothing selected: into the last menu, or a new File menu.
    if (!ed.doc.menu.length) {
      const m = newEntry('menu');
      m.caption = '&File';
      ed.doc.menu.push(m);
    }
    ed.doc.menu[ed.doc.menu.length - 1].items.push(e);
  } else if (at.entry.kind === 'menu') {
    at.entry.items.push(e);
  } else {
    at.list.splice(at.index + 1, 0, e);
  }
  menuEd.selected = e.id;
  ed.status = kind === 'command' ? `Added the command ${e.name}: g.${e.name} in the code; it runs ${e.handler}` : `Added a ${kind}`;
}

/** Adds a menu inside the selected menu (or after the selected entry): a submenu. */
export function addSubmenu() {
  const at = find(menuEd.selected);
  if (!at) return addEntry('menu');
  const e = newEntry('menu');
  e.caption = uniqueName('Menu', new Set(flatMenu().map((f) => plainCaption(f.e.caption).toLowerCase())));
  checkpoint();
  if (at.entry.kind === 'menu') at.entry.items.push(e);
  else at.list.splice(at.index + 1, 0, e);
  menuEd.selected = e.id;
}

/** The menu of the menu bar that holds entry id. */
function topOf(id: string): MenuEntry | undefined {
  return (ed.doc.menu ?? []).find((m) => m.id === id || flatMenu(m.items).some((f) => f.e.id === id));
}

/** Deletes the selected entry (a menu with all it holds); the one after it is selected. */
export function deleteEntry() {
  const at = find(menuEd.selected);
  if (!at) return;
  checkpoint();
  at.list.splice(at.index, 1);
  menuEd.selected = (at.list[at.index] ?? at.list[at.index - 1] ?? at.parent)?.id ?? '';
}

/** Moves the selected entry up or down among its neighbours. */
export function moveEntry(step: -1 | 1) {
  const at = find(menuEd.selected);
  if (!at) return;
  const to = at.index + step;
  if (to < 0 || to >= at.list.length) return;
  checkpoint();
  at.list.splice(at.index, 1);
  at.list.splice(to, 0, at.entry);
}

/** Why the selected entry cannot go one level out (into the menu that holds its menu), or ''. */
export function outdentProblem(): string {
  const at = find(menuEd.selected);
  if (!at?.parent) return 'It is at the top already';
  const outer = find(at.parent.id);
  if (!outer?.parent && at.entry.kind !== 'menu') return 'The menu bar holds menus: only a menu can go there';
  return '';
}

/** Moves the selected entry out of its menu, to just after that menu. */
export function outdent() {
  const at = find(menuEd.selected);
  if (!at?.parent || outdentProblem()) return void (ed.status = outdentProblem());
  const outer = find(at.parent.id)!;
  checkpoint();
  at.list.splice(at.index, 1);
  outer.list.splice(outer.index + 1, 0, at.entry);
}

/** Why the selected entry cannot go into the menu before it, or ''. */
export function indentProblem(): string {
  const at = find(menuEd.selected);
  if (!at) return 'Select an entry first';
  const before = at.list[at.index - 1];
  if (!before || before.kind !== 'menu') return 'Only into a menu just above it';
  return '';
}

/** Moves the selected entry into the menu just above it, at its end. */
export function indent() {
  if (indentProblem()) return void (ed.status = indentProblem());
  const at = find(menuEd.selected)!;
  checkpoint();
  at.list.splice(at.index, 1);
  at.list[at.index - 1].items.push(at.entry);
}

/** Changes the caption; a command whose name (and handler) still follow its caption is renamed with it. */
export function setCaption(e: MenuEntry, caption: string): string {
  if (caption === e.caption) return '';
  checkpoint(`menu.${e.id}.caption`);
  const followed = e.kind === 'command' && (/^MenuCommand\d+$/.test(e.name) || e.name === nameFromCaption(e.caption));
  e.caption = caption;
  if (followed) {
    const name = nameFromCaption(caption);
    const taken = takenNames();
    taken.delete(e.name.toLowerCase());
    if (name !== 'Menu' && IDENT.test(name) && !taken.has(name.toLowerCase()) && !reservedName(name) && !allHandlers().includes(name)) {
      if (e.handler === `${e.name}Click` && !allHandlers().filter((h) => h !== e.handler).includes(`${name}Click`)) e.handler = `${name}Click`;
      e.name = name;
    }
  }
  return '';
}

/** Renames a command. Returns an error message, or ''. */
export function setName(e: MenuEntry, name: string): string {
  name = name.trim();
  if (name === e.name) return '';
  if (!IDENT.test(name)) return `"${name}" is not a valid name. Use letters, digits and underscores, and do not start with a digit.`;
  if (reservedPrefix(name)) return `"${name}" cannot be a name: names starting with ${RESERVED_PREFIX} are for the generated code.`;
  if (reservedName(name)) return `"${name}" cannot be a name: cgr uses it already. Every command is a field of GUI, such as g.${e.name}.`;
  const taken = takenNames();
  taken.delete(e.name.toLowerCase());
  if (taken.has(name.toLowerCase())) return `An item or menu command named "${name}" already exists.`;
  if (allHandlers().includes(name)) return `"${name}" is the name of an event handler. Commands are fields and handlers methods of GUI, so they need different names.`;
  checkpoint();
  if (e.handler === `${e.name}Click`) e.handler = `${name}Click`;
  e.name = name;
  return '';
}

/** Changes the handler of a command ('' for none). Returns an error message, or ''. */
export function setMenuHandler(e: MenuEntry, method: string): string {
  method = method.trim();
  if (method === e.handler) return '';
  if (method && !EXPORTED.test(method)) return `"${method}" is not a valid handler name. It becomes a method of GUI in gui/handlers.cgr, so start with a capital letter and use only letters, digits and underscores.`;
  if (method && reservedPrefix(method)) return `"${method}" cannot be a handler name: names starting with ${RESERVED_PREFIX} are for the generated code.`;
  if (method && takenNames().has(method.toLowerCase()) && [...ed.doc.widgets.map((w) => w.name), ...menuCommands().map((c) => c.name)].includes(method))
    return `"${method}" is the name of an item or menu command. Those are fields and handlers methods of GUI, so they need different names.`;
  checkpoint();
  e.handler = method;
  return '';
}

/** Changes the shortcut of a command ('' for none). Returns an error message, or ''. */
export function setShortcut(e: MenuEntry, shortcut: string): string {
  shortcut = shortcut.trim();
  if (shortcut === e.shortcut) return '';
  if (shortcut) {
    const key = shortcutKey(shortcut);
    if (!key) return `"${shortcut}" is not a shortcut. Write it as Ctrl+O, Ctrl+Shift+S, Alt+Enter, F5 or Ctrl+Plus.`;
    const other = menuCommands().find((c) => c !== e && c.shortcut && shortcutKey(c.shortcut) === key);
    if (other) return `${shortcut} is already the shortcut of ${other.name}.`;
  }
  checkpoint();
  e.shortcut = shortcut;
  return '';
}

/** Enables or disables a command. */
export function setEnabled(e: MenuEntry, on: boolean) {
  if (on === e.enabled) return;
  checkpoint();
  e.enabled = on;
}

const KEY_NAMES = ['enter', 'return', 'escape', 'esc', 'tab', 'space', 'backspace', 'delete', 'del', 'insert', 'home', 'end', 'pageup', 'pagedown', 'up', 'down', 'left', 'right', 'plus'];

/**
 * Reads a shortcut ("Ctrl+Shift+S", "Alt+F4", "F5", "Ctrl++", "Ctrl+Plus"): modifiers and one key, as one text that
 * is the same for the same keys; null when it is not a shortcut. shortcutKey in codegen/generate.cgr does the same.
 */
export function shortcutKey(s: string): string | null {
  let ctrl = false;
  let shift = false;
  let alt = false;
  let key = '';
  const parts: string[] = [];
  let rest = s.trim();
  while (rest) {
    const i = rest.indexOf('+');
    if (i === 0) {
      parts.push('+');
      rest = rest.slice(1);
      if (rest.startsWith('+')) rest = rest.slice(1);
      continue;
    }
    if (i < 0) {
      parts.push(rest);
      break;
    }
    parts.push(rest.slice(0, i));
    rest = rest.slice(i + 1);
  }
  for (const part of parts) {
    let p = part.trim().toLowerCase();
    if (['ctrl', 'control', 'cmd', 'cmdorctrl'].includes(p)) ctrl = true;
    else if (p === 'shift') shift = true;
    else if (p === 'alt' || p === 'option') alt = true;
    else {
      if (key || !p) return null;
      p = ({ plus: '+', return: 'enter', esc: 'escape', del: 'delete' } as Record<string, string>)[p] ?? p;
      const fkey = /^f([1-9]|1[0-9]|2[0-4])$/.test(p);
      if (new TextEncoder().encode(p).length !== 1 && !fkey && !KEY_NAMES.includes(p)) return null;
      key = p;
    }
  }
  if (!key) return null;
  return (ctrl ? 'ctrl+' : '') + (shift ? 'shift+' : '') + (alt ? 'alt+' : '') + key;
}

/** The shortcut of a key press, as a menu shows it ("Ctrl+Shift+S"); '' for a key that is not one. */
export function shortcutOf(e: KeyboardEvent): string {
  const names: Record<string, string> = { Enter: 'Enter', Escape: 'Escape', Tab: 'Tab', ' ': 'Space', Backspace: 'Backspace', Delete: 'Delete', Insert: 'Insert', Home: 'Home', End: 'End', PageUp: 'PageUp', PageDown: 'PageDown', ArrowUp: 'Up', ArrowDown: 'Down', ArrowLeft: 'Left', ArrowRight: 'Right', '+': 'Plus' };
  let key = names[e.key] ?? (/^F([1-9]|1[0-9]|2[0-4])$/.test(e.key) ? e.key : e.key.length === 1 ? e.key.toUpperCase() : '');
  if (!key || ['Control', 'Shift', 'Alt', 'Meta'].includes(e.key)) return '';
  // With Shift a letter key gives its capital, a digit key another character: name the key itself.
  if (e.code.startsWith('Key')) key = e.code.slice(3);
  else if (e.code.startsWith('Digit')) key = e.code.slice(5);
  return (e.ctrlKey || e.metaKey ? 'Ctrl+' : '') + (e.shiftKey ? 'Shift+' : '') + (e.altKey ? 'Alt+' : '') + key;
}

/** The keys of the menu editor: Esc closes it, undo and redo work, and outside a field Delete, the arrows (select)
 *  and Alt+arrows (move) work on the entries. */
export function menuKey(e: KeyboardEvent, typing: boolean) {
  const mod = e.ctrlKey || e.metaKey;
  if (e.key === 'Escape') return void (menuEd.open = false);
  if (mod) return;
  if (typing) return;
  const rows = flatMenu();
  const i = rows.findIndex((r) => r.e.id === menuEd.selected);
  if (e.key === 'Delete') return e.preventDefault(), deleteEntry();
  if (e.altKey && e.key === 'ArrowUp') return e.preventDefault(), moveEntry(-1);
  if (e.altKey && e.key === 'ArrowDown') return e.preventDefault(), moveEntry(1);
  if (e.altKey && e.key === 'ArrowLeft') return e.preventDefault(), outdent();
  if (e.altKey && e.key === 'ArrowRight') return e.preventDefault(), indent();
  if (e.key === 'ArrowUp' && i > 0) return e.preventDefault(), void (menuEd.selected = rows[i - 1].e.id);
  if (e.key === 'ArrowDown' && i < rows.length - 1) return e.preventDefault(), void (menuEd.selected = rows[i + 1].e.id);
}
