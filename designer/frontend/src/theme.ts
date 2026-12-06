// The colour theme of a GUI: six palettes, and which the GUI shows. light and dark are the user's own; a GUI that
// follows the system chooses from the four system palettes (light or dark, with or without high contrast), in which
// the system gives some colours (AUTO_COLORS). The colours become CSS variables (--wgd-brand-primary, ...) that the
// items' own look uses, and that colour properties can name as brand.primary. Same groups and defaults as
// codegen/css.cgr.
import type { SystemColors } from './backend';
import { sys } from './system.svelte';

export type Palette = Record<string, Record<string, string>>;
/** What the GUI shows when it runs. */
export type ThemeMode = 'light' | 'dark' | 'system';
export type PaletteId = 'light' | 'dark' | 'system-light' | 'system-light-hc' | 'system-dark' | 'system-dark-hc';

/** The palettes, in the order of the Theme dropdown (PALETTES in codegen/design.cgr). */
export const PALETTES: { id: PaletteId; label: string }[] = [
  { id: 'light', label: 'light' },
  { id: 'dark', label: 'dark' },
  { id: 'system-light', label: 'system – light' },
  { id: 'system-light-hc', label: 'system – light – high contrast' },
  { id: 'system-dark', label: 'system – dark' },
  { id: 'system-dark-hc', label: 'system – dark – high contrast' },
];

export interface Theme {
  /** What the GUI shows when it runs: light, dark, or system (one of the four system palettes). */
  mode: ThemeMode;
  /** The palette the designer shows and edits (with light and dark: that one). */
  show: PaletteId;
  light: Palette;
  dark: Palette;
  'system-light': Palette;
  'system-light-hc': Palette;
  'system-dark': Palette;
  'system-dark-hc': Palette;
}

const extras = () => Object.fromEntries(Array.from({ length: 10 }, (_, i) => [`extra${i + 1}`, '#000000']));

export const DEFAULT_THEMES: Record<PaletteId, Palette> = {
  light: {
    background: { primary: '#F8FAFC', secondary: '#F1F5F9', overlay: 'rgba(15, 23, 42, 0.5)' },
    surface: { default: '#FFFFFF', elevated: '#FFFFFF', hover: '#F1F5F9', active: '#E2E8F0' },
    brand: { primary: '#2563EB', primaryHover: '#1D4ED8', onPrimary: '#FFFFFF', secondary: '#0EA5E9', secondaryHover: '#0284C7', onSecondary: '#FFFFFF' },
    text: { primary: '#0F172A', secondary: '#475569', muted: '#94A3B8', disabled: '#CBD5E1' },
    border: { default: '#E2E8F0', subtle: '#F1F5F9', focus: '#2563EB' },
    status: { success: '#16A34A', onSuccess: '#FFFFFF', warning: '#D97706', onWarning: '#FFFFFF', error: '#DC2626', onError: '#FFFFFF', info: '#0284C7', onInfo: '#FFFFFF' },
    userdefined: extras(),
  },
  dark: {
    background: { primary: '#0B0F19', secondary: '#111827', overlay: 'rgba(0, 0, 0, 0.75)' },
    surface: { default: '#1E293B', elevated: '#334155', hover: '#283548', active: '#3B4B63' },
    brand: { primary: '#3B82F6', primaryHover: '#60A5FA', onPrimary: '#0B0F19', secondary: '#38BDF8', secondaryHover: '#7DD3FC', onSecondary: '#0B0F19' },
    text: { primary: '#F8FAFC', secondary: '#94A3B8', muted: '#64748B', disabled: '#475569' },
    border: { default: '#334155', subtle: '#1E293B', focus: '#3B82F6' },
    status: { success: '#22C55E', onSuccess: '#052E16', warning: '#F59E0B', onWarning: '#451A03', error: '#EF4444', onError: '#450A0A', info: '#38BDF8', onInfo: '#082F49' },
    userdefined: extras(),
  },
  'system-light': {
    background: { primary: '#F3F3F3', secondary: '#EBEBEB', overlay: 'rgba(0, 0, 0, 0.3)' },
    surface: { default: '#FFFFFF', elevated: '#FFFFFF', hover: '#F5F5F5', active: '#EBEBEB' },
    brand: { primary: '#005FB8', primaryHover: '#0A6CC4', onPrimary: '#FFFFFF', secondary: '#0067C0', secondaryHover: '#1975C5', onSecondary: '#FFFFFF' },
    text: { primary: '#1A1A1A', secondary: '#5F5F5F', muted: '#8A8A8A', disabled: '#A0A0A0' },
    border: { default: '#E0E0E0', subtle: '#EDEDED', focus: '#005FB8' },
    status: { success: '#0F7B0F', onSuccess: '#FFFFFF', warning: '#9D5D00', onWarning: '#FFFFFF', error: '#C42B1C', onError: '#FFFFFF', info: '#005FB8', onInfo: '#FFFFFF' },
    userdefined: extras(),
  },
  'system-light-hc': {
    background: { primary: '#FFFAEF', secondary: '#FFFAEF', overlay: 'rgba(0, 0, 0, 0.6)' },
    surface: { default: '#FFFAEF', elevated: '#FFFAEF', hover: '#FFFAEF', active: '#FFFAEF' },
    brand: { primary: '#903909', primaryHover: '#903909', onPrimary: '#FFF5E3', secondary: '#1C5E75', secondaryHover: '#1C5E75', onSecondary: '#FFFAEF' },
    text: { primary: '#3D3D3D', secondary: '#3D3D3D', muted: '#676767', disabled: '#676767' },
    border: { default: '#202020', subtle: '#676767', focus: '#903909' },
    status: { success: '#006400', onSuccess: '#FFFFFF', warning: '#7A4100', onWarning: '#FFFFFF', error: '#B00020', onError: '#FFFFFF', info: '#1C5E75', onInfo: '#FFFFFF' },
    userdefined: extras(),
  },
  'system-dark': {
    background: { primary: '#202020', secondary: '#1C1C1C', overlay: 'rgba(0, 0, 0, 0.5)' },
    surface: { default: '#2B2B2B', elevated: '#2D2D2D', hover: '#323232', active: '#3A3A3A' },
    brand: { primary: '#60CDFF', primaryHover: '#4CC2FF', onPrimary: '#000000', secondary: '#99EBFF', secondaryHover: '#7FE2FF', onSecondary: '#000000' },
    text: { primary: '#FFFFFF', secondary: '#C5C5C5', muted: '#9D9D9D', disabled: '#717171' },
    border: { default: '#3D3D3D', subtle: '#2B2B2B', focus: '#60CDFF' },
    status: { success: '#6CCB5F', onSuccess: '#000000', warning: '#FCE100', onWarning: '#000000', error: '#FF99A4', onError: '#000000', info: '#60CDFF', onInfo: '#000000' },
    userdefined: extras(),
  },
  'system-dark-hc': {
    background: { primary: '#000000', secondary: '#000000', overlay: 'rgba(0, 0, 0, 0.7)' },
    surface: { default: '#000000', elevated: '#000000', hover: '#000000', active: '#000000' },
    brand: { primary: '#D6B4FD', primaryHover: '#D6B4FD', onPrimary: '#2B2B2B', secondary: '#8080FF', secondaryHover: '#8080FF', onSecondary: '#000000' },
    text: { primary: '#FFFFFF', secondary: '#FFFFFF', muted: '#A6A6A6', disabled: '#A6A6A6' },
    border: { default: '#FFFFFF', subtle: '#A6A6A6', focus: '#D6B4FD' },
    status: { success: '#3FF23F', onSuccess: '#000000', warning: '#FFFF00', onWarning: '#000000', error: '#FF6B6B', onError: '#000000', info: '#8080FF', onInfo: '#000000' },
    userdefined: extras(),
  },
};

/**
 * The colours of a system palette that the system gives (AUTO_COLORS in codegen/css.cgr): the accent colour, and with
 * high contrast nearly all. The designer does not let you change them.
 */
const HC_COLORS = ['background.primary', 'background.secondary', 'surface.default', 'surface.elevated', 'surface.hover', 'surface.active',
  'brand.primary', 'brand.primaryHover', 'brand.onPrimary', 'brand.secondary', 'brand.secondaryHover', 'brand.onSecondary',
  'text.primary', 'text.secondary', 'text.muted', 'text.disabled', 'border.default', 'border.subtle', 'border.focus'];
const ACCENT_COLORS = ['brand.primary', 'brand.primaryHover', 'brand.onPrimary', 'border.focus'];
export const AUTO_COLORS: Record<PaletteId, string[]> = {
  light: [],
  dark: [],
  'system-light': ACCENT_COLORS,
  'system-dark': ACCENT_COLORS,
  'system-light-hc': HC_COLORS,
  'system-dark-hc': HC_COLORS,
};

/** Whether colour #rrggbb is dark. */
const isDark = (c: string) => {
  const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(c);
  return !!m && 0.299 * parseInt(m[1], 16) + 0.587 * parseInt(m[2], 16) + 0.114 * parseInt(m[3], 16) < 128;
};

/**
 * The colours the system gives for palette id now (group.key: colour), as the generated GUI takes them
 * (wgd_systemTheme in codegen/templates/gui.cgr.txt): the accent in the light and dark ones, and in a high-contrast
 * one all of AUTO_COLORS, when the system has high contrast of that kind.
 */
export function systemValues(id: PaletteId, sc: SystemColors | null): Record<string, string> {
  const out: Record<string, string> = {};
  if (!sc) return out;
  const set = (keys: string[], v: string) => v && keys.forEach((k) => (out[k] = v));
  if (id === 'system-light-hc' || id === 'system-dark-hc') {
    if (!sc.highContrast || isDark(sc.window) !== (id === 'system-dark-hc')) return out;
    set(['background.primary', 'background.secondary', 'surface.elevated'], sc.window);
    set(['surface.default', 'surface.hover', 'surface.active'], sc.buttonFace);
    set(['brand.primary', 'brand.primaryHover', 'border.focus'], sc.highlight);
    set(['brand.onPrimary'], sc.highlightText);
    set(['brand.secondary', 'brand.secondaryHover'], sc.hotlight);
    set(['brand.onSecondary'], sc.window);
    set(['text.primary', 'text.secondary'], sc.windowText);
    set(['text.muted', 'text.disabled', 'border.subtle'], sc.grayText);
    set(['border.default'], sc.buttonText);
  } else if (id === 'system-dark' && sc.accent) {
    set(['brand.primary', 'border.focus'], sc.accentLight2);
    set(['brand.primaryHover'], sc.accentLight3);
    set(['brand.onPrimary'], '#000000');
  } else if (id === 'system-light' && sc.accent) {
    set(['brand.primary', 'border.focus'], sc.accentDark1);
    set(['brand.primaryHover'], sc.accentDark2);
    set(['brand.onPrimary'], '#FFFFFF');
  }
  return out;
}

/** The palette the designer shows: that of theme.show, with the colours the system gives for it now. */
export function shownPalette(theme: Theme): Palette {
  const base = theme[theme.show] ?? theme.light;
  const auto = systemValues(theme.show, sys.colors);
  if (!Object.keys(auto).length) return base;
  const out: Palette = { ...base };
  for (const [k, v] of Object.entries(auto)) {
    const [g, key] = k.split('.');
    out[g] = { ...out[g], [key]: v };
  }
  return out;
}

/** The groups and their colours, in order. */
export const THEME_GROUPS: { group: string; label: string; keys: string[] }[] = Object.entries(DEFAULT_THEMES.light).map(([group, colors]) => ({
  group,
  label: group === 'userdefined' ? 'User defined' : group[0].toUpperCase() + group.slice(1),
  keys: Object.keys(colors),
}));

/** primaryHover → Primary hover, extra10 → Extra 10. */
export const colorLabel = (key: string) => {
  const words = key.replace(/([a-z])([A-Z0-9])/g, '$1 $2').toLowerCase();
  return words[0].toUpperCase() + words.slice(1);
};

/** brand, primaryHover → --wgd-brand-primary-hover */
export const themeVar = (group: string, key: string) => `--wgd-${group}-${key.replace(/([a-z0-9])([A-Z])/g, '$1-$2').toLowerCase()}`;

/** All palette names for colour fields: background.primary, ... */
export const THEME_TOKENS = THEME_GROUPS.flatMap((g) => g.keys.map((k) => `${g.group}.${k}`));

const TOKEN = /^([a-z]+)\.([a-zA-Z0-9]+)$/;

/** brand.primary → var(--wgd-brand-primary); null when it is not a palette colour. */
export function themeToken(s: string): string | null {
  const m = TOKEN.exec(s.trim());
  return m && THEME_TOKENS.includes(`${m[1]}.${m[2]}`) ? `var(${themeVar(m[1], m[2])})` : null;
}

/** A theme with the default palettes, showing light (a design without a theme, as earlier designers wrote it). */
export function defaultTheme(): Theme {
  const t = { mode: 'light', show: 'light' } as Theme;
  for (const p of PALETTES) t[p.id] = structuredClone(DEFAULT_THEMES[p.id]);
  return t;
}

/** The theme of a new design: it follows the system, and the designer shows the system palette of the computer now. */
export function newTheme(): Theme {
  const t = defaultTheme();
  t.mode = 'system';
  t.show = systemPaletteNow();
  return t;
}

/** The system palette the computer the designer runs on would show now. */
export function systemPaletteNow(): PaletteId {
  const sc = sys.colors;
  if (sc && sc.highContrast) return isDark(sc.window) ? 'system-dark-hc' : 'system-light-hc';
  const dark = sc ? sc.dark : typeof matchMedia === 'function' && matchMedia('(prefers-color-scheme: dark)').matches;
  return dark ? 'system-dark' : 'system-light';
}

/** A theme from a design file: what it has, the defaults for the rest. */
export function readTheme(raw: unknown, valid: (color: string) => boolean): Theme {
  const t = defaultTheme();
  if (!raw || typeof raw !== 'object') return t;
  const r = raw as Record<string, unknown>;
  if (r.mode === 'dark' || r.mode === 'system') t.mode = r.mode;
  if (r.system === true) t.mode = 'system'; // (as an earlier designer wrote it)
  // the palette shown: the one saved, else that of the mode (with system: the one of the computer now)
  t.show = t.mode === 'system' ? systemPaletteNow() : t.mode;
  if (PALETTES.some((p) => p.id === r.show) && (t.mode === 'system') === String(r.show).startsWith('system')) t.show = r.show as PaletteId;
  for (const mode of PALETTES.map((p) => p.id)) {
    const p = r[mode] as Palette | undefined;
    if (!p || typeof p !== 'object') continue;
    for (const g of THEME_GROUPS) {
      for (const k of g.keys) {
        const c = p[g.group]?.[k];
        if (typeof c === 'string' && valid(c) && !TOKEN.test(c)) t[mode][g.group][k] = c;
      }
    }
  }
  return t;
}

/** The colour a palette name stands for, for showing it in a swatch. */
export function resolveColor(theme: Theme, value: string): string {
  const m = TOKEN.exec(value.trim());
  return m ? (shownPalette(theme)[m[1]]?.[m[2]] ?? value) : value;
}

/** The palette of a mode as CSS variables, for a style attribute. */
export const themeStyle = (theme: Theme) => {
  const p = shownPalette(theme);
  return THEME_GROUPS.flatMap((g) => g.keys.map((k) => `${themeVar(g.group, k)}:${p[g.group][k]}`)).join(';');
};
