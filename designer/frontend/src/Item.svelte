<script lang="ts" module>
  import type { Widget } from './types';

  /** Pointer handlers the canvas provides to every item. */
  export interface CanvasActions {
    down(e: PointerEvent, w: Widget): void;
    resize(e: PointerEvent, w: Widget, dir: string): void;
  }
</script>

<script lang="ts">
  // One control on the design surface: the box that positions it, its
  // selection handles, and (for containers) the items inside it.
  import { getContext } from 'svelte';
  import { byId, childrenOf, ed, onSelectionPath, selectedInside, shownPage } from './designer.svelte';
  import Item from './Item.svelte';
  import { layoutOf, marginStyle, placement } from './layout';
  import WidgetView from './WidgetView.svelte';

  let { w }: { w: Widget } = $props();

  const act = getContext<CanvasActions>('canvas');
  const parent = $derived(byId(w.parent));
  const flow = $derived(layoutOf(parent) === 'flex' || layoutOf(parent) === 'grid');
  // Of a Pages container only one page shows.
  const offPage = $derived(w.type === 'Page' && parent?.type === 'Pages' && shownPage(parent) !== w.id);
  const isSel = $derived(ed.selection.includes(w.id));
  // An item that is not Visible is not drawn, as when the app runs, also while it is selected (the inspector still
  // changes it). Only while something in it is selected does it show, outlined, so that item can be changed.
  const invisible = $derived(w.props.visible === false);
  const revealed = $derived(invisible && selectedInside(w.id));
  // A closed Collapse is only its header, unless it (or something in it) is selected (WidgetView).
  const shut = $derived(w.type === 'Collapse' && w.props.open === false && !onSelectionPath(w.id));
  // An item that is only on paper (Print property) shows faded, so it is clear the app does not show it.
  const printOnly = $derived(w.props.print === 'only when printing');
  // A control placed by its container has no Left/Top to drag.
  // A Splitter takes its size from its FlexBox and its Thickness.
  const handles = $derived(w.type === 'Splitter' || w.type === 'Page' ? [] : flow ? ['e', 'se', 's'] : ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w']);
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="item"
  class:flow
  class:selected={isSel}
  class:hidden={(invisible && !revealed) || offPage}
  class:revealed
  class:printonly={printOnly}
  class:droptarget={ed.dropTarget === w.id}
  data-name={w.name}
  data-id={w.id}
  style={placement(w, parent) + marginStyle(w) + (shut ? ';height:38px' : '')}
  onpointerdown={(e) => act.down(e, w)}
>
  <WidgetView {w} design>
    {#each childrenOf(w.id) as k (k.id)}<Item w={k} />{/each}
  </WidgetView>
  {#if isSel}
    {#each handles as dir}
      {#if ed.selection.length === 1}
        <span class="handle {dir}" data-dir={dir} onpointerdown={(e) => act.resize(e, w, dir)}></span>
      {:else if dir.length === 2}
        <span class="handle multi {dir}"></span>
      {/if}
    {/each}
  {/if}
</div>

<style>
  .item {
    position: absolute;
    cursor: move;
    pointer-events: auto;
  }
  .item.flow {
    position: relative;
    flex: none;
  }
  .item.hidden {
    display: none;
  }
  .item.revealed {
    outline: 1.5px dashed #d97706;
    outline-offset: 1px;
  }
  .item.printonly {
    opacity: 0.55;
    outline: 1px dotted #7c3aed;
  }
  .item.selected {
    outline: 1.5px solid #2563eb;
    outline-offset: 0;
  }
  .item.droptarget {
    outline: 2px solid #16a34a;
    background: rgba(22, 163, 74, 0.08);
  }
  .handle {
    position: absolute;
    width: 8px;
    height: 8px;
    background: #fff;
    border: 1.5px solid #2563eb;
    border-radius: 2px;
    z-index: 5;
  }
  .handle.nw { left: -5px; top: -5px; cursor: nwse-resize; }
  .handle.n { left: calc(50% - 4px); top: -5px; cursor: ns-resize; }
  .handle.ne { right: -5px; top: -5px; cursor: nesw-resize; }
  .handle.e { right: -5px; top: calc(50% - 4px); cursor: ew-resize; }
  .handle.se { right: -5px; bottom: -5px; cursor: nwse-resize; }
  .handle.s { left: calc(50% - 4px); bottom: -5px; cursor: ns-resize; }
  .handle.sw { left: -5px; bottom: -5px; cursor: nesw-resize; }
  .handle.w { left: -5px; top: calc(50% - 4px); cursor: ew-resize; }
  .handle.multi {
    background: #c7d7fb;
    cursor: move;
  }
</style>
