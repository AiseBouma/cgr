// The cgr app project the design belongs to. New creates a project, Open
// opens one, Save stores the design in it (<app name>.gui) and generates its
// code. Also: opening code in VS Code and running "cgrc app dev" / "build".
import * as backend from './backend';
import { docText, ed, loadDoc, newDoc, setHandler } from './designer.svelte';
import { ask, askText } from './dialog.svelte';
import { setMenuHandler } from './menu.svelte';
import type { MenuEntry, Widget } from './types';
import { defaultHandler } from './widgets';

const LAST_PROJECT = 'wfd.lastProject';
const MAX_LINES = 2000;

export const proj = $state({
  dir: '',
  name: '',
  /** The full path of the design file. */
  file: '',
  /** The icon of the project (its appicon.png) as a data: URL, '' if it has none. */
  icon: '',
  /** The project had no design when it was opened: it was not made by the designer. */
  unwired: false,
  /** The cgrc app command in progress, '' when none. */
  running: '' as '' | 'dev' | 'build',
  output: [] as string[],
  showOutput: false,
  /** The languages the project has translations for (translations/<language>.txt). */
  languages: [] as string[],
  /** The language Run starts the app in ('' for that of the system); not part of the design. */
  language: '',
});

const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));

function setProject(info: backend.ProjectInfo) {
  proj.dir = info.dir;
  proj.name = info.name;
  proj.file = info.file;
  proj.unwired = false;
  proj.icon = '';
  backend.iconOf(info.dir).then((icon) => {
    if (proj.dir === info.dir) proj.icon = icon;
  }, () => {});
  proj.language = '';
  void loadLanguages();
  try {
    localStorage.setItem(LAST_PROJECT, info.dir);
  } catch {
    // No storage: the project is just not remembered.
  }
}

/** Shows the design of an opened project, or an empty GUI if it has none. */
function showProject(info: backend.ProjectInfo) {
  setProject(info);
  if (info.gui) {
    loadDoc(info.gui, info.dir);
    ed.status = `Opened project ${info.name}`;
  } else {
    newDoc();
    proj.unwired = true;
    ed.status = `Opened project ${info.name}. It has no design yet: Save adds one.`;
  }
}

/** Asks about unsaved changes. Returns false if the user wants to stay. */
async function mayDiscard(): Promise<boolean> {
  if (!ed.dirty) return true;
  const choice = await ask('Unsaved changes', `Save changes to ${proj.name || 'the new design'}?`, ['Save', "Don't save", 'Cancel']);
  if (choice === 'Save') return save();
  return choice === "Don't save";
}

/** New: creates a complete cgr app project with an empty GUI in it. */
export async function fileNew() {
  if (!(await mayDiscard())) return;
  try {
    const info = await backend.newProject();
    if (!info) return;
    setProject(info);
    newDoc();
    ed.doc.gui.caption = info.name;
    // Save at once: the project is complete and runnable from the start.
    if (await save()) ed.status = `Created project ${info.name} in ${info.dir}`;
  } catch (e) {
    await ask('Could not create the project', errorText(e));
  }
}

/** Open: opens a cgr app project and the design stored in it. */
export async function fileOpen() {
  if (!(await mayDiscard())) return;
  try {
    const info = await backend.openProject();
    if (info) showProject(info);
  } catch (e) {
    await ask('Could not open the project', errorText(e));
  }
}

/**
 * Save: stores the design in the project and generates its code. A design
 * that has no project yet gets a new one first. Returns false if nothing
 * was saved.
 */
export async function save(): Promise<boolean> {
  try {
    if (!proj.dir) {
      const info = await backend.newProject();
      if (!info) return false;
      setProject(info);
    }
    const files = await backend.saveProject(proj.dir, docText());
    ed.dirty = false;
    ed.status = `Saved ${files[0] ?? proj.name} and generated the code`;
    if (proj.unwired) {
      proj.unwired = false;
      await ask(
        'The design is now part of this project',
        `Written to ${proj.dir}:\n\n${files.map((f) => '  ' + f).join('\n')}\n\n` +
          `This project was not created by the designer, so connect the GUI once:\n` +
          `1. In main.cgr: import "gui", and after opening the window:\n` +
          `   g := gui.new(gui.App{w: w}) and g.attach(w) before w.loadAsset (or w.navigate).\n` +
          `2. In the frontend: import { mount } from './gui.js' and call mount('#app').\n` +
          `3. Write the handlers in gui/handlers.cgr.`,
      );
    }
    return true;
  } catch (e) {
    await ask('Could not save', errorText(e));
    return false;
  }
}

/**
 * Save As: copies the project to a new folder with a new name (the handlers and other code too), switches to the
 * copy and saves the design in it. The original stays as it was last saved.
 */
export async function saveAs(): Promise<boolean> {
  try {
    const info = await backend.saveProjectAs(proj.dir);
    if (!info) return false;
    const from = proj.dir;
    setProject(info);
    if (!(await save())) return false;
    ed.status = from ? `Saved as ${info.name} in ${info.dir}` : `Created project ${info.name} in ${info.dir}`;
    return true;
  } catch (e) {
    await ask('Could not save as', errorText(e));
    return false;
  }
}

/**
 * The Icon of the GUI: lets the user choose a PNG image, which becomes the
 * project's appicon.png: the icon of the window, and of the built program.
 */
export async function chooseIcon() {
  if (!(await saved('give it an icon'))) return;
  try {
    const r = await backend.chooseIcon(proj.dir);
    if (!r) return;
    // A project without an icon before gets the code that shows it at the next save.
    if (!proj.icon) ed.dirty = true;
    proj.icon = r.icon;
    ed.status = `The icon of ${proj.name} is now its appicon.png`;
    if (r.note) await ask('New icon', r.note + '.');
  } catch (e) {
    await ask('Could not change the icon', errorText(e));
  }
}

/** Reopens the project of the previous session, if it still exists. */
export async function restoreProject() {
  if (!backend.inApp()) return;
  let dir: string | null = null;
  try {
    dir = localStorage.getItem(LAST_PROJECT);
    if (dir) showProject(await backend.openProjectAt(dir));
  } catch {
    // Moved or deleted since last time: start empty.
    try {
      localStorage.removeItem(LAST_PROJECT);
    } catch {
      // Nothing was stored.
    }
  }
}

/**
 * Makes sure the project on disk has the current design and code. `what`
 * completes "…first to <what>". With `always`, saves even when nothing
 * changed, so the generated code is rewritten.
 */
async function saved(what: string, always = false): Promise<boolean> {
  if (proj.dir && !ed.dirty && !always) return true;
  if (!proj.dir) {
    const choice = await ask('No project yet', `Save the design as a cgr app project first to ${what}.`, ['Create project', 'Cancel']);
    if (choice !== 'Create project') return false;
  }
  return save();
}

/** Saves and generates the code, then shows the project in VS Code. */
export async function openInCode() {
  if (!(await saved('open it in VS Code', true))) return;
  try {
    await backend.openInCode(proj.dir);
    ed.status = `Generated the code and opened ${proj.name} in VS Code`;
  } catch (e) {
    await ask('Could not open VS Code', errorText(e));
  }
}

/**
 * Opens the handler of an event (a method of GUI in gui/handlers.cgr) in VS Code. Names the handler if the
 * event has none yet and saves first, so the method is there to open.
 */
export async function goToHandler(w: Widget, event: string) {
  if (!w.events[event]) {
    const error = setHandler(w, event, defaultHandler(w.name, event));
    if (error) return void (await ask('Invalid handler name', error));
  }
  if (!(await saved(`write ${w.events[event]} in VS Code`, true))) return;
  try {
    await backend.goToHandler(proj.dir, w.events[event]);
    ed.status = `Opened ${w.events[event]} in VS Code`;
  } catch (e) {
    await ask('Could not open the handler', errorText(e));
  }
}

/** Opens the handler of a menu command in VS Code; a command without one gets <Name>Click first. */
export async function goToMenuHandler(e: MenuEntry) {
  if (!e.handler) {
    const error = setMenuHandler(e, `${e.name}Click`);
    if (error) return void (await ask('Invalid handler name', error));
  }
  if (!(await saved(`write ${e.handler} in VS Code`, true))) return;
  try {
    await backend.goToHandler(proj.dir, e.handler);
    ed.status = `Opened ${e.handler} in VS Code`;
  } catch (err) {
    await ask('Could not open the handler', errorText(err));
  }
}

/** Reads which languages the project has translations for. */
async function loadLanguages() {
  const dir = proj.dir;
  try {
    const langs = await backend.languages(dir);
    if (proj.dir === dir) proj.languages = langs;
  } catch {
    if (proj.dir === dir) proj.languages = [];
  }
}

/** A language code: two or three letters, maybe with a region (nl, de, pt_BR). */
const LANGUAGE = /^[a-z]{2,3}([_-][A-Za-z]{2,4})?$/;

/**
 * Translate: saves, then writes translations/<language>.txt with every text of the program (cgrc -strings: the
 * texts of the design, of the menu bar and of the code), keeping what is translated already, and opens it in VS Code.
 */
export async function translate() {
  const lang = await askText(
    'Translate the app',
    'The code of a language, such as nl, de or fr. The designer saves, then writes translations/<code>.txt in the project with every text of the app (of the design, the menu bar and your code); what is translated already stays. Fill in the translations there.',
    proj.language || (proj.languages.find((l) => l !== 'en') ?? ''),
    'Translate',
  );
  if (lang === null) return;
  if (!LANGUAGE.test(lang)) return void (await ask('Not a language code', `"${lang}" is not a language code. Use two letters, such as nl, de or fr (or with a region: pt_BR).`));
  if (!(await saved('translate it', true))) return;
  try {
    const r = await backend.translations(proj.dir, lang);
    await loadLanguages();
    ed.status = `translations/${lang}.txt: ${r.count} texts, ${r.missing} still to translate`;
    await backend.openInCode(proj.dir, r.file, 1);
  } catch (e) {
    await ask('Could not make the translations', errorText(e));
  }
}

function log(line: string) {
  proj.output.push(line);
  if (proj.output.length > MAX_LINES) proj.output.splice(0, proj.output.length - MAX_LINES);
}

/** Saves, then starts "cgrc app dev" or "cgrc app build" in the project. */
export async function run(mode: 'dev' | 'build') {
  if (proj.running) return void (await ask('Already running', `"cgrc app ${proj.running}" is still running. Stop it first.`));
  if (!(await saved(mode === 'dev' ? 'run it' : 'build it'))) return;
  proj.output = [];
  proj.showOutput = true;
  const lang = mode === 'dev' ? proj.language : '';
  log(`> cgrc app ${mode}    (${proj.dir})${lang ? `    in language ${lang} (CGR_LANG=${lang})` : ''}`);
  try {
    await backend.run(proj.dir, mode, lang);
    proj.running = mode;
    ed.status = mode === 'dev' ? 'Running the project' : 'Building the project';
  } catch (e) {
    log(errorText(e));
  }
}

export async function stop() {
  if (!proj.running) return;
  try {
    await backend.stop();
  } catch (e) {
    log(errorText(e));
  }
}

backend.onEvent('run:line', log);
backend.onEvent('run:exit', (summary) => {
  log(`> ${summary}`);
  ed.status = `cgrc app ${proj.running}: ${summary}`;
  proj.running = '';
});
