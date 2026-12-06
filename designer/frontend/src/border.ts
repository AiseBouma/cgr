// The CSS border properties: their names, which values they take, and how
// a value is checked and written as CSS. Same as codegen/css.cgr.
import { cssColor, cssLength } from './layout';

export type BorderKind =
  | 'side' // border, border-top, ...: width, style and colour in any order
  | 'widths'
  | 'styles'
  | 'colors'
  | 'radius' // border-radius: 1 to 4 lengths, optionally / and 1 to 4 more
  | 'corner' // one corner: 1 or 2 lengths
  | 'image' // border-image
  | 'isource'
  | 'islice'
  | 'iwidth'
  | 'ioutset'
  | 'irepeat';

export interface BorderProp {
  key: string; // in the design's props
  css: string;
  kind: BorderKind;
  max: number; // most values (for widths, styles, colors)
  section: string;
  label: string;
}

const SIDES = ['top', 'right', 'bottom', 'left'];
const LOGICAL = ['block', 'inline', 'block-start', 'block-end', 'inline-start', 'inline-end'];
const cap = (s: string) => s.replace(/(^|-)([a-z])/g, (_, __, c: string) => c.toUpperCase());
const camel = (css: string) => css.replace(/-([a-z])/g, (_, c: string) => c.toUpperCase());

function prop(css: string, kind: BorderKind, section: string, label: string, max = 1): BorderProp {
  // border-radius keeps the key designs already use.
  return { key: css === 'border-radius' ? 'radius' : camel(css), css, kind, max, section, label };
}

/** All border properties, in the order they are written: shorthands before the properties they contain. */
export const BORDER_PROPS: BorderProp[] = [
  prop('border', 'side', 'All sides', 'Border'),
  prop('border-width', 'widths', 'All sides', 'Width', 4),
  prop('border-style', 'styles', 'All sides', 'Style', 4),
  prop('border-color', 'colors', 'All sides', 'Color', 4),
  ...SIDES.flatMap((s) => [
    prop(`border-${s}`, 'side', cap(s), cap(s)),
    prop(`border-${s}-width`, 'widths', cap(s), `${cap(s)} width`),
    prop(`border-${s}-style`, 'styles', cap(s), `${cap(s)} style`),
    prop(`border-${s}-color`, 'colors', cap(s), `${cap(s)} color`),
  ]),
  prop('border-radius', 'radius', 'Radius', 'Radius'),
  ...['top-left', 'top-right', 'bottom-right', 'bottom-left'].map((c) => prop(`border-${c}-radius`, 'corner', 'Radius', `${cap(c).replace(/(?<=.)([A-Z])/, ' $1').toLowerCase().replace(/^./, (x) => x.toUpperCase())}`)),
  prop('border-image', 'image', 'Image', 'Image'),
  prop('border-image-source', 'isource', 'Image', 'Source'),
  prop('border-image-slice', 'islice', 'Image', 'Slice'),
  prop('border-image-width', 'iwidth', 'Image', 'Width'),
  prop('border-image-outset', 'ioutset', 'Image', 'Outset'),
  prop('border-image-repeat', 'irepeat', 'Image', 'Repeat'),
  ...LOGICAL.flatMap((s) => {
    const two = s === 'block' || s === 'inline' ? 2 : 1;
    const name = cap(s).replace(/(?<=.)([A-Z])/, ' $1').toLowerCase();
    return [
      prop(`border-${s}`, 'side', 'Logical', `${name[0].toUpperCase()}${name.slice(1)}`),
      prop(`border-${s}-width`, 'widths', 'Logical', `${name[0].toUpperCase()}${name.slice(1)} width`, two),
      prop(`border-${s}-style`, 'styles', 'Logical', `${name[0].toUpperCase()}${name.slice(1)} style`, two),
      prop(`border-${s}-color`, 'colors', 'Logical', `${name[0].toUpperCase()}${name.slice(1)} color`, two),
    ];
  }),
  ...['start-start', 'start-end', 'end-start', 'end-end'].map((c) => prop(`border-${c}-radius`, 'corner', 'Logical', `${cap(c).replace(/(?<=.)([A-Z])/, ' $1').toLowerCase().replace(/^./, (x) => x.toUpperCase())} radius`)),
];

export const BORDER_SECTIONS = ['All sides', 'Top', 'Right', 'Bottom', 'Left', 'Radius', 'Image', 'Logical'];

export const BORDER_STYLES = ['none', 'hidden', 'dotted', 'dashed', 'solid', 'double', 'groove', 'ridge', 'inset', 'outset'];
const WIDTH_WORDS = ['thin', 'medium', 'thick'];
const REPEATS = ['stretch', 'repeat', 'round', 'space'];
const NUM = /^\d+(\.\d+)?$/;
const PCT = /^\d+(\.\d+)?%$/;
const URL = /^url\(\s*(['"]?)[A-Za-z0-9._~\-/:?=&%#+,]*\1\s*\)$/;
const GRADIENT = /^(repeating-)?(linear|radial|conic)-gradient\([a-zA-Z0-9#%.,\s()-]+\)$/;

/** Splits a value into tokens: on spaces outside brackets, with / as a token of its own. */
export function tokens(value: string): string[] | null {
  const out: string[] = [];
  let cur = '';
  let depth = 0;
  for (const c of value.trim()) {
    if (c === '(') depth++;
    if (c === ')' && --depth < 0) return null;
    if (depth === 0 && (/\s/.test(c) || c === '/')) {
      if (cur) out.push(cur);
      if (c === '/') out.push('/');
      cur = '';
    } else cur += c;
  }
  if (depth !== 0) return null;
  if (cur) out.push(cur);
  return out;
}

const len = (t: string) => (t === 'auto' ? null : cssLength(t)); // numbers become px
const width = (t: string) => (WIDTH_WORDS.includes(t) ? t : len(t));
const style = (t: string) => (BORDER_STYLES.includes(t) ? t : null);
const color = (t: string) => cssColor(t);
const image = (t: string) => (t === 'none' || URL.test(t) || GRADIENT.test(t) ? t : null);
const num = (t: string) => (NUM.test(t) || PCT.test(t) ? t : null);
const rawLen = (t: string) => (NUM.test(t) ? t : len(t)); // numbers stay unitless

/** Each token through check, between 1 and max of them. */
function list(ts: string[], max: number, check: (t: string) => string | null): string | null {
  if (ts.length < 1 || ts.length > max || ts.includes('/')) return null;
  const css = ts.map(check);
  return css.every((c) => c !== null) ? css.join(' ') : null;
}

/** The CSS of a border property value, null when it is not valid. */
export function borderCSS(p: BorderProp, v: unknown): string | null {
  if (typeof v === 'number') v = String(v);
  if (typeof v !== 'string') return null;
  const ts = tokens(v);
  if (!ts || ts.length === 0) return null;
  switch (p.kind) {
    case 'side': {
      if (ts.length > 3) return null;
      const seen = new Set<string>();
      const out: string[] = [];
      for (const t of ts) {
        // A style word is also a colour name to the colour check, so styles go first.
        const kind = style(t) ? 'style' : width(t) ? 'width' : color(t) ? 'color' : null;
        if (!kind || seen.has(kind)) return null;
        seen.add(kind);
        out.push(kind === 'width' ? width(t)! : kind === 'color' ? color(t)! : t);
      }
      return out.join(' ');
    }
    case 'widths':
      return list(ts, p.max, width);
    case 'styles':
      return list(ts, p.max, style);
    case 'colors':
      return list(ts, p.max, color);
    case 'corner':
      return list(ts, 2, len);
    case 'radius': {
      const slash = ts.indexOf('/');
      if (slash < 0) return list(ts, 4, len);
      const a = list(ts.slice(0, slash), 4, len);
      const b = list(ts.slice(slash + 1), 4, len);
      return a && b ? `${a} / ${b}` : null;
    }
    case 'isource':
      return ts.length === 1 ? image(ts[0]) : null;
    case 'islice': {
      const fills = ts.filter((t) => t === 'fill').length;
      const rest = ts.filter((t) => t !== 'fill');
      if (fills > 1) return null;
      const css = list(rest, 4, num);
      return css === null ? null : fills ? `${css} fill` : css;
    }
    case 'iwidth':
      return list(ts, 4, (t) => (t === 'auto' ? t : rawLen(t)));
    case 'ioutset':
      return list(ts, 4, rawLen);
    case 'irepeat':
      return list(ts, 2, (t) => (REPEATS.includes(t) ? t : null));
    case 'image': {
      // source, slice [/ width [/ outset]], repeat: checked token by token.
      if (ts.filter((t) => image(t)).length > 1) return null;
      const out = ts.map((t) => (t === '/' || t === 'fill' || t === 'auto' || REPEATS.includes(t) ? t : image(t) ?? (NUM.test(t) ? t : len(t))));
      return out.every((c) => c !== null) ? out.join(' ').replace(/ \/ /g, ' / ') : null;
    }
  }
}

/** What a border property takes, for the error message when a value is refused. */
export const BORDER_HELP: Record<BorderKind, string> = {
  side: 'Give a width, a style and a colour, in any order, as in CSS: 1px solid #94a3b8.',
  widths: 'Give widths as in CSS: 1, 2px, thin, medium or thick.',
  styles: `Give styles as in CSS: ${BORDER_STYLES.join(', ')}.`,
  colors: 'Give colours as in CSS: #2563eb, red or rgb(37, 99, 235).',
  radius: 'Give one to four lengths, as in CSS: 6, 4px 8px, or 10px / 20px.',
  corner: 'Give one or two lengths, as in CSS: 6 or 8px 4px.',
  image: 'Give a border-image as in CSS: url(frame.png) 30 round, or linear-gradient(red, blue) 1.',
  isource: 'Give url(picture.png), a gradient such as linear-gradient(red, blue), or none.',
  islice: 'Give one to four numbers or percentages, and optionally fill: 30 or 10% fill.',
  iwidth: 'Give one to four lengths, numbers or auto: 1 or 10px 20px.',
  ioutset: 'Give one to four lengths or numbers: 0 or 4px.',
  irepeat: 'Give one or two of stretch, repeat, round and space.',
};
