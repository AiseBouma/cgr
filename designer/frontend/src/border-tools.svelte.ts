// The Borders tab of the ribbon: a section for all sides and one per side.
// Each section is No border, Default (no border property: the item's own
// border) or Adjusted (its own width, style and colour). All has a fourth
// choice, Per side: then the side sections are used instead of All, and
// otherwise they are off. Every change works on all selected items as one
// undo step.
import { BORDER_PROPS, BORDER_STYLES, tokens } from './border';
import { checkpoint, selected } from './designer.svelte';
import type { Widget } from './types';

export type Section = 'all' | 'top' | 'bottom' | 'left' | 'right';
export type Mode = 'none' | 'default' | 'adjusted' | 'perside';
export interface Pen {
  width: number;
  style: string;
  color: string;
}

export const SECTIONS: Section[] = ['all', 'top', 'bottom', 'left', 'right'];
export const LINE_STYLES = BORDER_STYLES.filter((s) => s !== 'none' && s !== 'hidden');

const cap = (s: string) => s[0].toUpperCase() + s.slice(1);
/** border for all sides, borderTop, ... for one. */
const keyOf = (s: Section) => (s === 'all' ? 'border' : `border${cap(s)}`);
/** The properties the section's shorthand contains: cleared when the section is set. */
const longhands = (s: Section) => ['Width', 'Style', 'Color'].map((p) => `${keyOf(s)}${p}`);

/** Marks an item whose border is set per side (All on Per side). Not a CSS property. */
export const PER_SIDE = 'borderPerSide';
const SIDES: Section[] = ['top', 'bottom', 'left', 'right'];
const sideKeys = () => SIDES.flatMap((s) => [keyOf(s), ...longhands(s)]);

/** Settings a section starts with when it becomes Adjusted: a theme colour, so it follows the theme. */
const fresh = (): Pen => ({ width: 1, style: 'solid', color: 'border.default' });
export const drafts = $state<Record<Section, Pen>>({ all: fresh(), top: fresh(), bottom: fresh(), left: fresh(), right: fresh() });

const WIDTH_WORDS: Record<string, number> = { thin: 1, medium: 3, thick: 5 };

/** Reads a shorthand such as "2px dashed brand.primary"; null when it is not one. */
export function parsePen(value: unknown): Pen | null {
  const ts = typeof value === 'number' ? [String(value)] : typeof value === 'string' ? tokens(value) : null;
  if (!ts || ts.length === 0) return null;
  const pen = fresh();
  for (const t of ts) {
    if (BORDER_STYLES.includes(t)) pen.style = t;
    else if (t in WIDTH_WORDS) pen.width = WIDTH_WORDS[t];
    else if (/^\d+(\.\d+)?(px)?$/.test(t)) pen.width = parseFloat(t);
    else pen.color = t;
  }
  return pen;
}

const penCSS = (p: Pen) => `${p.width}px ${p.style} ${p.color}`;

/** The mode of a section for the first selected item. */
export function sectionMode(s: Section): Mode {
  const w = selected()[0];
  if (s === 'all' && w?.props[PER_SIDE] === true) return 'perside';
  const v = w?.props[keyOf(s)];
  if (v === 'none') return 'none';
  if (v === undefined || v === '' || typeof v === 'boolean') return 'default';
  return 'adjusted';
}

/** The settings a section shows: those of the first selected item when Adjusted, else the section's own. */
export function sectionPen(s: Section): Pen {
  const w = selected()[0];
  return (sectionMode(s) === 'adjusted' && parsePen(w?.props[keyOf(s)])) || drafts[s];
}

function change(fn: (w: Widget) => void) {
  const items = selected();
  if (!items.length) return;
  checkpoint();
  items.forEach(fn);
}

function clear(w: Widget, keys: string[]) {
  for (const k of keys) if (typeof w.props[k] !== 'boolean') delete w.props[k];
}

/** Whether the side sections are in use: All is on Per side. */
export const perSide = () => sectionMode('all') === 'perside';

/** No border, Default, Adjusted (or for All: Per side) for a section of the selected items. */
export function setSectionMode(s: Section, mode: Mode) {
  const pen = sectionPen(s);
  drafts[s] = { ...pen };
  if (s === 'all') return setAllMode(mode, pen);
  change((w) => {
    clear(w, [keyOf(s), ...longhands(s)]);
    if (mode === 'none') w.props[keyOf(s)] = 'none';
    if (mode === 'adjusted') w.props[keyOf(s)] = penCSS(pen);
  });
}

function setAllMode(mode: Mode, pen: Pen) {
  if (mode === 'perside') {
    // The sides take over what All showed, so the item looks the same.
    for (const side of SIDES) drafts[side] = { ...pen };
    change((w) => {
      const was = w.props[PER_SIDE] === true ? 'perside' : w.props.border === 'none' ? 'none' : w.props.border ? 'adjusted' : 'default';
      if (was === 'perside') return;
      const own = parsePen(w.props.border);
      clear(w, ['border', ...longhands('all'), ...sideKeys()]);
      for (const side of SIDES) {
        if (was === 'none') w.props[keyOf(side)] = 'none';
        if (was === 'adjusted') w.props[keyOf(side)] = penCSS(own ?? pen);
      }
      w.props[PER_SIDE] = true;
    });
    return;
  }
  // Back to All: the sides are off, their properties go.
  change((w) => {
    clear(w, ['border', ...longhands('all'), ...sideKeys()]);
    delete w.props[PER_SIDE];
    if (mode === 'none') w.props.border = 'none';
    if (mode === 'adjusted') w.props.border = penCSS(pen);
  });
}

/** Changes a setting of a section; the selected items follow when the section is Adjusted. */
export function setSectionPen(s: Section, patch: Partial<Pen>) {
  const pen = { ...sectionPen(s), ...patch };
  drafts[s] = pen;
  if (sectionMode(s) !== 'adjusted') return;
  change((w) => {
    clear(w, longhands(s));
    w.props[keyOf(s)] = penCSS(pen);
  });
}

/** Rounds all corners; '' removes the radius. */
export const setRadius = (radius: string) =>
  change((w) => {
    clear(w, BORDER_PROPS.filter((p) => p.section === 'Radius').map((p) => p.key));
    if (radius !== '') w.props.radius = /^\d+$/.test(radius) ? Number(radius) : radius;
  });

/** The radius all selected items share, '' when they differ or have none. */
export function sharedRadius(): string {
  const values = [...new Set(selected().map((w) => String(w.props.radius ?? '')))];
  return values.length === 1 ? values[0] : '';
}
