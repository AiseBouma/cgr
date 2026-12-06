<script lang="ts">
  // Component palette with two collapsible sections. Drag a component onto
  // the GUI or into a container, or click it and then click where it goes. Double-click drops it
  // into the selected container, or onto the GUI, straight away.
  import { addDialog, addWidget, byId, ed, flushEdits, isContainer, isDialogType, selected, setCompactPalette, surface } from './designer.svelte';
  import { layoutOf } from './layout';
  import type { Len, WidgetType } from './types';
  import { CONTAINER_NAMES, DISPLAY_NAMES, INPUT_NAMES, ROLES, TYPES } from './widgets';
  import { addEntry, menuEd, openMenuEditor } from './menu.svelte';

  /**
   * The MenuBar in the Containers: not an item on the GUI but the menu bar of the window. A click opens the menu
   * editor; without a menu bar yet it starts one with a File menu.
   */
  const MENUBAR = 'MenuBar' as const;
  /** A window with a menu bar, and a menu open below its second menu. */
  const MENUBAR_ICON = '<rect x="1.5" y="2.5" width="13" height="11" rx="1.5" fill="none" stroke="currentColor"/><path d="M1.5 6h13" stroke="currentColor"/><path d="M3.5 4.3h2.5M8 4.3h2.5" stroke="currentColor"/><rect x="7.5" y="6" width="5" height="5" fill="currentColor" opacity=".35"/>';
  const MENUBAR_ROLE = 'The menu bar of the window: menus with commands, shortcuts and separators (opens the menu editor)';
  const containers: (WidgetType | typeof MENUBAR)[] = [...CONTAINER_NAMES, MENUBAR].sort((a, b) => a.localeCompare(b));

  function menuBar() {
    flushEdits();
    ed.tool = null;
    if (!ed.doc.menu?.length) {
      menuEd.selected = '';
      addEntry('menu');
      ed.doc.menu[0].caption = '&File';
    }
    openMenuEditor();
  }

  const sections = [
    { id: 'containers', label: 'Containers', types: containers },
    { id: 'input', label: 'Input', types: INPUT_NAMES },
    { id: 'display', label: 'Display', types: DISPLAY_NAMES },
  ];
  let open = $state<Record<string, boolean>>({ containers: true, input: true, display: true });

  /** A component being dragged from the panel, with the pointer position. */
  let drag = $state<{ type: WidgetType; x: number; y: number; w: number; h: number; over: boolean } | null>(null);
  /** Set when a press turned into a drag, so the click that follows is ignored. */
  let dragged = false;

  // Drag a component onto the GUI or into a container. A press without
  // moving is still a click, which arms the component as before.
  function pointerDown(e: PointerEvent, type: WidgetType) {
    // A Dialog is not placed on the GUI: a click adds one, on a page of its own.
    if (e.button !== 0 || isDialogType(type)) return;
    flushEdits();
    const start = { x: e.clientX, y: e.clientY };
    dragged = false;
    const stop = () => {
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      window.removeEventListener('keydown', cancel);
      ed.dropTarget = null;
      drag = null;
    };
    const move = (ev: PointerEvent) => {
      if (!drag && Math.hypot(ev.clientX - start.x, ev.clientY - start.y) < 5) return;
      dragged = true;
      const target = surface.containerAt(ev.clientX, ev.clientY);
      drag = { type, ...ghostBox(type, ev.clientX, ev.clientY, target), over: target !== null };
      ed.dropTarget = target;
    };
    const up = (ev: PointerEvent) => {
      const wasDrag = drag !== null;
      stop();
      if (!wasDrag) return;
      ed.tool = null;
      if (!surface.drop(type, ev.clientX, ev.clientY)) ed.status = 'Drop it on the GUI or in a container to place it';
    };
    // Esc while dragging drops nothing.
    const cancel = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape' && drag) stop();
    };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('keydown', cancel);
  }

  /**
   * Where the new item will land, for the outline that follows the pointer:
   * sizes in % are taken of the container under the pointer, and a type
   * with a fixed start position (a FlexBox at 0, 0) is shown there.
   */
  function ghostBox(type: WidgetType, x: number, y: number, target: string | null) {
    const def = TYPES[type];
    const box = target !== null ? surface.boxOf(target) : null;
    const size = (v: Len, of: number | undefined, fallback: number) => {
      if (typeof v === 'number') return v;
      const pct = /^(-?[\d.]+)%$/.exec(v);
      return pct && of !== undefined ? (of * Number(pct[1])) / 100 : fallback;
    };
    const free = target !== null && layoutOf(byId(target)) === 'free';
    return {
      x: box && free && typeof def.left === 'number' ? box.left + def.left : x,
      y: box && free && typeof def.top === 'number' ? box.top + def.top : y,
      w: size(def.width, box?.width, 160),
      h: size(def.height, box?.height, 48),
    };
  }

  function click(type: WidgetType) {
    if (type === 'Dialog' || type === 'Drawer' || type === 'Window') return void (flushEdits(), addDialog(type));
    if (dragged) return void (dragged = false);
    ed.tool = ed.tool === type ? null : type;
  }

  function drop(type: WidgetType) {
    if (isDialogType(type)) return;
    const sel = selected();
    // A Page goes into the selected Pages container, or next to the selected page.
    if (type === 'Page' && sel.length === 1 && (sel[0].type === 'Pages' || sel[0].type === 'Page')) {
      addWidget(type, 0, 0, sel[0].type === 'Pages' ? sel[0].id : sel[0].parent);
      ed.tool = null;
      return;
    }
    // A Splitter goes right after the item selected in a FlexBox.
    const item = sel.length === 1 ? sel[0] : undefined;
    if (type === 'Splitter' && item && layoutOf(byId(item.parent)) === 'flex') {
      if (addWidget(type, 0, 0, item.parent)) {
        const list = ed.doc.widgets;
        const w = list.pop()!;
        list.splice(list.indexOf(item) + 1, 0, w);
      }
      ed.tool = null;
      return;
    }
    const into = sel.length === 1 && isContainer(sel[0]) ? sel[0].id : '';
    addWidget(type, into ? 8 : 16, into ? 8 : 16, into);
    ed.tool = null;
  }
</script>

{#if drag}
  <!-- The new item as it will land: its top-left corner at the pointer. -->
  <div class="ghost" class:over={drag.over} style="left:{drag.x}px;top:{drag.y}px;width:{drag.w}px;height:{drag.h}px">
    <span><svg viewBox="0 0 16 16" width="14" height="14">{@html TYPES[drag.type].icon}</svg>{drag.type}</span>
  </div>
{/if}

<div class="palette" class:compact={ed.compactPalette}>
  <div class="head first">
    <button class="tool" class:active={ed.tool === null} onclick={() => (ed.tool = null)} title={ed.compactPalette ? 'Pointer' : 'Select and move controls'} data-tool="">
      <svg viewBox="0 0 16 16" width="16" height="16"><path d="M3 1.5v11l3-2.6 2 4.3 1.8-.8-2-4.2h4z" fill="none" stroke="currentColor" stroke-linejoin="round" /></svg>
      {#if !ed.compactPalette}Pointer{/if}
    </button>
    <!-- < only the icons, three to a row; > the icons with their names -->
    <button class="size" class:on={ed.compactPalette} aria-pressed={ed.compactPalette} title="Only the icons" onclick={() => setCompactPalette(true)}>
      <svg viewBox="0 0 16 16" width="10" height="10"><path d="M10 3L5 8l5 5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
    </button>
    <button class="size" class:on={!ed.compactPalette} aria-pressed={!ed.compactPalette} title="The icons with their names" onclick={() => setCompactPalette(false)}>
      <svg viewBox="0 0 16 16" width="10" height="10"><path d="M6 3l5 5-5 5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
    </button>
  </div>
  {#each sections as s}
    <button class="section" aria-expanded={open[s.id]} data-section={s.id} onclick={() => (open[s.id] = !open[s.id])}>
      <svg class="chevron" class:closed={!open[s.id]} viewBox="0 0 16 16" width="12" height="12"><path d="M4 6l4 4 4-4" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" /></svg>
      {s.label}
    </button>
    {#if open[s.id]}
      <div class="tools">
        {#each s.types as type}
          {#if type === MENUBAR}
            <button class="tool" data-tool={MENUBAR} title={ed.compactPalette ? MENUBAR : MENUBAR_ROLE} aria-label={MENUBAR} onclick={menuBar}>
              <svg viewBox="0 0 16 16" width="16" height="16">{@html MENUBAR_ICON}</svg>
              {#if !ed.compactPalette}{MENUBAR}{/if}
            </button>
          {:else}
          <button
            class="tool"
            class:active={ed.tool === type}
            data-tool={type}
            title={ed.compactPalette ? type : ROLES[type]}
            aria-label={type}
            onpointerdown={(e) => pointerDown(e, type)}
            onclick={() => click(type)}
            ondblclick={() => drop(type)}
          >
            <svg viewBox="0 0 16 16" width="16" height="16">{@html TYPES[type].icon}</svg>
            {#if !ed.compactPalette}{type}{/if}
          </button>
          {/if}
        {/each}
      </div>
    {/if}
  {/each}
</div>

<style>
  .palette {
    display: flex;
    flex-direction: column;
    gap: 1px;
    padding: 10px;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 1px;
  }
  .head .tool {
    flex: 1;
    min-width: 0;
  }
  .tools {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .compact .tools {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 2px;
  }
  .compact .tool {
    justify-content: center;
    padding: 8px 0;
  }
  .compact {
    padding: 10px 6px;
  }
  .compact .section {
    gap: 4px;
    padding-right: 2px;
    letter-spacing: 0.02em;
  }
  .size {
    flex: none;
    display: grid;
    place-items: center;
    width: 16px;
    height: 28px;
    padding: 0;
    border: 0;
    border-radius: 3px;
    background: none;
    color: var(--muted);
  }
  .size:hover {
    background: var(--hover);
    color: var(--text);
  }
  .size.on {
    color: var(--accent);
  }
  .section {
    margin-top: 10px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 4px;
    border: 0;
    border-radius: var(--radius);
    background: none;
    color: var(--muted);
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    text-align: left;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .section:hover {
    background: var(--hover);
    color: var(--text);
  }
  .chevron {
    transition: transform 0.12s;
  }
  .chevron.closed {
    transform: rotate(-90deg);
  }
  .tool {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 6px 8px;
    border: 0;
    border-radius: var(--radius);
    background: none;
    text-align: left;
  }
  .tool:hover {
    background: var(--hover);
  }
  .tool.active {
    background: var(--accent-soft);
    color: var(--accent);
  }
  svg {
    flex: none;
    fill: currentColor;
  }
  .tool {
    touch-action: none;
  }
  .ghost {
    position: fixed;
    z-index: 900;
    pointer-events: none;
    border: 1.5px dashed var(--muted);
    border-radius: 4px;
    background: rgba(37, 99, 235, 0.06);
    opacity: 0.85;
  }
  .ghost.over {
    border-color: #16a34a;
    background: rgba(22, 163, 74, 0.08);
  }
  .ghost span {
    position: absolute;
    left: 0;
    top: -22px;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 1px 6px;
    border-radius: 4px;
    background: var(--panel);
    color: var(--text);
    font-size: 11px;
    white-space: nowrap;
    box-shadow: 0 1px 4px rgba(0, 0, 0, 0.2);
  }
</style>
