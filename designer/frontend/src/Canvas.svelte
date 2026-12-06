<script lang="ts">
  // The design surface: the GUI in a window frame, with placing, selecting,
  // moving, reordering, re-parenting and resizing of controls.
  import { onMount, setContext } from 'svelte';
  import { addDialog, addWidget, byId, checkpoint, childrenOf, dialogs, ed, flushEdits, isContainer, isDialogType, measure, moveNextTo, pageItems, pageOf, placedFreely, reparent, roomOf, selectedRoots, surface as surfaceApi, withDescendants } from './designer.svelte';
  import { snapAxis, snapLines, xsOf, ysOf } from './snap';
  import { openMenuEditor } from './menu.svelte';
  import Item, { type CanvasActions } from './Item.svelte';
  import { cssColor, layoutOf, lookStyle } from './layout';
  import { themeStyle } from './theme';
  import { fontStyle } from './fonts';
  import type { Widget } from './types';
  import WidgetView from './WidgetView.svelte';
  import { wireChecks, wireHints } from '../../codegen/widgets.js';

  const MIN = 4;

  let surface = $state<HTMLDivElement>();
  let windowEl = $state<HTMLDivElement>();
  /** The guide lines shown while dragging, in pixels from the top left of the window: v is a vertical line. */
  let guides = $state<{ x: number; y: number; len: number; v: boolean }[]>([]);

  type SnapContext = { xs: number[]; ys: number[]; room: { width: number; height: number }; origin: { x: number; y: number } };

  /**
   * What snapping needs while items are dragged or resized: the lines of the items around them and of their
   * container, and where Left and Top 0 of the container is in the window. null when snapping is off, or the items
   * are not all placed freely in one container.
   */
  function snapContext(items: Widget[]): SnapContext | null {
    if (!ed.snap || !items.length || !items.every(placedFreely) || new Set(items.map((w) => w.parent)).size > 1) return null;
    const el = surface?.querySelector<HTMLElement>(`.item[data-id="${items[0].id}"]`);
    if (!el || !windowEl) return null;
    const skip = withDescendants(items.map((w) => w.id));
    const others = childrenOf(items[0].parent)
      .filter((o) => !skip.has(o.id) && !isDialogType(o.type) && o.props.visible !== false)
      .map(measure);
    const room = roomOf(items[0]);
    const r = el.getBoundingClientRect();
    const wr = windowEl.getBoundingClientRect();
    // (the guides are placed in the window, inside its border)
    const x = r.left - el.offsetLeft - wr.left - windowEl.clientLeft;
    const y = r.top - el.offsetTop - wr.top - windowEl.clientTop;
    return { ...snapLines(others, room), room, origin: { x, y } };
  }

  /** Shows guide lines at xs (vertical) and ys (horizontal), across the whole container. */
  function showGuides(c: SnapContext, xs: number[], ys: number[]) {
    guides = [
      ...xs.map((x) => ({ x: c.origin.x + x, y: c.origin.y, len: c.room.height, v: true })),
      ...ys.map((y) => ({ x: c.origin.x, y: c.origin.y + y, len: c.room.width, v: false })),
    ];
  }
  let band = $state<{ x: number; y: number; w: number; h: number } | null>(null);

  const gui = $derived(ed.doc.gui);
  // Without a colour of its own the GUI has the theme's background.
  const guiBg = $derived(gui.color ? (cssColor(gui.color) ?? gui.color) : 'var(--wgd-background-primary)');

  // The page shown: the GUI, or a Dialog (dlg), which is designed in the same way on a surface of its own size.
  const dlg = $derived(ed.page ? byId(ed.page) : undefined);
  const size = (v: unknown, d: number) => (typeof v === 'number' && isFinite(v) ? v : d);
  const pageW = $derived(dlg ? size(dlg.width, 360) : gui.width);
  const pageH = $derived(dlg ? size(dlg.height, 180) : gui.height);
  const caption = $derived(dlg ? String(dlg.props.caption ?? '') : gui.caption);
  const pageStyle = $derived(
    dlg
      ? `background-color:var(--wgd-surface-default);--wf-bg:${cssColor(dlg.props.background) ?? 'var(--wgd-surface-default)'}${lookStyle(dlg)}`
      : `background-color:${guiBg};--wf-bg:${guiBg}`,
  );

  // A Dialog that is gone (deleted, undone) leaves its page; selecting an item shows the page it is on.
  $effect(() => {
    if (ed.page && !dlg) ed.page = '';
  });
  $effect(() => {
    const w = ed.selection.length ? byId(ed.selection[0]) : undefined;
    if (w && pageOf(w) !== ed.page) ed.page = pageOf(w);
  });

  /** Shows a page: the GUI (''), or a Dialog, which is then selected so its properties show. */
  function showPage(id: string) {
    flushEdits();
    ed.page = id;
    ed.selection = id ? [id] : [];
  }

  /** Screen rectangle of a container's content area (the page itself is the surface). */
  const boxOf = (id: string) => (id && id !== ed.page ? surface!.querySelector(`.item[data-id="${id}"]`)! : surface!).getBoundingClientRect();

  /** Follows the pointer until the button is released. */
  function track(move: (dx: number, dy: number, e: PointerEvent) => void, done?: (e: PointerEvent) => void) {
    return (start: PointerEvent) => {
      const onMove = (e: PointerEvent) => move(e.clientX - start.clientX, e.clientY - start.clientY, e);
      const onUp = (e: PointerEvent) => {
        window.removeEventListener('pointermove', onMove);
        window.removeEventListener('pointerup', onUp);
        done?.(e);
      };
      window.addEventListener('pointermove', onMove);
      window.addEventListener('pointerup', onUp);
    };
  }

  function place(e: PointerEvent, parent: string) {
    const box = boxOf(parent);
    addWidget(ed.tool!, e.clientX - box.left, e.clientY - box.top, parent);
    ed.tool = null;
  }

  /** The innermost container under the pointer, skipping `exclude`. null outside the GUI. */
  function containerUnder(e: { clientX: number; clientY: number }, exclude: Set<string>): string | null {
    for (const el of document.elementsFromPoint(e.clientX, e.clientY)) {
      if (el === surface) return ed.page;
      const id = el.classList.contains('item') ? (el as HTMLElement).dataset.id! : '';
      const w = id && !exclude.has(id) ? byId(id) : undefined;
      if (w && isContainer(w)) return id;
    }
    return null;
  }

  /** The item in container `parent` under the point, for inserting before it. */
  function siblingAt(x: number, y: number, parent: string, skip: string | Set<string> = ''): string | undefined {
    const skipped = (id: string) => (typeof skip === 'string' ? id === skip : skip.has(id));
    return document
      .elementsFromPoint(x, y)
      .map((el) => (el.classList.contains('item') ? (el as HTMLElement).dataset.id! : ''))
      .find((id) => id && !skipped(id) && byId(id)?.parent === parent);
  }

  // Drops from the components panel.
  onMount(() => {
    // Tooltips of the items in the preview (in design mode the items have none).
    if (surface) wireHints(surface);
    // Input checks in the preview: a Button with Check input checks the items of the page shown first.
    if (surface) {
      const checks = wireChecks(surface);
      surface.addEventListener(
        'click',
        (e) => {
          const button = ed.preview ? (e.target as HTMLElement).closest?.('[data-check]') : null;
          if (!button || checks.check(surface!)) return;
          e.stopImmediatePropagation();
          e.preventDefault();
        },
        true,
      );
    }
    surfaceApi.containerAt = (x, y) => (ed.preview ? null : containerUnder({ clientX: x, clientY: y }, new Set()));
    surfaceApi.boxOf = (id) => boxOf(id);
    surfaceApi.drop = (type, x, y) => {
      const target = surfaceApi.containerAt(x, y);
      if (target === null) return false;
      const sibling = layoutOf(byId(target)) !== 'free' ? siblingAt(x, y, target) : undefined;
      const box = boxOf(target);
      // In a FlexBox or GridBox the order decides the place: go before the item dropped on.
      if (addWidget(type, x - box.left, y - box.top, target) && sibling) moveNextTo(byId(ed.selection[0])!, sibling);
      return true;
    };
  });

  // Out of the preview: no marks of the checks are left.
  $effect(() => {
    if (!ed.preview && surface) wireChecks(surface).clear(surface);
  });

  /**
   * A click outside the GUI (the grey around it, or the window's title bar)
   * deselects everything and puts away a component that was picked.
   * Clicks on the GUI, its items and the resize grip are handled there.
   */
  function outsideDown(e: PointerEvent) {
    if (e.button !== 0) return;
    const t = e.target as HTMLElement;
    if (surface?.contains(t) || t.closest('.item, .guigrip')) return;
    flushEdits();
    ed.selection = [];
    ed.tool = null;
  }

  function surfaceDown(e: PointerEvent) {
    if (e.button !== 0 || ed.preview) return;
    flushEdits();
    if (ed.tool) return place(e, ed.page);
    const r = surface!.getBoundingClientRect();
    const origin = { x: e.clientX - r.left, y: e.clientY - r.top };
    const keep = e.shiftKey ? [...ed.selection] : [];
    // A click on a Dialog's surface selects the Dialog, as a click on the GUI selects the GUI.
    const none = keep.length ? keep : ed.page ? [ed.page] : [];
    ed.selection = none;
    track(
      (dx, dy) => {
        band = { x: Math.min(origin.x, origin.x + dx), y: Math.min(origin.y, origin.y + dy), w: Math.abs(dx), h: Math.abs(dy) };
        const b = band;
        const hit = pageItems(ed.page)
          .filter((w) => w.props.visible !== false)
          .filter((w) => {
            const m = measure(w);
            return m.left < b.x + b.w && m.left + m.width > b.x && m.top < b.y + b.h && m.top + m.height > b.y;
          })
          .map((w) => w.id);
        ed.selection = hit.length ? [...keep, ...hit.filter((id) => !keep.includes(id))] : none;
      },
      () => (band = null),
    )(e);
  }

  function widgetDown(e: PointerEvent, w: Widget) {
    if (e.button !== 0) return;
    e.stopPropagation();
    flushEdits();
    if (ed.tool) return place(e, isContainer(w) ? w.id : w.parent);
    if (e.shiftKey) {
      ed.selection = ed.selection.includes(w.id) ? ed.selection.filter((id) => id !== w.id) : [...ed.selection, w.id];
      return;
    }
    if (!ed.selection.includes(w.id)) ed.selection = [w.id];

    // Controls inside a selected container move with it, so only the
    // outermost selected ones are dragged.
    const roots = selectedRoots();
    const moving = roots.map((o) => ({ o, ...measure(o), flow: layoutOf(byId(o.parent)) !== 'free' }));
    const exclude = withDescendants(roots.map((o) => o.id));
    const inFlow = layoutOf(byId(w.parent)) !== 'free';
    // The dragged items as one block, for snapping it to the items around it.
    const snap = inFlow ? null : snapContext(roots);
    const block = moving.length
      ? (() => {
          const left = Math.min(...moving.map((m) => m.left));
          const top = Math.min(...moving.map((m) => m.top));
          const right = Math.max(...moving.map((m) => m.left + m.width));
          const bottom = Math.max(...moving.map((m) => m.top + m.height));
          return { left, top, width: right - left, height: bottom - top };
        })()
      : { left: 0, top: 0, width: 0, height: 0 };
    let started = false;
    let lastSwap = '';
    track(
      (dx, dy, ev) => {
        if (!started) {
          if (Math.abs(dx) < 3 && Math.abs(dy) < 3) return;
          started = true;
          checkpoint();
        }
        if (inFlow) {
          // The container decides the position: dragging over a sibling
          // changes the order instead. Wait until the pointer has left that
          // sibling before swapping with it again.
          const over = siblingAt(ev.clientX, ev.clientY, w.parent, w.id);
          if (!over) lastSwap = '';
          else if (over !== lastSwap) {
            moveNextTo(w, over);
            lastSwap = over;
          }
        }
        const target = containerUnder(ev, exclude);
        ed.dropTarget = target !== null && roots.some((o) => o.parent !== target) ? target : null;
        if (!inFlow) {
          // Snap to the items around (not with Alt held, and not while over another container).
          let sx = 0;
          let sy = 0;
          if (snap && !ev.altKey && ed.dropTarget === null) {
            const b = { ...block, left: block.left + dx, top: block.top + dy };
            const ax = snapAxis(xsOf(b), snap.xs);
            const ay = snapAxis(ysOf(b), snap.ys);
            [sx, sy] = [ax.shift, ay.shift];
            showGuides(snap, ax.hits, ay.hits);
          } else guides = [];
          for (const m of moving) {
            m.o.left = Math.round(m.left + dx + sx);
            m.o.top = Math.round(m.top + dy + sy);
          }
        }
      },
      (ev) => {
        ed.dropTarget = null;
        guides = [];
        if (!started) return;
        // Released over another container: the dragged controls move into it.
        const target = containerUnder(ev, exclude);
        if (target === null) return;
        const box = boxOf(target);
        // Into a FlexBox or GridBox: in front of the item dropped on, as
        // from the components panel. Found before anything moves.
        const before = layoutOf(byId(target)) !== 'free' ? siblingAt(ev.clientX, ev.clientY, target, exclude) : undefined;
        for (const m of moving) {
          if (m.o.parent === target) continue;
          const at = m.flow ? { left: ev.clientX, top: ev.clientY } : boxOf(m.o.id);
          reparent(m.o, target, at.left - box.left, at.top - box.top);
          if (before) moveNextTo(m.o, before);
        }
      },
    )(e);
  }

  function handleDown(e: PointerEvent, w: Widget, dir: string) {
    if (e.button !== 0) return;
    e.stopPropagation();
    flushEdits();
    // A size in % or the like becomes pixels once it is dragged.
    const m = measure(w);
    const o = { left: m.left, top: m.top, right: m.left + m.width, bottom: m.top + m.height };
    // The dragged edges snap to the edges and centres of the items around (not with Alt held).
    const snap = snapContext([w]);
    let started = false;
    track(
      (dx, dy, ev) => {
        if (!started) {
          if (dx === 0 && dy === 0) return;
          started = true;
          checkpoint();
        }
        const on = snap !== null && !ev.altKey;
        const hitsX: number[] = [];
        const hitsY: number[] = [];
        /** The edge at v, snapped across (x) or up and down. */
        const edge = (v: number, x: boolean) => {
          if (!on) return Math.round(v);
          const a = snapAxis([v], x ? snap!.xs : snap!.ys);
          (x ? hitsX : hitsY).push(...a.hits);
          return Math.round(v + a.shift);
        };
        if (dir.includes('e')) w.width = Math.max(MIN, edge(o.right + dx, true) - o.left);
        if (dir.includes('s')) w.height = Math.max(MIN, edge(o.bottom + dy, false) - o.top);
        if (dir.includes('w')) {
          w.left = Math.min(edge(o.left + dx, true), o.right - MIN);
          w.width = o.right - w.left;
        }
        if (dir.includes('n')) {
          w.top = Math.min(edge(o.top + dy, false), o.bottom - MIN);
          w.height = o.bottom - w.top;
        }
        if (on) showGuides(snap!, hitsX, hitsY);
      },
      () => (guides = []),
    )(e);
  }

  setContext<CanvasActions>('canvas', { down: widgetDown, resize: handleDown });

  function guiGripDown(e: PointerEvent) {
    if (e.button !== 0) return;
    e.stopPropagation();
    flushEdits();
    e.preventDefault();
    const o = { w: pageW, h: pageH };
    const d = dlg;
    let started = false;
    track((dx, dy) => {
      if (!started) {
        started = true;
        checkpoint();
      }
      const w = Math.max(80, Math.round(o.w + dx));
      const h = Math.max(40, Math.round(o.h + dy));
      if (d) [d.width, d.height] = [w, h];
      else [ed.doc.gui.width, ed.doc.gui.height] = [w, h];
    })(e);
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="workspace" class:placing={ed.tool !== null} onpointerdown={outsideDown}>
  {#if dialogs().length}
    <!-- The pages of the design: the GUI and every Dialog, Drawer and Window. -->
    <div class="pages" role="tablist" aria-label="Pages">
      <button role="tab" aria-selected={!ed.page} class:current={!ed.page} onclick={() => showPage('')}>GUI</button>
      {#each dialogs() as d (d.id)}
        <button role="tab" aria-selected={ed.page === d.id} class:current={ed.page === d.id} onclick={() => showPage(d.id)}>{d.name}</button>
      {/each}
      <button class="add" title="Add a dialog" onclick={() => addDialog()}>+ Dialog</button>
      <button class="add" title="Add a window of its own" onclick={() => addDialog('Window')}>+ Window</button>
    </div>
  {/if}
  <div class="window" class:dialogpage={!!dlg && dlg.type !== 'Window'} style="width:{pageW}px" bind:this={windowEl}>
    <div class="titlebar">
      <span class="title">{caption}</span>
      {#if dlg && dlg.type !== 'Window'}
        {#if dlg.props.closable !== false}<span class="winbtn">✕</span>{/if}
      {:else}
        <span class="winbtn">–</span><span class="winbtn">▢</span><span class="winbtn">✕</span>
      {/if}
    </div>
    {#if !dlg && ed.doc.menu?.length}
      <!-- The menu bar of the window (MenuBar in the components panel): a click on a menu opens the menu editor there. -->
      <div class="menubar" data-testid="menubar">
        {#each ed.doc.menu as m (m.id)}
          <button type="button" title="Edit the menu bar" disabled={ed.preview} onclick={() => openMenuEditor(m.id)}>
            {#each m.caption.split(/(&.)/) as part}{#if part.length === 2 && part[0] === '&'}<u>{part[1]}</u>{:else}{part}{/if}{/each}
          </button>
        {/each}
      </div>
    {/if}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      bind:this={surface}
      class="wf-gui surface"
      class:design={!ed.preview}
      class:droptarget={ed.dropTarget === ed.page}
      data-testid="surface"
      data-theme={ed.doc.theme.show}
      style="width:{pageW}px;height:{pageH}px;{themeStyle(ed.doc.theme)};{fontStyle(ed.doc.fonts)};{pageStyle}"
      onpointerdown={surfaceDown}
    >
      {#if ed.preview}
        {#each pageItems(ed.page) as w (w.id)}<WidgetView {w} />{/each}
      {:else}
        {#each pageItems(ed.page) as w (w.id)}<Item {w} />{/each}
        {#if band}
          <div class="band" style="left:{band.x}px;top:{band.y}px;width:{band.w}px;height:{band.h}px"></div>
        {/if}
      {/if}
    </div>
    {#each guides as g, i (i)}
      <div class="guide" class:v={g.v} style="left:{g.x}px;top:{g.y}px;{g.v ? 'height' : 'width'}:{g.len}px"></div>
    {/each}
    {#if !ed.preview}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <span class="guigrip" title={dlg ? 'Drag to resize the dialog' : 'Drag to resize the GUI'} onpointerdown={guiGripDown}></span>
    {/if}
  </div>
</div>

<style>
  .workspace {
    flex: 1;
    overflow: auto;
    padding: 32px;
    background: var(--canvas);
  }
  .workspace.placing .surface,
  .workspace.placing :global(.item) {
    cursor: crosshair;
  }
  .window {
    position: relative;
    box-sizing: content-box;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--panel);
    box-shadow: var(--shadow);
  }
  .pages {
    display: flex;
    gap: 2px;
    margin: -16px 0 16px;
  }
  .pages button {
    padding: 4px 12px;
    border: 1px solid transparent;
    border-radius: 6px;
    background: none;
    color: var(--muted);
    font: inherit;
  }
  .pages button.current {
    border-color: var(--border);
    background: var(--panel);
    color: var(--text);
    font-weight: 600;
  }
  .pages button.add {
    margin-left: 8px;
    color: var(--accent);
  }
  /* A Dialog shows as a dialog: centred over a dimmed background. */
  .window.dialogpage {
    margin: 0 auto;
    border-radius: 10px;
    box-shadow: 0 12px 40px rgba(15, 23, 42, 0.25);
  }
  .titlebar {
    display: flex;
    align-items: center;
    gap: 14px;
    height: 32px;
    padding: 0 12px;
    border-bottom: 1px solid var(--border);
    border-radius: 8px 8px 0 0;
    font-weight: 600;
  }
  .title {
    flex: 1;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .menubar {
    display: flex;
    gap: 2px;
    padding: 2px 6px;
    border-bottom: 1px solid var(--border);
  }
  .menubar button {
    padding: 2px 8px;
    border: none;
    border-radius: 4px;
    background: none;
    color: inherit;
    font: inherit;
  }
  .menubar button:not(:disabled):hover {
    background: var(--accent-soft);
  }
  .menubar button:disabled {
    color: inherit;
  }
  .winbtn {
    color: var(--muted);
    font-size: 13px;
    line-height: 1;
  }
  .surface {
    /* The GUI keeps its own light colours whatever the designer theme is. */
    color-scheme: light;
    border-radius: 0 0 8px 8px;
    user-select: none;
  }
  .surface.design :global(.wf-ctl) {
    pointer-events: none;
  }
  /* Containers without a border of their own still show where they are. */
  /* The tabs of a Pages container select their page. */
  .surface.design :global(.wf-pages-tabs .wf-tab) {
    pointer-events: auto;
  }
  .surface.design :global(:is(.wf-panel, .wf-flex, .wf-grid, .wf-indicator):not(.wf-bordered)) {
    outline: 1px dashed #b3bac6;
    outline-offset: -1px;
    border-radius: 4px;
  }
  .surface.droptarget {
    box-shadow: inset 0 0 0 2px #16a34a;
  }
  .band {
    position: absolute;
    border: 1px solid #2563eb;
    background: rgba(37, 99, 235, 0.1);
    pointer-events: none;
    z-index: 10;
  }
  /* Where a dragged item snapped: to an edge or centre of another item or of its container. */
  .guide {
    position: absolute;
    z-index: 20;
    pointer-events: none;
  }
  .guide.v {
    width: 0;
    border-left: 1px dashed #e11d48;
  }
  .guide:not(.v) {
    height: 0;
    border-top: 1px dashed #e11d48;
  }
  .guigrip {
    position: absolute;
    right: -7px;
    bottom: -7px;
    width: 12px;
    height: 12px;
    border: 2px solid #2563eb;
    border-radius: 50%;
    background: #fff;
    cursor: nwse-resize;
  }
  :global(.wf-image-empty) {
    display: flex;
    align-items: center;
    justify-content: center;
    border: 1px dashed #9aa0aa;
    border-radius: 4px;
    color: #7a808c;
  }
</style>
