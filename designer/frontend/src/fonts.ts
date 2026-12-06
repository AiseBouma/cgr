// The fonts of a GUI (the Fonts tab): named text styles with a family, a size
// and a weight. Items use them by role (fields the input font, buttons the
// button font, ...), and an item or container can name one in its Font
// property. They become CSS variables: --wgd-font-body, ... Same names,
// defaults and CSS as codegen/css.cgr (FONTS, fontsCSS).

export interface FontDef {
  /** CSS font-family; '' takes the family of body. */
  family: string;
  /** In pixels. */
  size: number;
  weight: number;
}

export type Fonts = Record<string, FontDef>;

export const SYSTEM_FONT = '"Segoe UI", Tahoma, "Helvetica Neue", Arial, sans-serif';
export const MONO_FONT = 'ui-monospace, "Cascadia Mono", Consolas, "DejaVu Sans Mono", monospace';

/** The fonts, in the order of the Fonts tab, with what they are for. */
export const FONT_ROLES: { name: string; use: string; def: FontDef }[] = [
  { name: 'body', use: 'the text of the GUI: Labels, CheckBoxes, RadioButtons, and everything without a font of its own', def: { family: SYSTEM_FONT, size: 13, weight: 400 } },
  { name: 'input', use: 'what the user types and chooses: Edit, Memo, ComboBox, ListBox, TreeView, FileChooser, NumberEdit, DateEdit, DateRange, PinInput', def: { family: '', size: 13, weight: 400 } },
  { name: 'button', use: 'Buttons, MenuButtons, and the button of a FileChooser', def: { family: '', size: 13, weight: 400 } },
  { name: 'title', use: 'the title of a Dialog, the caption of a GroupBox and the header of a Collapse', def: { family: '', size: 13, weight: 600 } },
  { name: 'heading', use: 'headings: give a Label the Font heading', def: { family: '', size: 20, weight: 600 } },
  { name: 'note', use: 'small print: the badge of an Indicator, Badges, the title of a Stat, hints and status lines', def: { family: '', size: 11, weight: 400 } },
  { name: 'mono', use: 'code, paths and numbers in columns', def: { family: MONO_FONT, size: 12, weight: 400 } },
  { name: 'extra1', use: 'a font of your own', def: { family: '', size: 13, weight: 400 } },
  { name: 'extra2', use: 'a font of your own', def: { family: '', size: 13, weight: 400 } },
  { name: 'extra3', use: 'a font of your own', def: { family: '', size: 13, weight: 400 } },
];

export const FONT_NAMES = FONT_ROLES.map((r) => r.name);

/** The fonts that items take by role: a container with a Font of its own passes that font on to them. */
export const ROLE_FONTS = ['input', 'button', 'title', 'note'];

/** Families to choose from in the Fonts tab; any other CSS font-family can be typed. */
export const FAMILIES = [
  SYSTEM_FONT,
  'Arial, Helvetica, sans-serif',
  'Verdana, Geneva, sans-serif',
  'Tahoma, Verdana, sans-serif',
  '"Trebuchet MS", Helvetica, sans-serif',
  'Georgia, serif',
  '"Times New Roman", Times, serif',
  MONO_FONT,
  '"Courier New", Courier, monospace',
];
/** The sizes a font may have, in pixels (also what readFonts and codegen/css.cgr accept). */
export const MIN_SIZE = 6;
export const MAX_SIZE = 200;
export const WEIGHTS = [300, 400, 500, 600, 700, 800];

export const defaultFonts = (): Fonts => Object.fromEntries(FONT_ROLES.map((r) => [r.name, { ...r.def }]));

/** A family that is safe in CSS: names, quotes, commas, spaces and dashes. */
export const validFamily = (f: string) => /^[A-Za-z0-9 ,"'\-_.]*$/.test(f) && !/["']{3}/.test(f);

/** The fonts of a stored design: what is missing or not valid gets the default. */
export function readFonts(raw: unknown): Fonts {
  const out = defaultFonts();
  if (!raw || typeof raw !== 'object') return out;
  for (const name of FONT_NAMES) {
    const f = (raw as Record<string, any>)[name];
    if (!f || typeof f !== 'object') continue;
    if (typeof f.family === 'string' && validFamily(f.family)) out[name].family = f.family.trim();
    if (typeof f.size === 'number' && f.size >= MIN_SIZE && f.size <= MAX_SIZE) out[name].size = Math.round(f.size);
    if (typeof f.weight === 'number' && f.weight >= 100 && f.weight <= 900) out[name].weight = Math.round(f.weight / 100) * 100;
  }
  return out;
}

/** A font as the value of the CSS font property; an empty family is the family of body. */
export function fontValue(fonts: Fonts, name: string): string {
  const f = fonts[name] ?? FONT_ROLES[0].def;
  const family = f.family || fonts.body?.family || SYSTEM_FONT;
  return `${f.weight} ${f.size}px/1.3 ${family}`;
}

/** The CSS variables of the fonts, for the style of the GUI. */
export const fontStyle = (fonts: Fonts) => FONT_NAMES.map((n) => `--wgd-font-${n}:${fontValue(fonts, n)}`).join(';');

/**
 * The CSS of an item's Font property: the font, and for a container also the
 * fonts its items take by role, so that everything in it gets that font.
 */
export function fontPropStyle(name: unknown, container: boolean): string {
  if (typeof name !== 'string' || !FONT_NAMES.includes(name)) return '';
  let out = `;font:var(--wgd-font-${name})`;
  if (container) for (const r of ROLE_FONTS) if (r !== name) out += `;--wgd-font-${r}:var(--wgd-font-${name})`;
  return out;
}
