// CSS for placing an item inside its parent, for laying out a container's
// children, and for the CSS-like style properties. Keep in step with
// placement(), containerStyle() (codegen/generate.cgr) and codegen/css.cgr,
// which produce the same CSS for generated GUIs.
import type { Len, Widget } from './types';
import { BORDER_PROPS, borderCSS } from './border';
import { themeToken } from './theme';
import { FLEX, INDICATOR_PLACES, TYPES, type Layout } from './widgets';
import { FONT_NAMES, fontPropStyle } from './fonts';

export const layoutOf = (parent: Widget | undefined): Layout => (parent ? (TYPES[parent.type].container ?? 'free') : 'free');

const LENGTH = /^(auto|0|-?(\d+(\.\d+)?|\.\d+)(px|%|em|rem|vw|vh|vmin|vmax|ch)|calc\([0-9a-z%.+\-*/ ()]+\))$/;
const COLOR = /^(#[0-9a-fA-F]{3,8}|[a-zA-Z]+|(rgb|rgba|hsl|hsla)\([0-9.,%\s/]+\))$/;
const NUMBER = /^-?(\d+(\.\d+)?|\.\d+)$/;

/** A design value as a CSS length (numbers are pixels), or null if it is not one. */
export function cssLength(v: unknown): string | null {
  if (typeof v === 'number') return isFinite(v) ? `${Math.round(v)}px` : null;
  if (typeof v !== 'string') return null;
  const s = v.trim();
  if (NUMBER.test(s)) return `${Math.round(Number(s))}px`;
  return LENGTH.test(s) ? s : null;
}

/** One to four lengths, as for margin and padding. */
export function cssBox(v: unknown): string | null {
  if (typeof v !== 'string') return cssLength(v);
  const parts = v.trim().split(/\s+/);
  if (parts.length < 1 || parts.length > 4) return null;
  const css = parts.map(cssLength);
  return css.every((c) => c !== null) ? css.join(' ') : null;
}

/** A colour as CSS; a palette colour such as brand.primary becomes its CSS variable. */
export const cssColor = (v: unknown) =>
  typeof v !== 'string' ? null : (themeToken(v) ?? (COLOR.test(v.trim()) ? v.trim() : null));

/** CSS of a position or size. */
const css = (v: Len) => cssLength(v) ?? '0px';

/**
 * Turns what was typed in the inspector into a stored length: plain numbers
 * stay numbers (pixels), anything else must be a CSS length. Returns null
 * when it is neither.
 */
export function parseLength(text: string): Len | null {
  const s = text.trim().replace(/px$/, '');
  if (NUMBER.test(s)) return Math.round(Number(s));
  return LENGTH.test(text.trim()) ? text.trim() : null;
}

export const LENGTH_HELP = 'Use a number of pixels, or a CSS length such as 100%, 50vw, 2em, auto or calc(100% - 16px).';

/** start and end are flex-start and flex-end in CSS; the other words are the same. */
const cssWord = (v: string) => ({ start: 'flex-start', end: 'flex-end' })[v] ?? v;

/** The value of a flex property if it is one of its words, else the default (the first). */
function word(w: Widget, key: string, words: string[]): string {
  const v = w.props[key];
  return typeof v === 'string' && words.includes(v) ? v : words[0];
}

/** Wrap, which older designs store as true or false. */
const flexWrap = (w: Widget) => (typeof w.props.wrap === 'boolean' ? (w.props.wrap ? 'wrap' : 'nowrap') : word(w, 'wrap', FLEX.wrap));

/** One gap, or two (between rows, between columns). */
export function cssGap(v: unknown): string | null {
  if (v === undefined || v === null || v === '') return '0px';
  const css = cssBox(v);
  return css !== null && css.split(' ').length <= 2 ? css : null;
}

/** Position and size of w inside parent (undefined for the GUI). */
export function placement(w: Widget, parent: Widget | undefined): string {
  const layout = layoutOf(parent);
  // A Page fills its Pages container below the tabs (codegen/generate.cgr: placement).
  if (layout === 'pages') return 'left:0;top:36px;width:100%;height:calc(100% - 36px)';
  if (w.type === 'Splitter' && layout === 'flex') return splitterPlacement(w, parent!);
  if (layout === 'grid') return `width:100%;height:${css(w.height)}`;
  if (layout === 'flex') {
    const row = !word(parent!, 'direction', FLEX.direction).startsWith('column');
    const self = word(w, 'alignSelf', FLEX.self);
    // A stretched item gets its size across the direction from the FlexBox.
    const stretch = (self || word(parent!, 'align', FLEX.align)) === 'stretch';
    const parts: string[] = [];
    if (!(stretch && !row)) parts.push(`width:${css(w.width)}`);
    if (!(stretch && row)) parts.push(`height:${css(w.height)}`);
    const grow = Number(w.props.grow ?? 0);
    if (grow > 0) parts.push(`flex-grow:${grow}`);
    const shrink = Number(w.props.shrink ?? 0);
    if (shrink > 0) parts.push(`flex-shrink:${shrink}`);
    const basis = w.props.basis === '' ? null : cssLength(w.props.basis);
    if (basis) parts.push(`flex-basis:${basis}`);
    if (self) parts.push(`align-self:${cssWord(self)}`);
    const order = Math.round(Number(w.props.order ?? 0));
    if (order) parts.push(`order:${order}`);
    return parts.join(';');
  }
  return `left:${css(w.left)};top:${css(w.top)};width:${css(w.width)};height:${css(w.height)}`;
}

/** The thickness of a Splitter in pixels: 1 to 40, 6 when not set. */
export const splitterThickness = (w: Widget) => {
  const t = Math.round(Number(w.props.thickness ?? 6));
  return isFinite(t) ? Math.min(40, Math.max(1, t)) : 6;
};

/** Whether the items of a FlexBox are in a row (a Splitter in it is a vertical bar). */
export const flexRow = (box: Widget) => !word(box, 'direction', FLEX.direction).startsWith('column');

/** A Splitter goes from side to side of its FlexBox, and is Thickness along it. */
function splitterPlacement(w: Widget, parent: Widget): string {
  return `${flexRow(parent) ? 'width' : 'height'}:${splitterThickness(w)}px;align-self:stretch`;
}

/** The colours of the badge of an Indicator, as the variables its CSS uses (codegen/widgets.css). */
function badgeColors(w: Widget): string {
  const bg = cssColor(w.props.badgeColor);
  const fg = cssColor(w.props.badgeTextColor);
  return (bg ? `;--wf-badge:${bg}` : '') + (fg ? `;--wf-badge-text:${fg}` : '');
}

/** The classes of the badge of an Indicator: its place, and wf-dot without text. */
export function badgeClass(w: Widget): string {
  const [v, h] = word(w, 'position', INDICATOR_PLACES).split('-');
  return `wf-indicator-item wf-at-${v} wf-at-${h}${String(w.props.text ?? '') === '' ? ' wf-dot' : ''}`;
}

/** Layout CSS of container w, starting with ';' so it can follow placement(). */
export function containerStyle(w: Widget): string {
  const p = w.props;
  // Padding is a style property of every item, see lookStyle.
  const gap = cssGap(p.gap) ?? '0px';
  switch (TYPES[w.type].container) {
    case 'flex': {
      const content = word(w, 'alignContent', FLEX.content);
      return (
        `;flex-direction:${word(w, 'direction', FLEX.direction)};flex-wrap:${flexWrap(w)}` +
        `;justify-content:${cssWord(word(w, 'justify', FLEX.justify))};align-items:${cssWord(word(w, 'align', FLEX.align))}` +
        (content ? `;align-content:${cssWord(content)}` : '') +
        `;gap:${gap}` +
        (w.type === 'Indicator' ? badgeColors(w) : '')
      );
    }
    case 'grid':
      return `;grid-template-columns:repeat(${Math.min(24, Math.max(1, Math.round(Number(p.columns ?? 2))))},minmax(0,1fr));gap:${gap}`;
  }
  return '';
}

export type StyleKind = 'box' | 'length' | 'color' | 'word';

/** The CSS-like properties of every item, in the order they are written. Same as STYLE_PROPS in codegen/css.cgr. */
export const STYLE_PROPS: { key: string; css: string; kind: StyleKind; label: string; words?: string[] }[] = [
  { key: 'margin', css: 'margin', kind: 'box', label: 'Margin' },
  { key: 'padding', css: 'padding', kind: 'box', label: 'Padding' },
  // A font of the Fonts tab (body, heading, ...); the font properties after it change a part of it.
  { key: 'font', css: 'font', kind: 'word', label: 'Font', words: FONT_NAMES },
  { key: 'fontSize', css: 'font-size', kind: 'length', label: 'Font size' },
  { key: 'fontWeight', css: 'font-weight', kind: 'word', label: 'Font weight', words: ['normal', 'bold', 'lighter', 'bolder'] },
  { key: 'color', css: 'color', kind: 'color', label: 'Text color' },
  { key: 'background', css: 'background', kind: 'color', label: 'Background' },
  { key: 'textAlign', css: 'text-align', kind: 'word', label: 'Text align', words: ['left', 'center', 'right'] },
];

/** Items that take Text align. */
export const ALIGNS_TEXT = ['Label', 'Button', 'Edit', 'Memo'];

/** The CSS of one style property, '' when unset, null when not valid. */
export function styleValue(w: Widget, key: string): string | null {
  const p = STYLE_PROPS.find((s) => s.key === key)!;
  const v = w.props[key];
  if (v === undefined || v === null || v === '') return '';
  if (p.kind === 'box') return cssBox(v);
  if (p.kind === 'length') return cssLength(v);
  if (p.kind === 'color') return cssColor(v);
  return p.words!.includes(String(v)) ? String(v) : null;
}

/** The margin of w, starting with ';'. */
export function marginStyle(w: Widget): string {
  const m = styleValue(w, 'margin');
  return m ? `;margin:${m}` : '';
}

/** The CSS of the border properties of w, starting with ';'. */
export function borderStyle(w: Widget): string {
  let out = '';
  for (const p of BORDER_PROPS) {
    const v = w.props[p.key];
    if (v === undefined || v === null || v === '' || typeof v === 'boolean') continue;
    const css = borderCSS(p, v);
    if (css) out += `;${p.css}:${css}`;
  }
  return out;
}

/** The style properties after margin, then the border properties, starting with ';'. */
export function lookStyle(w: Widget): string {
  return lookOnly(w) + borderStyle(w);
}

function lookOnly(w: Widget): string {
  let out = '';
  for (const p of STYLE_PROPS.slice(1)) {
    const v = styleValue(w, p.key);
    if (!v) continue;
    if (p.key === 'font') {
      out += fontPropStyle(v, !!TYPES[w.type].container);
      continue;
    }
    if (p.key === 'textAlign' && w.type === 'Label') {
      // A Label centres its text vertically with flexbox, so its
      // horizontal alignment is justify-content.
      out += `;justify-content:${{ left: 'flex-start', center: 'center', right: 'flex-end' }[v]}`;
      continue;
    }
    out += `;${p.css}:${v}`;
  }
  return out;
}
