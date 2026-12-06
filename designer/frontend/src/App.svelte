<script lang="ts">
  import { onMount } from 'svelte';
  import Canvas from './Canvas.svelte';
  import MenuEditor from './MenuEditor.svelte';
  import { menuEd, menuKey } from './menu.svelte';
  import {
    align,
    arrangeCount,
    centerInContainer,
    distribute,
    sameSize,
    setSnap,
    applyThemeColors,
    byId,
    flushEdits,
    copySelection,
    cutSelection,
    deleteSelection,
    ed,
    nudge,
    paste,
    redo,
    reorder,
    resetFonts,
    selectAll,
    setFont,
    undo,
  } from './designer.svelte';
  import { answer, ask, dlg } from './dialog.svelte';
  import { layoutOf } from './layout';
  import Inspector from './Inspector.svelte';
  import OutputPanel from './OutputPanel.svelte';
  import Palette from './Palette.svelte';
  import { setWindowTitle } from './backend';
  import { fileNew, fileOpen, openInCode, proj, restoreProject, run, save, saveAs, stop, translate } from './project.svelte';
  import Ribbon, { type Command, type Group, type Tab } from './Ribbon.svelte';
  import { LINE_STYLES, SECTIONS, perSide, sectionMode, sectionPen, setRadius, setSectionMode, setSectionPen, sharedRadius, type Mode } from './border-tools.svelte';
  import { pickerColor, resetPalette, setThemeChoice, setThemeColor } from './colors.svelte';
  import { AUTO_COLORS, PALETTES, THEME_GROUPS, THEME_TOKENS, colorLabel, shownPalette, systemPaletteNow } from './theme';
  import { FAMILIES, FONT_ROLES, MAX_SIZE, MIN_SIZE, MONO_FONT, WEIGHTS } from './fonts';

  /** The width of the controls of the Fonts tab: all ten fonts fit next to each other on a screen 1920 pixels wide. */
  const FONT_CONTROL = 136;

  const WEIGHT_NAMES: Record<number, string> = { 300: 'light', 400: 'normal', 500: 'medium', 600: 'semibold', 700: 'bold', 800: 'extra bold' };

  const hasSel = $derived(ed.selection.length > 0);
  const multi = $derived(ed.selection.length > 1);
  /** How many selected items the Arrange commands work on: placed freely (not by a FlexBox, GridBox or Pages), in one container. */
  const arranged = $derived(ed.selection.length ? arrangeCount() : 0);
  const FREE_ONLY = 'Only for items placed at their own Left and Top, not for the items of a FlexBox, GridBox or Pages.';
  const title = $derived(`${proj.name || 'New design'}${ed.dirty ? ' *' : ''}`);
  // The bar of the window (with its minimize and maximize buttons) shows the full path of the design file.
  $effect(() => setWindowTitle(`${proj.file || 'New design (not saved yet)'}${ed.dirty ? ' *' : ''} - cgr GUI Designer`));

  onMount(restoreProject);

  const about = () =>
    ask(
      'About cgr GUI Designer',
      'A drag-and-drop GUI designer for cgr desktop apps, built with cgr.\n\n' +
        'Pick a container or widget in the components panel and click on the GUI to place it. Containers such as FlexBox lay out the controls you put in them. Set properties and event handlers in the object inspector.\n\nA design belongs to a cgr app project. New creates a complete project, Open opens one, Save stores the design in it (<app name>.gui) and generates its code, and Save As copies the project to a new folder with a new name. Write the handlers in VS Code and run or build the project from the Project tab.',
    );

  const runCommand = $derived<Command>(
    proj.running
      ? { label: 'Stop', icon: 'stop', action: stop, hint: `Stop cgrc app ${proj.running}`, shortcut: 'Shift+F5', large: true, active: true }
      : { label: 'Run', icon: 'run', action: () => run('dev'), hint: 'Save, then run the project with "cgrc app dev"', shortcut: 'F5', large: true },
  );

  const tabs = $derived<Tab[]>([
    {
      label: 'File',
      groups: [
        {
          label: 'cgr project',
          commands: [
            { label: 'New', icon: 'new', action: fileNew, hint: 'Create a new cgr app project', shortcut: 'Ctrl+N', large: true },
            { label: 'Open', icon: 'open', action: fileOpen, hint: 'Open a cgr app project', shortcut: 'Ctrl+O', large: true },
            { label: 'Save', icon: 'save', action: save, hint: 'Save the design in the project and generate its code', shortcut: 'Ctrl+S', large: true, primary: ed.dirty },
            { label: 'Save As', icon: 'saveAs', action: saveAs, hint: 'Copy the project to a new folder with a new name, with its code, and save the design there', shortcut: 'Ctrl+Shift+S', large: true },
          ],
        },
        { label: 'Help', commands: [{ label: 'About', icon: 'about', action: about, large: true }] },
      ],
    },
    {
      label: 'Home',
      groups: [
        {
          label: 'Clipboard',
          commands: [
            { label: 'Paste', icon: 'paste', action: paste, hint: 'Paste into the selected container, or next to the original', shortcut: 'Ctrl+V', large: true },
            { label: 'Cut', icon: 'cut', action: cutSelection, shortcut: 'Ctrl+X', disabled: !hasSel },
            { label: 'Copy', icon: 'copy', action: copySelection, shortcut: 'Ctrl+C', disabled: !hasSel },
            { label: 'Delete', icon: 'delete', action: deleteSelection, shortcut: 'Del', disabled: !hasSel },
          ],
        },
        {
          label: 'History',
          commands: [
            { label: 'Undo', icon: 'undo', action: undo, shortcut: 'Ctrl+Z', disabled: !ed.canUndo, large: true },
            { label: 'Redo', icon: 'redo', action: redo, shortcut: 'Ctrl+Y', disabled: !ed.canRedo, large: true },
          ],
        },
        {
          label: 'Arrange',
          commands: [
            { label: 'Align left', icon: 'alignLeft', action: () => align('left'), hint: `Align left edges to the item selected first. ${FREE_ONLY} More on the Arrange tab`, disabled: arranged < 2 },
            { label: 'Align right', icon: 'alignRight', action: () => align('right'), hint: `Align right edges to the item selected first. ${FREE_ONLY} More on the Arrange tab`, disabled: arranged < 2 },
            { label: 'Align top', icon: 'alignTop', action: () => align('top'), hint: `Align tops to the item selected first. ${FREE_ONLY} More on the Arrange tab`, disabled: arranged < 2 },
            { label: 'Align bottom', icon: 'alignBottom', action: () => align('bottom'), hint: `Align bottoms to the item selected first. ${FREE_ONLY} More on the Arrange tab`, disabled: arranged < 2 },
            { label: 'To front', icon: 'front', action: () => reorder(true), hint: 'Bring to front; in a FlexBox or GridBox, move to the end', disabled: !hasSel },
            { label: 'To back', icon: 'back', action: () => reorder(false), hint: 'Send to back; in a FlexBox or GridBox, move to the start', disabled: !hasSel },
          ],
        },
        { label: 'Select', commands: [{ label: 'Select all', icon: 'selectAll', action: selectAll, shortcut: 'Ctrl+A', large: true }] },
        {
          label: 'GUI',
          commands: [
            { label: 'Preview', icon: 'preview', action: () => (ed.preview = !ed.preview), hint: 'Try the GUI with live controls', shortcut: 'F9', active: ed.preview, large: true },
            runCommand,
          ],
        },
      ],
    },
    {
      // Lining up items placed at their own Left and Top: never the items of a FlexBox, GridBox or Pages.
      label: 'Arrange',
      groups: [
        {
          label: 'Align',
          commands: [
            { label: 'Left', icon: 'alignLeft', action: () => align('left'), hint: `Align the left edges to the item selected first. ${FREE_ONLY}`, disabled: arranged < 2 },
            { label: 'Center', icon: 'alignCenter', action: () => align('center'), hint: `Centre across on the item selected first. ${FREE_ONLY}`, disabled: arranged < 2 },
            { label: 'Right', icon: 'alignRight', action: () => align('right'), hint: `Align the right edges to the item selected first. ${FREE_ONLY}`, disabled: arranged < 2 },
            { label: 'Top', icon: 'alignTop', action: () => align('top'), hint: `Align the tops to the item selected first. ${FREE_ONLY}`, disabled: arranged < 2 },
            { label: 'Middle', icon: 'alignMiddle', action: () => align('middle'), hint: `Centre up and down on the item selected first. ${FREE_ONLY}`, disabled: arranged < 2 },
            { label: 'Bottom', icon: 'alignBottom', action: () => align('bottom'), hint: `Align the bottoms to the item selected first. ${FREE_ONLY}`, disabled: arranged < 2 },
          ],
        },
        {
          label: 'Size',
          commands: [
            { label: 'Same width', icon: 'sameWidth', action: () => sameSize('width'), hint: `Give the selected items the width of the item selected first. ${FREE_ONLY}`, disabled: arranged < 2 },
            { label: 'Same height', icon: 'sameHeight', action: () => sameSize('height'), hint: `Give the selected items the height of the item selected first. ${FREE_ONLY}`, disabled: arranged < 2 },
            { label: 'Same size', icon: 'sameSize', action: () => sameSize('both'), hint: `Give the selected items the width and height of the item selected first. ${FREE_ONLY}`, disabled: arranged < 2 },
          ],
        },
        {
          label: 'Spacing',
          commands: [
            { label: 'Space across', icon: 'distributeH', action: () => distribute('h'), hint: `Space three or more items evenly from left to right: the outer two stay where they are. ${FREE_ONLY}`, disabled: arranged < 3 },
            { label: 'Space down', icon: 'distributeV', action: () => distribute('v'), hint: `Space three or more items evenly from top to bottom: the outer two stay where they are. ${FREE_ONLY}`, disabled: arranged < 3 },
          ],
        },
        {
          label: 'In container',
          commands: [
            { label: 'Center across', icon: 'centerH', action: () => centerInContainer('h'), hint: `Centre the selection (as one block) from left to right in its container or the GUI. ${FREE_ONLY}`, disabled: arranged < 1 },
            { label: 'Center down', icon: 'centerV', action: () => centerInContainer('v'), hint: `Centre the selection (as one block) from top to bottom in its container or the GUI. ${FREE_ONLY}`, disabled: arranged < 1 },
          ],
        },
        {
          label: 'Order',
          commands: [
            { label: 'To front', icon: 'front', action: () => reorder(true), hint: 'Bring to front; in a FlexBox or GridBox, move to the end', disabled: !hasSel },
            { label: 'To back', icon: 'back', action: () => reorder(false), hint: 'Send to back; in a FlexBox or GridBox, move to the start', disabled: !hasSel },
          ],
        },
        {
          label: 'Dragging',
          commands: [
            {
              label: 'Snap', icon: 'snap', action: () => setSnap(!ed.snap), active: ed.snap, large: true,
              hint: 'While dragging or resizing, snap the edges and centre of an item to those of the items next to it and of its container, with guide lines. Hold Alt to drag without snapping',
            },
          ],
        },
      ],
    },
    {
      label: 'Project',
      groups: [
        {
          label: 'Run',
          commands: [
            runCommand,
            { label: 'Build', icon: 'build', action: () => run('build'), hint: 'Save, then build the project with "cgrc app build"', shortcut: 'Ctrl+B', disabled: proj.running !== '', large: true },
            { label: 'Output', icon: 'output', action: () => (proj.showOutput = !proj.showOutput), hint: 'Show or hide the output of Run and Build', active: proj.showOutput, large: true },
          ],
        },
        {
          label: 'Code',
          commands: [{ label: 'VS Code', icon: 'code', action: openInCode, hint: 'Open the project in VS Code', large: true }],
        },
        {
          label: 'Languages',
          commands: [
            {
              label: 'Translate', icon: 'translate', action: () => void translate(), large: true,
              hint: 'Write translations/<language>.txt with every text of the app (design, menu bar, code) to translate, keeping the translations it has, and open it in VS Code',
            },
            {
              label: 'Run in', icon: 'language', action: () => {},
              hint: 'The language Run starts the app in (CGR_LANG): one the project has translations for, or that of the system',
              control: {
                type: 'select', value: proj.language,
                options: [{ value: '', label: '(system)' }, ...[...new Set(['en', ...proj.languages])].map((l) => ({ value: l, label: l }))],
                onchange: (v) => (proj.language = v),
              },
            },
          ],
        },
      ],
    },
    {
      label: 'View',
      groups: [
        {
          label: 'Panels',
          commands: [
            { label: 'Components', icon: 'panelLeft', action: () => (ed.showPalette = !ed.showPalette), hint: 'Show or hide the components panel', active: ed.showPalette, large: true },
            { label: 'Properties', icon: 'panelRight', action: () => (ed.showInspector = !ed.showInspector), hint: 'Show or hide the object tree and inspector', active: ed.showInspector, large: true },
          ],
        },
        {
          label: 'GUI',
          commands: [{ label: 'Preview', icon: 'preview', action: () => (ed.preview = !ed.preview), hint: 'Try the GUI with live controls', shortcut: 'F9', active: ed.preview, large: true }],
        },
      ],
    },
    {
      // The colour theme of the GUI: which palette it shows, and its colours.
      label: 'Colors',
      groups: [
        {
          label: 'Theme',
          commands: [
            {
              label: 'Theme', icon: 'theme', action: () => {},
              hint: ed.doc.theme.mode === 'system'
                ? `The palette shown and edited here. The GUI follows the system: it shows the system palette that fits (now: ${PALETTES.find((p) => p.id === systemPaletteNow())?.label}), with the colours the system gives (greyed out here)`
                : 'The palette the GUI shows, in the designer and when it runs. A system palette lets the GUI follow the theme of the system',
              control: {
                type: 'select', value: ed.doc.theme.show,
                options: PALETTES.map((p) => ({ value: p.id, label: p.label })),
                onchange: (v) => setThemeChoice(v),
              },
            },
            { label: 'Reset colors', icon: 'reset', action: resetPalette, hint: `Put the default colours back in the ${PALETTES.find((p) => p.id === ed.doc.theme.show)?.label} palette` },
            {
              label: 'Apply to items', icon: 'penColor',
              action: () => {
                const n = applyThemeColors();
                ed.status = n ? `Gave ${n} item(s) the theme colours` : 'The items already have the theme colours';
              },
              hint: hasSel
                ? 'Give the selected items the theme colours of a new item (text, fill, border), by name, so they follow the theme'
                : 'Give all items, and the GUI its background, the theme colours of a new item (text, fill, border), by name, so they follow the theme',
            },
          ],
        },
        ...THEME_GROUPS.map((g) => ({
          label: g.label,
          commands: g.keys.map((k): Command => {
            const value = shownPalette(ed.doc.theme)[g.group][k];
            const auto = AUTO_COLORS[ed.doc.theme.show].includes(`${g.group}.${k}`);
            return {
              label: colorLabel(k),
              action: () => {},
              disabled: auto,
              hint: auto
                ? `${g.group}.${k}: ${value}, given by the system (${ed.doc.theme.show.endsWith('-hc') ? 'the colours of high contrast' : 'the accent colour'}); where the system has none, this colour. Use it in a colour property as ${g.group}.${k}`
                : `${g.group}.${k}: ${value}. Use it in a colour property as ${g.group}.${k}`,
              control: { type: 'color', value: pickerColor(value), onchange: (v) => setThemeColor(g.group, k, v) },
            };
          }),
        })),
      ],
    },
    {
      // The fonts of the GUI: a named text style per role (body, input, ...), each a family, size and weight. Items
      // take them by role; the Font property of an item or container names one.
      label: 'Fonts',
      groups: [
        {
          label: 'Fonts',
          commands: [
            { label: 'Reset fonts', icon: 'reset', action: resetFonts, hint: 'Put the default fonts back', large: true },
          ],
        },
        ...FONT_ROLES.map((r) => {
          const f = ed.doc.fonts[r.name];
          const set = (key: 'family' | 'size' | 'weight') => (v: string) => {
            const error = setFont(r.name, key, key === 'family' ? v : Number(v));
            if (error) void ask('Invalid font family', error);
          };
          return {
            label: r.name,
            commands: [
              {
                label: 'Family', short: '', action: () => {}, width: FONT_CONTROL,
                hint: `${r.name}: ${r.use}. Its family, as in CSS${r.name === 'body' ? '' : '; empty: the family of body'}. Use it in the Font property of an item as ${r.name}`,
                control: { type: 'text', value: f.family, placeholder: r.name === 'body' ? '' : '(as body)', suggestions: FAMILIES.map((v) => ({ value: v, label: v === MONO_FONT ? 'Monospace' : v.split(',')[0].replace(/"/g, '') })), onchange: set('family') },
              },
              {
                label: 'Size', short: '', action: () => {}, width: FONT_CONTROL, hint: `${r.name}: the size in pixels, ${MIN_SIZE} to ${MAX_SIZE}`,
                control: { type: 'number', value: f.size, min: MIN_SIZE, max: MAX_SIZE, unit: 'px', onchange: (v: number) => set('size')(String(v)) },
              },
              {
                label: 'Weight', short: '', action: () => {}, width: FONT_CONTROL, hint: `${r.name}: the weight`,
                control: { type: 'select', value: String(f.weight), options: WEIGHTS.map((n) => ({ value: String(n), label: WEIGHT_NAMES[n] ?? String(n) })), onchange: set('weight') },
              },
            ],
          } satisfies Group;
        }),
      ],
    },
    {
      // Borders: a section for all sides and one per side, each No border,
      // Default or Adjusted with its own width, style and colour.
      label: 'Borders',
      groups: [
        ...SECTIONS.map((section) => {
          const name = section === 'all' ? 'All' : section[0].toUpperCase() + section.slice(1);
          const mode = sectionMode(section);
          const pen = sectionPen(section);
          // All and the sides rule each other out: the sides work when All is on Per side.
          const usable = hasSel && (section === 'all' ? true : perSide());
          const off = !usable || mode !== 'adjusted';
          const widths = [...new Set([1, 2, 3, 4, 6, 8, pen.width])].sort((a, b) => a - b);
          return {
            label: name,
            commands: [
              {
                label: `${name} border`, action: () => {}, large: true, disabled: !usable,
                hint: section === 'all'
                  ? 'The border on all sides. Default: the border the item has of itself. Per side: set each side in its own section.'
                  : `The ${section} border, when All is on Per side. Default: the item's own border on this side.`,
                control: {
                  type: 'radio', value: mode,
                  options: [
                    { value: 'none', label: 'No border' }, { value: 'default', label: 'Default' }, { value: 'adjusted', label: 'Adjusted' },
                    ...(section === 'all' ? [{ value: 'perside', label: 'Per side' }] : []),
                  ],
                  onchange: (v) => setSectionMode(section, v as Mode),
                },
              },
              {
                label: `${name} style`, short: '', icon: 'lineStyle', action: () => {}, disabled: off, hint: `${name}: line style`,
                control: { type: 'select', value: pen.style, options: LINE_STYLES.map((s) => ({ value: s, label: s })), onchange: (v) => setSectionPen(section, { style: v }) },
              },
              {
                label: `${name} width`, short: '', icon: 'lineWidth', action: () => {}, disabled: off, hint: `${name}: line width`,
                control: { type: 'select', value: String(pen.width), options: widths.map((n) => ({ value: String(n), label: `${n} px` })), onchange: (v) => setSectionPen(section, { width: Number(v) }) },
              },
              {
                label: `${name} color`, short: '', icon: 'penColor', action: () => {}, disabled: off, hint: `${name}: line colour (a palette colour follows the theme)`,
                control: { type: 'named-color', value: pen.color, onchange: (v) => setSectionPen(section, { color: v }) },
              },
            ] as Command[],
          };
        }),
        {
          label: 'Corners',
          commands: [
            {
              label: 'Radius', short: '', icon: 'corner', action: () => {}, hint: 'Radius: round the corners of the selected items', disabled: !hasSel,
              control: {
                type: 'select', value: sharedRadius(),
                options: [{ value: '', label: '(default)' }, ...['0', '2', '4', '6', '8', '12', '16', '24'].map((n) => ({ value: n, label: `${n} px` })), { value: '50%', label: '50% (round)' }],
                onchange: setRadius,
              },
            },
          ],
        },
      ],
    },
  ]);

  /**
   * Whether keys belong to the field that has the focus: text fields and
   * drop-downs. A radio button, tick box or colour box leaves them to the
   * designer, so Ctrl+Z after choosing one still undoes.
   */
  function typingIn(el: HTMLElement): boolean {
    if (el.closest('textarea, select, [contenteditable="true"]')) return true;
    const input = el.closest('input');
    return !!input && !['radio', 'checkbox', 'range', 'color', 'button', 'submit'].includes(input.type);
  }

  function onKey(e: KeyboardEvent) {
    if (menuEd.open && !dlg.open) {
      // Undo and redo also while the menu editor is open (not in a text field, which has its own).
      const z = (e.ctrlKey || e.metaKey) && ['z', 'y'].includes(e.key.toLowerCase()) && !typingIn(e.target as HTMLElement);
      if (z) return e.preventDefault(), e.key.toLowerCase() === 'y' || e.shiftKey ? redo() : undo();
      return menuKey(e, typingIn(e.target as HTMLElement));
    }
    if (dlg.open) {
      if (e.key === 'Escape') answer(dlg.buttons.includes('Cancel') ? 'Cancel' : dlg.buttons[dlg.buttons.length - 1]);
      return;
    }
    const mod = e.ctrlKey || e.metaKey;
    const key = e.key.toLowerCase();
    const handled = () => e.preventDefault();

    // File and run shortcuts work everywhere, also while typing in the
    // inspector: first commit what is being typed, so it is saved too.
    if ((mod && ['s', 'o', 'n', 'b'].includes(key)) || e.key === 'F5' || e.key === 'F9') flushEdits();
    if (mod && key === 's') return handled(), void (e.shiftKey ? saveAs() : save());
    if (mod && key === 'o') return handled(), void fileOpen();
    if (mod && key === 'n') return handled(), void fileNew();
    if (e.key === 'F9') return handled(), void (ed.preview = !ed.preview);
    if (e.key === 'F5') return handled(), void (e.shiftKey ? stop() : run('dev'));
    if (mod && key === 'b') return handled(), void run('build');
    // Esc leaves the preview even while typing in one of its controls.
    if (e.key === 'Escape' && ed.preview) return void (ed.preview = false);

    // Everything else belongs to the text field when one has the focus.
    if (typingIn(e.target as HTMLElement)) return;
    // A radio button or tick box keeps the keys it uses itself: the arrows
    // choose another radio button, and Delete must not delete the item.
    if ((e.target as HTMLElement).matches?.('input[type=radio], input[type=checkbox]') && /^(Arrow|Delete$|Backspace$| $)/.test(e.key)) return;
    if (e.key === 'Escape') {
      if (ed.tool) ed.tool = null;
      else ed.selection = [];
      return;
    }
    if (ed.preview) return;

    if (mod && key === 'z') return handled(), e.shiftKey ? redo() : undo();
    if (mod && key === 'y') return handled(), redo();
    if (mod && key === 'c') return handled(), void copySelection();
    if (mod && key === 'x') return handled(), cutSelection();
    if (mod && key === 'v') return handled(), paste();
    if (mod && key === 'a') return handled(), selectAll();
    if (e.key === 'Delete' || e.key === 'Backspace') return handled(), deleteSelection();

    const arrows: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };
    const dir = arrows[e.key];
    if (dir && hasSel) {
      handled();
      // Arrows move by one pixel, Ctrl+arrows by ten, Shift+arrows resize.
      const step = mod ? 10 : 1;
      nudge(dir[0] * step, dir[1] * step, e.shiftKey);
    }
  }

  const sel = $derived(ed.selection.length === 1 ? ed.doc.widgets.find((w) => w.id === ed.selection[0]) : undefined);
</script>

<svelte:window onkeydown={onKey} />

<div class="app">
  <Ribbon {tabs} {title} />

  <div class="main">
    {#if ed.showPalette}<aside class="left" class:off={ed.preview} class:compact={ed.compactPalette}><Palette /></aside>{/if}
    <div class="centre">
      <Canvas />
      {#if proj.showOutput}<OutputPanel />{/if}
    </div>
    {#if ed.showInspector}<aside class="right" class:off={ed.preview}><Inspector /></aside>{/if}
  </div>

  <div class="statusbar">
    <span class="cell grow" data-testid="status">{ed.preview ? 'Preview: the controls are live. Press Esc or F9 to return to the designer.' : ed.tool ? `Click on the GUI or in a container to place a ${ed.tool}. Esc cancels.` : ed.status}</span>
    <span class="cell">{sel ? `${sel.name}  ${layoutOf(byId(sel.parent)) === 'free' ? `${sel.left}, ${sel.top}  ` : ''}${sel.width} × ${sel.height}` : multi ? `${ed.selection.length} selected` : `${ed.doc.gui.width} × ${ed.doc.gui.height}`}</span>
  </div>
</div>

<!-- Palette names, suggested in every colour field. -->
<datalist id="wgd-theme-colors">
  {#each THEME_TOKENS as t}<option value={t}></option>{/each}
</datalist>

{#if menuEd.open}<MenuEditor />{/if}

{#if dlg.open}
  <div class="overlay">
    <div class="dialog" role="dialog" aria-label={dlg.title}>
      <div class="dialog-title">{dlg.title}</div>
      <p>{dlg.text}</p>
      {#if dlg.input !== null}
        <!-- svelte-ignore a11y_autofocus -->
        <input class="dialog-input" type="text" bind:value={dlg.input} autofocus onkeydown={(e) => e.key === 'Enter' && answer(dlg.buttons[0])} />
      {/if}
      <div class="dialog-buttons">
        {#each dlg.buttons as b, i}
          <!-- svelte-ignore a11y_autofocus -->
          <button autofocus={i === 0 && dlg.input === null} onclick={() => answer(b)}>{b}</button>
        {/each}
      </div>
    </div>
  </div>
{/if}
