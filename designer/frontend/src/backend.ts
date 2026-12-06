// Bridge to the cgr backend (main.cgr). Inside the app the methods of App are
// on window.App (bound with w.bindAll), and events come through window.cgr. A
// design always lives in a project on disk, so outside the app (npm run dev in
// a browser) you can design but not save.

export interface ProjectInfo {
  dir: string;
  name: string;
  /** The full path of the design file (<name>.gui), as the system writes it. */
  file: string;
  /** The stored design, '' if the project has none yet. */
  gui: string;
}

interface CgrApp {
  newProject(): Promise<ProjectInfo>;
  openProject(): Promise<ProjectInfo>;
  openProjectAt(dir: string): Promise<ProjectInfo>;
  saveProject(dir: string, content: string): Promise<string[] | null>;
  saveProjectAs(dir: string): Promise<ProjectInfo>;
  openInCode(dir: string, file: string, line: number): Promise<boolean>;
  goToHandler(dir: string, method: string): Promise<boolean>;
  runApp(dir: string, mode: string, language: string): Promise<boolean>;
  languages(dir: string): Promise<string[]>;
  translations(dir: string, language: string): Promise<Translations>;
  stop(): Promise<null>;
  setTitle(title: string): Promise<boolean>;
  iconOf(dir: string): Promise<string>;
  chooseIcon(dir: string): Promise<string[]>;
  systemColors(): Promise<SystemColors>;
}

/** A translation table written by Translate (backend.cgr: Translations). */
export interface Translations {
  /** The full path of translations/<language>.txt. */
  file: string;
  /** The texts of the program, and how many have no translation yet. */
  count: number;
  missing: number;
}

/** The colours of the system (webview.SystemColors): "#rrggbb", or "" where the system has none. */
export interface SystemColors {
  dark: boolean;
  highContrast: boolean;
  accent: string;
  accentLight1: string;
  accentLight2: string;
  accentLight3: string;
  accentDark1: string;
  accentDark2: string;
  accentDark3: string;
  window: string;
  windowText: string;
  buttonFace: string;
  buttonText: string;
  highlight: string;
  highlightText: string;
  grayText: string;
  hotlight: string;
}

/** The colours of the system now; null outside the app. */
export const systemColors = async (): Promise<SystemColors | null> => (app() ? await desktop().systemColors() : null);

/** Calls f with the new colours whenever the system changes them (inside the app). */
export function onSystemColors(f: (c: SystemColors) => void) {
  const cgr = (window as any).cgr;
  if (cgr && typeof cgr.on === 'function') cgr.on('designer:syscolors', (c: SystemColors) => f(c));
}

const app = (): CgrApp | undefined => (window as any).App;

export const inApp = () => app() !== undefined;

function desktop(): CgrApp {
  const a = app();
  if (!a) throw new Error('This needs the desktop app, because projects live on disk. Start the designer with "cgrc app dev" or build it with "cgrc app build".');
  return a;
}

/** Asks where to create a new project and creates it. Returns null when the user cancels. */
export async function newProject(): Promise<ProjectInfo | null> {
  const r = await desktop().newProject();
  return r.dir ? r : null;
}

/** Asks for a project folder and opens it. Returns null when the user cancels. */
export async function openProject(): Promise<ProjectInfo | null> {
  const r = await desktop().openProject();
  return r.dir ? r : null;
}

/**
 * Asks for a new place and name, and copies the project at dir there (with its code); '' creates a new project
 * instead. Returns null when the user cancels.
 */
export async function saveProjectAs(dir: string): Promise<ProjectInfo | null> {
  const r = await desktop().saveProjectAs(dir);
  return r.dir ? r : null;
}

export const openProjectAt = (dir: string) => desktop().openProjectAt(dir);

/** Stores the design in the project and generates its code. Returns the files written. */
export const saveProject = async (dir: string, content: string) => (await desktop().saveProject(dir, content)) ?? [];

export const openInCode = async (dir: string, file = '', line = 0) => void (await desktop().openInCode(dir, file, line));
export const goToHandler = async (dir: string, method: string) => void (await desktop().goToHandler(dir, method));
export const run = async (dir: string, mode: 'dev' | 'build', language = '') => void (await desktop().runApp(dir, mode, language));
/** The languages the project at dir has translations for; none outside the app. */
export const languages = async (dir: string) => (app() && dir ? await desktop().languages(dir) : []);
/** Writes translations/<language>.txt in the project at dir with every text of the program. */
export const translations = (dir: string, language: string) => desktop().translations(dir, language);
export const stop = async () => void (await desktop().stop());

/** The icon of the project at dir (appicon.png) as a data: URL, '' if it has none or outside the app. */
export const iconOf = async (dir: string) => (app() && dir ? await desktop().iconOf(dir) : '');

/**
 * Lets the user choose a PNG image as the icon of the project at dir. Returns
 * the new icon as a data: URL and a note for the user, or null when cancelled.
 */
export async function chooseIcon(dir: string): Promise<{ icon: string; note: string } | null> {
  const [icon, note] = await desktop().chooseIcon(dir);
  return icon ? { icon, note } : null;
}

/** Sets the title in the bar of the window. Does nothing outside the app. */
export function setWindowTitle(title: string) {
  document.title = title;
  void app()?.setTitle(title).catch(() => {});
}

/** Subscribes to an event sent by the cgr side. Does nothing outside the app. */
export function onEvent(name: string, handler: (data: string) => void) {
  (window as any).cgr?.on?.(name, handler);
}
