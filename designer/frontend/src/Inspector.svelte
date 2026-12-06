<script lang="ts">
  // Object tree and object inspector (Properties / Events), Delphi style.
  import { byId, checkpoint, ed, isContainer, isDialogType, moveInTree, toggleVisible, pageOf, possibleParents, rename, reparent, setHandler, treeList, treeMoveProblem, type TreePlace } from './designer.svelte';
  import { themeToken } from './theme';
  import { BORDER_HELP, BORDER_PROPS, BORDER_SECTIONS, BORDER_STYLES, borderCSS } from './border';
  import { ALIGNS_TEXT, LENGTH_HELP, STYLE_PROPS, cssBox, cssColor, cssGap, layoutOf, parseLength } from './layout';
  import { chooseIcon, goToHandler, proj } from './project.svelte';
  import PropEditor from './PropEditor.svelte';
  import type { PropKind, PropValue, Widget } from './types';
  /** Whether s is a day as 2026-11-25 that exists. */
  const isDay = (s: string) => {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s);
    return !!m && new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])).getDate() === Number(m[3]);
  };
  import { CHART_SAMPLES, CHECK_PROPS, COMMON_PROPS, FLEX_ITEM_PROPS, TYPES } from './widgets';
  import { checkPattern } from '../../codegen/widgets.js';

  interface Row {
    label: string;
    /** Unique within the list; the label when not given. Border rows use the CSS name. */
    id?: string;
    /** Headers this row sits under; it is hidden while one of them is collapsed. */
    under?: string[];
    /** For headers: 1 for a group, 2 for a part of one. */
    level?: number;
    /** For headers: how many properties under it are set. */
    count?: number;
    kind: PropKind;
    options?: string[];
    empty?: string;
    /** Applied while typing. */
    live?: boolean;
    /** For a colour: the palette name an empty value stands for. */
    fallback?: string;
    get: () => PropValue;
    set: (v: PropValue) => string | void;
  }

  const ROOT = '(GUI)';
  const EYE = 'M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z';
  const EYE_OFF = 'M3 3l18 18 M10.6 5.1A10 10 0 0 1 12 5c6.5 0 10 7 10 7a17 17 0 0 1-3 3.9 M6.6 6.6A17 17 0 0 0 2 12s3.5 7 10 7a10 10 0 0 0 5.4-1.6 M9.9 9.9a3 3 0 0 0 4.2 4.2';

  let tab = $state<'props' | 'events'>('props');

  const current = $derived(ed.selection.length === 1 ? ed.doc.widgets.find((w) => w.id === ed.selection[0]) : undefined);

  const size = (min: number) => (v: PropValue) => Math.max(min, Math.round(Number(v)));
  const header = (label: string, id = label, level = 1, under: string[] = [], count?: number): Row => ({
    label, id, level, under, count, kind: 'header', get: () => '', set: () => {},
  });

  // Collapsed headers. The parts of the Border group start collapsed, except All sides.
  let collapsed = $state<Record<string, boolean>>(
    Object.fromEntries(BORDER_SECTIONS.filter((s) => s !== 'All sides').map((s) => [`Border/${s}`, true])),
  );
  const hidden = (r: Row) => (r.under ?? []).some((h) => collapsed[h]);

  /** The Border group: every CSS border property, in parts. */
  function borderRows(w: Widget): Row[] {
    const isSet = (key: string) => {
      const v = w.props[key];
      return v !== undefined && v !== '' && typeof v !== 'boolean';
    };
    const rows: Row[] = [header('Border', 'Border', 1, [], BORDER_PROPS.filter((p) => isSet(p.key)).length)];
    for (const section of BORDER_SECTIONS) {
      const props = BORDER_PROPS.filter((p) => p.section === section);
      rows.push(header(section, `Border/${section}`, 2, ['Border'], props.filter((p) => isSet(p.key)).length));
      for (const p of props) {
        const kind: PropKind = p.kind === 'styles' && p.max === 1 ? 'select' : p.kind === 'colors' && p.max === 1 ? 'color' : 'length';
        rows.push({
          label: p.label,
          id: p.css,
          under: ['Border', `Border/${section}`],
          kind,
          options: kind === 'select' ? ['', ...BORDER_STYLES] : undefined,
          get: () => (typeof w.props[p.key] === 'boolean' ? '' : (w.props[p.key] ?? '')),
          set: (v) => {
            const text = String(v).trim();
            if (text && borderCSS(p, text) === null) return `"${text}" is not a valid ${p.css}. ${BORDER_HELP[p.kind]}`;
            const value: PropValue = /^-?(\d+(\.\d+)?|\.\d+)$/.test(text) ? Number(text) : text;
            if (value === (w.props[p.key] ?? '')) return;
            checkpoint();
            if (value === '') delete w.props[p.key];
            else w.props[p.key] = value;
          },
        });
      }
    }
    return rows;
  }

  function geometry(w: Widget): Row[] {
    const row = (label: string, key: 'left' | 'top' | 'width' | 'height', min: number): Row => ({
      label,
      kind: 'length',
      get: () => w[key],
      set: (v) => {
        const len = parseLength(String(v));
        if (len === null) return `"${v}" is not a ${label.toLowerCase()}. ${LENGTH_HELP}`;
        if (len === w[key]) return;
        checkpoint();
        w[key] = typeof len === 'number' ? Math.max(min, len) : len;
      },
    });
    return [row('Left', 'left', -99999), row('Top', 'top', -99999), row('Width', 'width', 4), row('Height', 'height', 4)];
  }

  /** The CSS-like rows of the Style section. */
  function styleRows(w: Widget): Row[] {
    return STYLE_PROPS.filter((p) => p.key !== 'textAlign' || ALIGNS_TEXT.includes(w.type)).map((p) => ({
      label: p.label,
      kind: p.kind === 'word' ? 'select' : p.kind === 'color' ? 'color' : 'length',
      options: p.words ? ['', ...p.words] : undefined,
      get: () => w.props[p.key] ?? '',
      set: (v) => {
        const text = String(v).trim();
        let value: PropValue = text;
        if (text && p.kind === 'length') {
          const len = parseLength(text);
          if (len === null) return `"${text}" is not a valid ${p.label.toLowerCase()}. ${LENGTH_HELP}`;
          value = len;
        } else if (text && p.kind === 'box' && cssBox(text) === null) {
          return `"${text}" is not a valid ${p.label.toLowerCase()}. Give one to four lengths, as in CSS: 8, 4px 8px, or 0 auto.`;
        } else if (text && p.kind === 'color' && cssColor(text) === null) {
          return `"${text}" is not a colour. Use a colour as in CSS: #2563eb, red, or rgb(37, 99, 235). Leave it empty for the default.`;
        }
        if (value === (w.props[p.key] ?? '')) return;
        checkpoint();
        if (value === '') delete w.props[p.key];
        else w.props[p.key] = value;
      },
    }));
  }

  const rows = $derived.by((): Row[] => {
    const w = current;
    if (w) {
      const layout = layoutOf(byId(w.parent));
      const prop = (d: { key: string; label: string; kind: PropKind; options?: string[]; empty?: string }): Row => ({
        label: d.label,
        kind: d.kind,
        options: d.options,
        empty: d.empty,
        live: d.kind === 'string' || d.kind === 'lines',
        get: () => w.props[d.key] ?? (d.kind === 'boolean' ? false : d.kind === 'number' ? 0 : ''),
        set: (v) => {
          if (d.kind === 'length' && String(v).trim() === '') {
            // Empty: not set, as in CSS.
            if (!(d.key in w.props)) return;
            checkpoint();
            delete w.props[d.key];
            return;
          }
          if (d.key === 'gap') {
            if (cssGap(String(v)) === null) return `"${v}" is not a valid gap. Give one length, or two (between rows, between columns), as in CSS: 8, or 4px 12px.`;
            v = parseLength(String(v)) ?? String(v).trim();
          } else if (d.kind === 'color' && String(v).trim() !== '' && cssColor(v) === null) {
            return `"${v}" is not a colour. Use a colour as in CSS (#dc2626, red), or a theme colour such as status.error.`;
          } else if (w.type === 'DateRange' && (d.key === 'from' || d.key === 'to')) {
            v = String(v).trim();
            if (v !== '' && !isDay(v)) return `"${v}" is not a date. Write it as 2026-11-25, or leave it empty.`;
          } else if (d.key === 'minLength' || d.key === 'maxLength') {
            const n = Number(v);
            if (!Number.isInteger(n) || n < 0) return `"${v}" is not a number of characters. Give a whole number, or 0 for no limit.`;
          } else if (d.key === 'pattern' && String(v) !== '' && checkPattern(String(v)) === null) {
            return `"${v}" is not a pattern. Write a regular expression as in JavaScript, such as [0-9]{4} ?[A-Z]{2}: it must match the whole text.`;
          } else if (d.kind === 'length') {
            const len = parseLength(String(v));
            if (len === null) return `"${v}" is not a valid ${d.label.toLowerCase()}. ${LENGTH_HELP}`;
            v = len;
          }
          if (v === w.props[d.key]) return;
          // Typing in one field is one undo step.
          checkpoint(`${w.id}.${d.key}`);
          w.props[d.key] = v;
          // A Chart that still shows sample data gets that of its new kind (a Sankey diagram needs flows, ...).
          if (w.type === 'Chart' && d.key === 'kind' && CHART_SAMPLES[String(v)]) {
            const same = (x: { labels: string; series: string }) => x.labels === String(w.props.labels ?? '') && x.series === String(w.props.series ?? '');
            if (Object.values(CHART_SAMPLES).some(same)) Object.assign(w.props, CHART_SAMPLES[String(v)]);
          }
        },
      });
      return [
        { label: 'Name', kind: 'string', get: () => w.name, set: (v) => rename(w, String(v)) },
        // A Dialog is always at the top of the design.
        ...(isDialogType(w.type) ? [] : [{
          label: 'Parent',
          kind: 'select',
          options: [ROOT, ...possibleParents(w).map((o) => o.name)],
          get: () => byId(w.parent)?.name ?? ROOT,
          set: (v) => {
            const target = ed.doc.widgets.find((o) => o.name === v)?.id ?? '';
            if (target === w.parent) return;
            checkpoint();
            reparent(w, target, 8, 8);
          },
        } as Row]),
        // Close dialog only means something for a Button in a Dialog.
        ...TYPES[w.type].props.filter((d) => d.key !== 'closes' || ['Dialog', 'Drawer'].includes(byId(pageOf(w))?.type ?? '')).map(prop),
        // Inside a FlexBox or GridBox the container places the item: no Left and Top.
        // A Splitter takes its size from its FlexBox and its Thickness.
        ...(w.type === 'Splitter' || w.type === 'Page' ? [] : geometry(w).filter((r) => (layout === 'free' && !isDialogType(w.type)) || (r.label !== 'Left' && r.label !== 'Top'))),
        ...COMMON_PROPS.map(prop),
        // The input checks: Required, Min length, ... (g.validate(), and a Button with Check input).
        ...(CHECK_PROPS[w.type]
          ? [
              header('Check', 'Check', 1, [], CHECK_PROPS[w.type]!.filter((d) => { const v = w.props[d.key]; return v !== undefined && v !== '' && v !== false && v !== 0; }).length),
              ...CHECK_PROPS[w.type]!.map((d) => ({ ...prop(d), under: ['Check'] })),
            ]
          : []),
        // In a FlexBox: the CSS flex item properties (flex-grow, flex-shrink, ...).
        ...(layout === 'flex' && w.type !== 'Splitter' ? [header('Flex item'), ...FLEX_ITEM_PROPS.map((d) => ({ ...prop(d), under: ['Flex item'] }))] : []),
        header('Style'),
        ...styleRows(w).map((r) => ({ ...r, under: ['Style'] })),
        // Below everything else: the CSS border properties.
        ...borderRows(w),
      ];
    }
    if (ed.selection.length > 1) return [];
    const f = ed.doc.gui;
    const guiRow = (label: string, key: 'caption' | 'color' | 'width' | 'height', kind: PropKind, fix: (v: PropValue) => PropValue = (v) => v): Row => ({
      label,
      kind,
      live: kind === 'string',
      get: () => f[key],
      set: (v) => {
        const value = fix(v);
        if (value === f[key]) return;
        checkpoint(`gui.${key}`);
        (f[key] as PropValue) = value;
      },
    });
    return [
      guiRow('Caption', 'caption', 'string'),
      {
        label: 'Color',
        kind: 'color',
        fallback: 'background.primary',
        get: () => f.color,
        set: (v) => {
          const c = String(v).trim();
          if (c && !/^#[0-9a-fA-F]{3,8}$/.test(c) && !themeToken(c)) return `"${c}" is not a colour for the GUI. Use #rrggbb, a theme colour such as background.secondary, or leave it empty for the theme's background.`;
          if (c === f.color) return;
          checkpoint('gui.color');
          f.color = c;
        },
      },
      guiRow('Width', 'width', 'number', size(80)),
      guiRow('Height', 'height', 'number', size(40)),
      // The icon is the project's appicon.png, not part of the design: choosing one writes that file.
      { label: 'Icon', kind: 'icon', get: () => proj.icon, set: () => void chooseIcon() },
    ];
  });

  const events = $derived(current ? TYPES[current.type].events : []);

  /** A second setter to show for the item, matching ITEM_TYPES in codegen/generate.cgr. */
  function codeExample(w: Widget): string {
    const call: Partial<Record<string, string>> = {
      Label: 'setCaption("…")', Button: 'setCaption("…")', CheckBox: 'setChecked(true)', RadioButton: 'setChecked(true)',
      Edit: 'setText("…")', Memo: 'setText("…")', ComboBox: 'setItems([]string{…})', ListBox: 'setItems([]string{…})',
      GroupBox: 'setCaption("…")', ProgressBar: 'setValue(50.0)', Slider: 'setValue(50.0)', Image: 'setSrc("…")',
      Loading: 'setKind("dots")', Indicator: 'setText("5")',
      Dialog: 'show()', FileChooser: 'setFiles([]string{})', Switch: 'setChecked(true)', NumberEdit: 'setValue(5.0)',
      DateEdit: 'setValue("2026-12-31")', DateRange: 'setFrom("2026-12-24")', Rating: 'setValue(4)', PinInput: 'setText("")', Tabs: 'setItemIndex(1)',
      Pagination: 'setPage(2)', MenuButton: 'setItems([]string{…})', Link: 'setUrl("https://…")', Badge: 'setCaption("…")',
      Alert: 'setVariant("error")', Avatar: 'setText("AB")', Kbd: 'setCaption("Ctrl+P")', Divider: 'setCaption("…")',
      Stat: 'setText("42")', Status: 'setVariant("error")', RadialProgress: 'setValue(50.0)', Steps: 'setCurrent(2)',
      Table: 'setRows([][]string{…})', DataGrid: 'setCell(0, 1, "Admin")', Chart: 'setValues("Sales", []float{12.0, 19.0})', TreeView: 'setExpanded(false)', Collapse: 'setOpen(false)',
    };
    return call[w.type] ? ` or .${call[w.type]}` : '';
  }

  /** A getter to show for the item, matching ITEM_TYPES in codegen/generate.cgr. */
  function getExample(w: Widget): string {
    const get: Partial<Record<string, string>> = {
      Label: 'getCaption()', Button: 'getCaption()', GroupBox: 'getCaption()', CheckBox: 'getChecked()', RadioButton: 'getChecked()',
      Edit: 'getText()', Memo: 'getText()', ComboBox: 'getSelected()', ListBox: 'getSelected()',
      ProgressBar: 'getValue()', Slider: 'getValue()', Image: 'getSrc()', Loading: 'getKind()', Indicator: 'getText()', Dialog: 'getResult()', FileChooser: 'getFile()', Switch: 'getChecked()',
      NumberEdit: 'getValue()', DateEdit: 'getValue()', DateRange: 'getTo()', Rating: 'getValue()', PinInput: 'getText()', Tabs: 'getItemIndex()',
      Pagination: 'getPage()', MenuButton: 'getSelected()', Table: 'getItemIndex()', DataGrid: 'getEditedRow()', Chart: 'getPickedIndex()', TreeView: 'getSelectedPath()', Collapse: 'getOpen()',
    };
    return get[w.type] ?? 'getEnabled()';
  }

  // Drag and drop in the object tree: on the top or bottom part of an item it
  // goes before or after it, on the middle of a container inside it.
  let treeDrag = $state<{ id: string; target: string | null; place: TreePlace; ok: boolean } | null>(null);
  let dragged = false;
  let treeList_: HTMLDivElement;

  function dropPlace(x: number, y: number, w: Widget): { target: string | null; place: TreePlace; ok: boolean } {
    const node = (document.elementFromPoint(x, y) as HTMLElement | null)?.closest<HTMLElement>('.node');
    if (!node || !treeList_.contains(node)) return { target: null, place: 'inside', ok: false };
    const id = node.dataset.id ?? '';
    const target = id ? byId(id) : undefined;
    const r = node.getBoundingClientRect();
    const f = (y - r.top) / r.height;
    const place: TreePlace = !target ? 'inside' : isContainer(target) ? (f < 0.25 ? 'before' : f > 0.75 ? 'after' : 'inside') : f < 0.5 ? 'before' : 'after';
    return { target: id, place, ok: treeMoveProblem(w, target, place) === '' };
  }

  function nodeDown(e: PointerEvent, w: Widget) {
    if (e.button !== 0) return;
    const start = { x: e.clientX, y: e.clientY };
    dragged = false;
    const move = (ev: PointerEvent) => {
      if (!dragged && Math.hypot(ev.clientX - start.x, ev.clientY - start.y) < 5) return;
      dragged = true;
      treeDrag = { id: w.id, ...dropPlace(ev.clientX, ev.clientY, w) };
      // Near the top or bottom edge the tree scrolls.
      const r = treeList_.getBoundingClientRect();
      if (ev.clientY < r.top + 16) treeList_.scrollTop -= 8;
      else if (ev.clientY > r.bottom - 16) treeList_.scrollTop += 8;
    };
    const stop = () => {
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      window.removeEventListener('keydown', esc);
      treeDrag = null;
    };
    const up = (ev: PointerEvent) => {
      const was = dragged;
      stop();
      if (!was) return;
      // The click that follows a drag does not select; one that does not come must not be swallowed later.
      setTimeout(() => (dragged = false));
      const d = dropPlace(ev.clientX, ev.clientY, w);
      if (d.target === null && !treeList_.contains(document.elementFromPoint(ev.clientX, ev.clientY))) return;
      const problem = moveInTree(w, d.target ? byId(d.target) : undefined, d.place);
      if (problem) ed.status = problem;
    };
    const esc = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') {
        dragged = false;
        stop();
      }
    };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('keydown', esc);
  }

  /** The drop mark of a node while an item is dragged in the tree. */
  const mark = (id: string) => (treeDrag && treeDrag.target === id ? `drop-${treeDrag.place}${treeDrag.ok ? '' : ' drop-no'}` : '');

  function pick(e: Event) {
    const id = (e.currentTarget as HTMLSelectElement).value;
    ed.selection = id ? [id] : [];
  }
</script>

<div class="panel tree">
  <div class="caption">Object tree</div>
  <div class="list sunken" class:dragging={!!treeDrag} data-testid="tree" bind:this={treeList_}>
    <button class="node {mark('')}" data-id="" class:active={ed.selection.length === 0} onclick={() => (ed.selection = [])}>
      <b>GUI</b>: {ed.doc.gui.caption}
    </button>
    {#each treeList() as { w, depth } (w.id)}
      <div class="noderow">
        <button
          class="node child {mark(w.id)}"
          data-id={w.id}
          style="padding-left:{22 + depth * 14}px"
          class:active={ed.selection.includes(w.id)}
          class:moving={treeDrag?.id === w.id}
          class:invisible={w.props.visible === false}
          title="Drag to move it in the tree"
          onpointerdown={(e) => nodeDown(e, w)}
          onclick={(e) => {
            if (dragged) return void (dragged = false);
            ed.selection = e.shiftKey ? [...new Set([...ed.selection, w.id])] : [w.id];
          }}
        >
          <b>{w.name}</b>: {w.type}
        </button>
        <!-- Visible on and off; a hidden item still shows on the canvas while it is selected. -->
        <button
          class="eye"
          class:off={w.props.visible === false}
          title={w.props.visible === false ? 'Hidden: click to make it visible' : 'Visible: click to hide it'}
          aria-label="{w.props.visible === false ? 'Show' : 'Hide'} {w.name}"
          onclick={() => toggleVisible(w)}
        >
          <svg viewBox="0 0 24 24" width="15" height="15"><path d={w.props.visible === false ? EYE_OFF : EYE} /></svg>
        </button>
      </div>
    {/each}
  </div>
</div>

<div class="panel inspector">
  <div class="caption">Object inspector</div>
  <select class="objects" onchange={pick} value={current?.id ?? ''}>
    <option value="">GUI</option>
    {#each treeList() as { w } (w.id)}<option value={w.id}>{w.name}: {w.type}</option>{/each}
  </select>
  <div class="tabs">
    <button class:active={tab === 'props'} onclick={() => (tab = 'props')}>Properties</button>
    <button class:active={tab === 'events'} onclick={() => (tab = 'events')}>Events</button>
  </div>
  <div class="grid sunken" data-testid="inspector">
    {#if ed.selection.length > 1}
      <p class="note">{ed.selection.length} controls selected. Use Align, drag, or the arrow keys to change them together.</p>
    {:else if tab === 'props'}
      <!-- Keyed by item too: another item's field must not take over the one being edited. -->
      {#each rows as r ((current?.id ?? 'gui') + (r.id ?? r.label))}
        {#if hidden(r)}
          <!-- under a collapsed header -->
        {:else if r.kind === 'header'}
          <button
            class="section level{r.level}"
            data-section={r.id}
            aria-expanded={!collapsed[r.id ?? r.label]}
            onclick={() => (collapsed[r.id ?? r.label] = !collapsed[r.id ?? r.label])}
          >
            <svg class="chevron" class:closed={collapsed[r.id ?? r.label]} viewBox="0 0 16 16" width="10" height="10"><path d="M4 6l4 4 4-4" /></svg>
            {r.label}
            {#if r.count}<span class="count">{r.count}</span>{/if}
          </button>
        {:else}
          <div class="row" class:sub={(r.under ?? []).length > 1}>
            <span class="name">{r.label}</span>
            <span class="value" data-prop={r.id ?? r.label}><PropEditor kind={r.kind} options={r.options} empty={r.empty} live={r.live} fallback={r.fallback} get={r.get} set={r.set} /></span>
          </div>
        {/if}
      {/each}
    {:else if current && events.length}
      {@const w = current}
      {#each events as ev (ev)}
        <div class="row">
          <span class="name">{ev}</span>
          <span class="value event" data-prop={ev}>
            <PropEditor
              kind="string"
              placeholder="double-click to write code"
              get={() => w.events[ev] ?? ''}
              set={(v) => setHandler(w, ev, String(v))}
              ondblclick={() => goToHandler(w, ev)}
            />
            <button class="goto" title="Open the handler in VS Code" aria-label="Open {ev} handler in VS Code" onclick={() => goToHandler(w, ev)}>&lt;/&gt;</button>
          </span>
        </div>
      {/each}
      <p class="note">Each handler is a method of GUI in gui/handlers.cgr, created when you save. Double-click an event, or press &lt;/&gt;, to write it in VS Code. Clear the name to remove the handler from the GUI.</p>
    {:else}
      <p class="note">{current ? `${current.type} has no events.` : 'Select a control to edit its events.'}</p>
    {/if}
  </div>
  {#if current && tab === 'props'}
    <p class="note go" data-testid="go-hint">In cgr: <code>g.{current.name}</code>, for example <code>g.{current.name}.setEnabled(false)</code>{codeExample(current)}; read it back with <code>.get…()</code>, such as <code>g.{current.name}.{getExample(current)}</code>.</p>
  {/if}
</div>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    min-height: 0;
    padding: 10px;
  }
  .tree {
    flex: 0 0 40%;
    border-bottom: 1px solid var(--border);
  }
  .inspector {
    flex: 1;
  }
  .caption {
    margin-bottom: 8px;
    color: var(--muted);
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }
  .sunken {
    overflow: auto;
    flex: 1;
    min-height: 0;
  }
  .grid {
    flex: 0 1 auto;
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }
  .node {
    display: block;
    width: 100%;
    border: 0;
    border-radius: var(--radius);
    background: none;
    padding: 4px 8px;
    text-align: left;
    white-space: nowrap;
    color: var(--muted);
  }
  .node b {
    color: var(--text);
    font-weight: 500;
  }
  .node.child {
    padding-left: 22px;
  }
  .node:hover {
    background: var(--hover);
  }
  .node.active {
    background: var(--accent-soft);
  }
  .node.active b {
    color: var(--accent);
  }
  .noderow {
    position: relative;
  }
  .noderow .node {
    padding-right: 30px;
  }
  .node.invisible b,
  .node.invisible {
    opacity: 0.55;
  }
  .eye {
    position: absolute;
    top: 50%;
    right: 4px;
    display: flex;
    padding: 3px;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--muted);
    transform: translateY(-50%);
    opacity: 0;
    cursor: pointer;
  }
  .noderow:hover .eye,
  .eye.off {
    opacity: 1;
  }
  .eye:hover {
    background: var(--hover);
    color: var(--text);
  }
  .eye svg {
    fill: none;
    stroke: currentColor;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  /* Dragging in the tree: a line where the item goes, or the container it goes into. */
  .list.dragging,
  .list.dragging .node {
    cursor: grabbing;
  }
  .node.moving {
    opacity: 0.45;
  }
  .node.drop-before {
    box-shadow: inset 0 2px 0 var(--accent);
    border-radius: 0;
  }
  .node.drop-after {
    box-shadow: inset 0 -2px 0 var(--accent);
    border-radius: 0;
  }
  .node.drop-inside {
    background: var(--accent-soft);
    box-shadow: inset 0 0 0 1.5px var(--accent);
  }
  .node.drop-no {
    box-shadow: inset 0 0 0 1.5px #dc2626;
    background: none;
  }
  .list.dragging .node.drop-no {
    cursor: not-allowed;
  }
  .objects {
    height: 30px;
    margin-bottom: 8px;
    padding: 0 6px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--panel);
  }
  .tabs {
    display: flex;
    gap: 16px;
    margin-bottom: 8px;
    border-bottom: 1px solid var(--border);
  }
  .tabs button {
    padding: 6px 0;
    border: 0;
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
    background: none;
    color: var(--muted);
  }
  .tabs button.active {
    border-bottom-color: var(--accent);
    color: var(--text);
    font-weight: 600;
  }
  .section {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    border: 0;
    background: none;
    text-align: left;
    cursor: pointer;
  }
  .section.level2 {
    padding: 6px 8px 4px 22px;
    text-transform: none;
    letter-spacing: 0;
    font-size: 12px;
    font-weight: 600;
  }
  .section:hover {
    color: var(--text);
  }
  .section .chevron {
    flex: none;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
    transition: transform 0.12s;
  }
  .section .chevron.closed {
    transform: rotate(-90deg);
  }
  .count {
    min-width: 16px;
    padding: 0 5px;
    border-radius: 8px;
    background: var(--accent-soft);
    color: var(--accent);
    font-size: 10px;
    line-height: 16px;
    text-align: center;
  }
  .row.sub .name {
    padding-left: 22px;
  }
  .section {
    padding: 10px 8px 4px;
    border-bottom: 1px solid var(--border);
    color: var(--muted);
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }
  .row {
    display: flex;
    align-items: stretch;
    min-height: 28px;
    border-bottom: 1px solid var(--border);
  }
  .row:last-of-type {
    border-bottom: 0;
  }
  .name {
    flex: 0 0 40%;
    padding: 5px 8px;
    color: var(--muted);
    border-right: 1px solid var(--border);
    overflow: hidden;
    white-space: nowrap;
  }
  .value {
    flex: 1;
    min-width: 0;
  }
  .value.event {
    display: flex;
  }
  .goto {
    flex: none;
    padding: 0 7px;
    border: 0;
    border-left: 1px solid var(--border);
    background: none;
    color: var(--accent);
    font: 11px ui-monospace, Consolas, monospace;
  }
  .goto:hover {
    background: var(--hover);
  }
  code {
    font: 12px ui-monospace, Consolas, monospace;
    color: var(--text);
  }
  .note.go {
    flex: none;
    margin: 8px 2px 0;
    font-size: 12px;
  }
  .note {
    margin: 10px;
    color: var(--muted);
  }
</style>
