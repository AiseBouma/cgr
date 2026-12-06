<script lang="ts">
  // One value cell of the object inspector. `set` may reject the value by
  // returning a message; the cell then shows the stored value again.
  import { tick } from 'svelte';
  import { endCoalesce } from './designer.svelte';
  import ColorPicker from './ColorPicker.svelte';
  import { ask } from './dialog.svelte';
  import type { PropKind, PropValue } from './types';

  let {
    kind,
    get,
    set,
    placeholder = '',
    options = [],
    live = false,
    fallback = '',
    empty = '(default)',
    ondblclick,
  }: {
    kind: PropKind;
    get: () => PropValue;
    set: (v: PropValue) => string | void;
    placeholder?: string;
    options?: string[];
    /** Apply text while it is typed, not only on Enter or leaving the field. */
    live?: boolean;
    /** For a colour: what an empty value stands for, shown in the swatch (a palette name). */
    fallback?: string;
    /** For a select: how the empty choice shows. */
    empty?: string;
    ondblclick?: () => void;
  } = $props();

  /** A colour chosen in the colour box. */
  async function choose(v: string) {
    const error = set(v);
    if (error) await ask('Invalid value', error);
  }

  async function commit(el: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement, v: PropValue) {
    if (typeof v === 'number' && !isFinite(v)) v = Number(get());
    const error = set(v);
    await tick();
    if (el.type !== 'checkbox') el.value = String(get());
    if (error) await ask('Invalid value', error);
  }
</script>

{#if kind === 'boolean'}
  <label class="bool"><input type="checkbox" checked={!!get()} onchange={(e) => commit(e.currentTarget, e.currentTarget.checked)} />{get() ? 'True' : 'False'}</label>
{:else if kind === 'select'}
  <select value={String(get())} onchange={(e) => commit(e.currentTarget, e.currentTarget.value)}>
    {#each options as o}<option value={o}>{o || empty}</option>{/each}
  </select>
{:else if kind === 'number'}
  <input type="number" value={Number(get())} onchange={(e) => commit(e.currentTarget, e.currentTarget.value === '' ? NaN : Number(e.currentTarget.value))} />
{:else if kind === 'lines'}
  <textarea rows="3" value={String(get())} onfocus={endCoalesce} oninput={(e) => live && set(e.currentTarget.value)} onchange={(e) => commit(e.currentTarget, e.currentTarget.value)}></textarea>
{:else if kind === 'color'}
  <span class="color">
    <ColorPicker value={String(get() ?? '')} {fallback} onchange={choose} />
    <input type="text" list="wgd-theme-colors" value={String(get())} placeholder="(default)" onchange={(e) => commit(e.currentTarget, e.currentTarget.value)} />
  </span>
{:else if kind === 'icon'}
  <span class="icon">
    {#if get()}<img src={String(get())} alt="" />{:else}<span class="none">(none)</span>{/if}
    <button type="button" onclick={() => set('')}>Choose…</button>
  </span>
{:else if kind === 'length'}
  <input type="text" value={String(get())} placeholder="(default)" onfocus={endCoalesce} onchange={(e) => commit(e.currentTarget, e.currentTarget.value)} />
{:else}
  <input type="text" value={String(get())} {placeholder} {ondblclick} onfocus={endCoalesce} oninput={(e) => live && set(e.currentTarget.value)} onchange={(e) => commit(e.currentTarget, e.currentTarget.value)} />
{/if}

<style>
  .icon {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 27px;
    padding: 2px 8px;
  }
  .icon img {
    width: 24px;
    height: 24px;
    object-fit: contain;
  }
  .icon .none {
    color: var(--muted);
  }
  .icon button {
    margin-left: auto;
    padding: 2px 10px;
    font: inherit;
  }
  input[type='text'],
  input[type='number'],
  select,
  textarea {
    display: block;
    width: 100%;
    height: 100%;
    min-height: 27px;
    border: 0;
    padding: 4px 8px;
    appearance: auto;
    font: inherit;
    color: inherit;
    background: transparent;
    outline: none;
  }
  textarea {
    resize: vertical;
  }
  input:focus,
  textarea:focus {
    box-shadow: inset 0 0 0 1.5px var(--accent);
  }
  .bool {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 8px;
    height: 100%;
  }
  .bool input {
    margin: 0;
    accent-color: var(--accent);
  }
  .color {
    display: flex;
    align-items: center;
    padding-left: 6px;
  }
</style>
