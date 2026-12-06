<script lang="ts">
  // Renders one control with the same markup and classes the generator
  // emits (codegen/generate.cgr, controlOpen). Change both together.
  //
  // In the designer (design=true) the control fills the Item wrapper that
  // positions it, and `children` supplies the wrapped child controls. In the
  // preview it positions itself and renders its own children.
  import type { Snippet } from 'svelte';
  import { byId, childrenOf, ed, onSelectionPath, pagesOf, shownPage } from './designer.svelte';
  import { badgeClass, containerStyle, flexRow, layoutOf, lookStyle, marginStyle, placement } from './layout';
  import { loadingSVG } from './loading';
  import { splitterDrag } from './splitter';
  import { SCRIPTED } from './widgets';
  import { WIDGETS, buildWidget, wireWidget } from '../../codegen/widgets.js';

  /** Draws a widget of codegen/widgets.js; live (the preview) it also reacts to the user. */
  function scripted(node: HTMLElement, a: { kind: string; props: Record<string, unknown>; live: boolean }) {
    const pick = (b: typeof a) => Object.fromEntries(WIDGETS[b.kind].props.map((k) => [k, b.props[k]]));
    buildWidget(node, a.kind, pick(a));
    if (a.live) wireWidget(node, () => {});
    return { update: (b: typeof a) => buildWidget(node, b.kind, pick(b)) };
  }
  import type { Widget } from './types';
  import { TYPES, checkAttrs } from './widgets';
  import WidgetView from './WidgetView.svelte';

  let { w, design = false, children, off = false }: { w: Widget; design?: boolean; children?: Snippet; off?: boolean } = $props();
  // Pages in the preview: the page of the tab clicked (the designer shows the one shownPage gives).
  let previewPage = $state<string | null>(null);
  const activePage = $derived(w.type !== 'Pages' ? '' : (!design && previewPage) || shownPage(w));

  const p = $derived(w.props);
  const parent = $derived(byId(w.parent));
  const style = $derived(
    // In the designer the Item around it has the position and margin.
    // Relative, so an Item sized 'auto' takes the size of what it shows.
    (design ? 'position:relative;left:0;top:0;width:100%;height:100%' : placement(w, parent) + marginStyle(w)) +
      containerStyle(w) +
      lookStyle(w) +
      (!design && (p.visible === false || off) ? ';display:none' : ''),
  );
  const flow = $derived(!design && (layoutOf(parent) === 'flex' || layoutOf(parent) === 'grid') ? 'wf-flow' : '');
  const disabled = $derived(p.enabled === false);
  // Same rule as controlOpen in codegen/generate.cgr: these have no disabled state of their own.
  const greyed = $derived(disabled && ['Label', 'CheckBox', 'RadioButton', 'ProgressBar', 'Image', 'Splitter', 'Loading', 'FileChooser', 'GroupBox', 'Panel', 'FlexBox', 'GridBox', 'Indicator', 'Collapse', 'Pages', 'Page', 'Card', 'Accordion', 'Toolbar', ...SCRIPTED].includes(w.type));
  // A Splitter in a row is a vertical bar, in a column a horizontal one.
  const across = $derived(parent && layoutOf(parent) === 'flex' && !flexRow(parent) ? 'wf-splitter-h' : 'wf-splitter-v');
  // The tooltip in the preview: as in the app (wireHints in codegen/widgets.js, which Canvas starts).
  const title = $derived(design ? undefined : String(p.hint ?? '') || undefined);
  const place = $derived(design || !p.hintPlace || p.hintPlace === 'top' ? undefined : String(p.hintPlace));
  const items = $derived(String(p.items ?? '').split('\n').filter((s) => s !== ''));
  const tab = $derived(design ? -1 : undefined);
  // The input checks, in the preview (a Button with Check input checks them there too; Canvas wires them).
  const checks = $derived(design ? {} : checkAttrs(w));
  // A closed Collapse shows only its header; in the designer it opens while it (or something in it) is selected.
  const shut = $derived(w.type === 'Collapse' && p.open === false && !(design && onSelectionPath(w.id)));
  const box = $derived({ GroupBox: 'wf-group', Panel: 'wf-panel', FlexBox: 'wf-flex', GridBox: 'wf-grid', Indicator: 'wf-indicator', Collapse: 'wf-collapse', Pages: 'wf-pagebox', Page: 'wf-pagepane', Card: 'wf-card', Accordion: 'wf-accordion', Toolbar: 'wf-toolbar' }[w.type as string]);
</script>

{#if TYPES[w.type].container}
  <div class="wf-ctl {box} {flow}" class:wf-closed={shut} data-multiple={w.type === 'Accordion' && p.multiple ? '' : undefined} class:wf-bordered={w.type !== 'GroupBox' && w.type !== 'Indicator' && !!p.framed} class:wf-disabled={greyed} inert={greyed && !design} {style} data-hint={title} data-hint-place={place}>
    {#if w.type === 'GroupBox'}<span>{p.caption}</span>{/if}
    {#if w.type === 'Pages'}
      <div class="wf-tabs wf-pages-tabs" role="tablist">
        {#each pagesOf(w) as pg (pg.id)}
          <!-- In the designer a tab selects its page; in the preview it shows it. -->
          <button type="button" role="tab" class="wf-tab" class:wf-on={pg.id === activePage} style={pg.props.visible === false ? 'display:none' : undefined}
            onpointerdown={(e) => design && e.stopPropagation()}
            onclick={() => (design ? (ed.selection = [pg.id]) : (previewPage = pg.id))}>{pg.props.caption}</button>
        {/each}
      </div>
    {/if}
    {#if w.type === 'Card'}
      <div class="wf-card-head">
        {#if p.avatar}<span class="wf-card-avatar">{p.avatar}</span>{/if}
        <div class="wf-card-titles"><div class="wf-card-title">{p.caption}</div>{#if p.subtitle}<div class="wf-card-subtitle">{p.subtitle}</div>{/if}</div>
      </div>
    {/if}
    {#if w.type === 'Collapse'}<button type="button" class="wf-collapse-head" tabindex={tab}>{p.caption}<span class="wf-caret"></span></button>{/if}
    {#if w.type === 'Indicator'}<span class={badgeClass(w)} style={p.badge === false ? 'display:none' : undefined}>{p.text}</span>{/if}
    {#if children}{@render children()}{:else}{#each childrenOf(w.id) as k (k.id)}<WidgetView w={k} off={w.type === 'Pages' && k.id !== activePage} />{/each}{/if}
  </div>
{:else if w.type === 'Label'}
  <div class="wf-ctl wf-label {flow}" class:wf-disabled={greyed} {style} data-hint={title} data-hint-place={place}>{p.caption}</div>
{:else if w.type === 'Button'}
  <button type="button" class="wf-ctl wf-button {flow}" {style} data-hint={title} data-hint-place={place} data-check={!design && p.check ? '' : undefined} {disabled} tabindex={tab}>{p.caption}</button>
{:else if w.type === 'Edit'}
  <input type={p.password ? 'password' : 'text'} class="wf-ctl wf-edit {flow}" {style} data-hint={title} data-hint-place={place} {disabled} tabindex={tab} value={String(p.text ?? '')} placeholder={String(p.placeholder ?? '')} {...checks} />
{:else if w.type === 'Memo'}
  <textarea class="wf-ctl wf-memo {flow}" {style} data-hint={title} data-hint-place={place} {disabled} tabindex={tab} {...checks} placeholder={String(p.placeholder ?? '')} value={String(p.text ?? '')}></textarea>
{:else if w.type === 'CheckBox'}
  <label class="wf-ctl wf-check {flow}" class:wf-disabled={greyed} {style} data-hint={title} data-hint-place={place} {...checks}><input type="checkbox" checked={!!p.checked} {disabled} tabindex={tab} /><span>{p.caption}</span></label>
{:else if w.type === 'RadioButton'}
  <label class="wf-ctl wf-radio {flow}" class:wf-disabled={greyed} {style} data-hint={title} data-hint-place={place}><input type="radio" name={design ? `design-${w.id}` : String(p.group ?? '')} checked={!!p.checked} {disabled} tabindex={tab} /><span>{p.caption}</span></label>
{:else if w.type === 'ComboBox' || w.type === 'ListBox'}
  <select class="wf-ctl {w.type === 'ComboBox' ? 'wf-combo' : 'wf-list'} {flow}" size={w.type === 'ListBox' ? 2 : undefined} {style} data-hint={title} data-hint-place={place} {disabled} tabindex={tab} {...checks}>
    {#each items as item, i}<option selected={i === p.itemIndex}>{item}</option>{/each}
  </select>
{:else if w.type === 'ProgressBar'}
  <progress class="wf-ctl wf-progress {flow}" class:wf-disabled={greyed} {style} data-hint={title} data-hint-place={place} value={Number(p.value ?? 0)} max={Number(p.max ?? 100)}></progress>
{:else if w.type === 'Slider'}
  <input type="range" class="wf-ctl wf-slider {flow}" {style} data-hint={title} data-hint-place={place} {disabled} tabindex={tab} min={Number(p.min ?? 0)} max={Number(p.max ?? 100)} value={Number(p.value ?? 0)} />
{:else if SCRIPTED.has(w.type)}
  <div class="wf-ctl {WIDGETS[w.type].cls} {flow}" class:wf-disabled={greyed} inert={greyed && !design} {style} data-hint={title} data-hint-place={place} {...checks} use:scripted={{ kind: w.type, props: { ...p }, live: !design }}></div>
{:else if w.type === 'FileChooser'}
  <div class="wf-ctl wf-file {flow}" class:wf-disabled={greyed} {style} data-hint={title} data-hint-place={place} data-mode={String(p.mode ?? 'open')} {...checks}>
    <span class="wf-file-name wf-empty">{p.placeholder}</span><button type="button" class="wf-file-button" {disabled} tabindex={tab}>{p.button}</button>
  </div>
{:else if w.type === 'Loading'}
  <div class="wf-ctl wf-loading {flow}" class:wf-disabled={greyed} {style} data-hint={title} data-hint-place={place} role="status">{@html loadingSVG(p.kind)}</div>
{:else if w.type === 'Splitter'}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="wf-ctl wf-splitter {across} {flow}" class:wf-disabled={greyed} {style} data-hint={title} data-hint-place={place} data-min={Number(p.min ?? 0)} onpointerdown={(e) => !design && splitterDrag(e.currentTarget, e)}></div>
{:else if w.type === 'Image'}
  {#if p.src}
    <img class="wf-ctl wf-image {flow}" class:wf-disabled={greyed} {style} data-hint={title} data-hint-place={place} src={String(p.src)} alt={String(p.alt ?? '')} draggable="false" />
  {:else if design}
    <div class="wf-ctl wf-image-empty" {style}>{w.name}</div>
  {/if}
{/if}
