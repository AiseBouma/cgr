// The Colors tab of the ribbon: which palette the GUI shows, and the colours
// of that palette.
import { checkpoint, ed } from './designer.svelte';
import { AUTO_COLORS, DEFAULT_THEMES, PALETTES, type PaletteId } from './theme';

const RGBA = /^rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*(?:,\s*([\d.]+%?)\s*)?\)$/i;

/** A palette colour as #rrggbb, for the colour picker. */
export function pickerColor(value: string): string {
  if (/^#[0-9a-f]{6}$/i.test(value)) return value.toLowerCase();
  if (/^#[0-9a-f]{3}$/i.test(value)) return '#' + [...value.slice(1)].map((c) => c + c).join('').toLowerCase();
  if (/^#[0-9a-f]{8}$/i.test(value)) return value.slice(0, 7).toLowerCase();
  const m = RGBA.exec(value);
  if (m) return '#' + [m[1], m[2], m[3]].map((n) => Math.min(255, Number(n)).toString(16).padStart(2, '0')).join('');
  return '#000000';
}

/** Sets a colour of the palette being shown. A colour with transparency keeps it. */
export function setThemeColor(group: string, key: string, hex: string) {
  const t = ed.doc.theme;
  if (AUTO_COLORS[t.show].includes(`${group}.${key}`)) return; // (the system gives it)
  const old = t[t.show][group][key];
  const m = RGBA.exec(old);
  let value = hex.toUpperCase();
  if (m && m[4] !== undefined) {
    const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
    value = `rgba(${r}, ${g}, ${b}, ${m[4]})`;
  } else if (/^#[0-9a-f]{8}$/i.test(old)) {
    value = hex.toUpperCase() + old.slice(7);
  }
  if (value === old) return;
  // Dragging in the picker is one undo step.
  checkpoint(`theme.${t.show}.${group}.${key}`);
  t[t.show][group][key] = value;
}


/**
 * The Theme choice of the Colors tab: one of the six palettes, which the designer shows and edits. light and dark are
 * also what the GUI shows when it runs; a system palette means the GUI follows the system (and chooses among the four
 * system palettes itself).
 */
export function setThemeChoice(id: string) {
  const t = ed.doc.theme;
  if (!PALETTES.some((p) => p.id === id) || id === t.show) return;
  checkpoint();
  t.show = id as PaletteId;
  t.mode = id === 'light' || id === 'dark' ? id : 'system';
}

/** Puts the default colours back in the palette being shown. */
export function resetPalette() {
  checkpoint();
  const t = ed.doc.theme;
  t[t.show] = structuredClone(DEFAULT_THEMES[t.show]);
}
