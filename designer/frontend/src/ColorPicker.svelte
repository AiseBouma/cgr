<script lang="ts">
  // A colour box that offers the palette colours by name (brand.primary,
  // ...) next to a free choice. Used for every colour except those of the
  // Colors tab, which define the palette.
  import { tick } from 'svelte';
  import { ed } from './designer.svelte';
  import { PALETTES, THEME_GROUPS, colorLabel, resolveColor, shownPalette } from './theme';

  let {
    value,
    onchange,
    fallback = '',
    allowEmpty = true,
    label = 'Colour',
    disabled = false,
  }: {
    value: string;
    onchange: (value: string) => void;
    /** What an empty value stands for, a palette name; shown in the swatch. */
    fallback?: string;
    /** Offers Default, which empties the value. */
    allowEmpty?: boolean;
    label?: string;
    disabled?: boolean;
  } = $props();

  let open = $state(false);
  let button = $state<HTMLButtonElement>();
  let panel = $state<HTMLDivElement>();
  let pos = $state({ left: 0, top: 0 });

  const theme = $derived(ed.doc.theme);
  const palette = $derived(shownPalette(theme));
  const shown = $derived(value ? resolveColor(theme, value) : fallback ? resolveColor(theme, fallback) : '');

  /** #rrggbb for the free choice, as the native picker wants it. */
  const hex = (v: string) => {
    if (/^#[0-9a-f]{6}$/i.test(v)) return v;
    if (/^#[0-9a-f]{3}$/i.test(v)) return '#' + [...v.slice(1)].map((c) => c + c).join('');
    const m = /^rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)/i.exec(v);
    return m ? '#' + [m[1], m[2], m[3]].map((n) => Number(n).toString(16).padStart(2, '0')).join('') : '#000000';
  };

  async function toggle() {
    open = !open;
    if (!open) return;
    // Fixed position, so a scrolling panel or the ribbon does not cut it off.
    const r = button!.getBoundingClientRect();
    pos = { left: r.left, top: r.bottom + 4 };
    await tick();
    const p = panel!.getBoundingClientRect();
    if (p.right > innerWidth - 8) pos.left = Math.max(8, innerWidth - 8 - p.width);
    if (p.bottom > innerHeight - 8) pos.top = Math.max(8, r.top - 4 - p.height);
  }

  function choose(v: string) {
    open = false;
    onchange(v);
  }

  function outside(e: PointerEvent) {
    if (open && !panel?.contains(e.target as Node) && !button?.contains(e.target as Node)) open = false;
  }
</script>

<!-- Esc closes the palette and nothing else: caught before the designer's own Esc (deselect). -->
<svelte:window
  onpointerdown={outside}
  onkeydowncapture={(e) => {
    if (open && e.key === 'Escape') {
      open = false;
      e.stopPropagation();
      e.preventDefault();
    }
  }}
/>

<button
  bind:this={button}
  type="button"
  class="swatch"
  class:empty={!shown}
  style:--c={shown || 'transparent'}
  title={value ? value : fallback ? `Empty: ${fallback}` : 'Empty: the item\'s own colour'}
  aria-label={label}
  aria-expanded={open}
  data-color={value}
  {disabled}
  onclick={toggle}
></button>

{#if open}
  <div class="panel" bind:this={panel} role="dialog" aria-label={label} style="left:{pos.left}px;top:{pos.top}px">
    <div class="top">
      {#if allowEmpty}
        <button type="button" class="wide" class:on={!value} onclick={() => choose('')}>Default</button>
      {/if}
      <label class="wide custom" title="Any colour">
        <input type="color" value={hex(value && !value.includes('.') ? value : shown)} onchange={(e) => choose(e.currentTarget.value)} />
        Custom…
      </label>
    </div>
    {#each THEME_GROUPS as g}
      <div class="group">
        <span>{g.label}</span>
        <div class="row">
          {#each g.keys as k}
            {@const name = `${g.group}.${k}`}
            <button
              type="button"
              class="dot"
              class:on={value === name}
              style:--c={palette[g.group][k]}
              title="{name} ({colorLabel(k)}: {palette[g.group][k]})"
              aria-label={name}
              data-token={name}
              onclick={() => choose(name)}
            ></button>
          {/each}
        </div>
      </div>
    {/each}
    <p class="note">Palette colours follow the theme ({PALETTES.find((p) => p.id === theme.show)?.label} shown).</p>
  </div>
{/if}

<style>
  .swatch {
    flex: none;
    width: 22px;
    height: 20px;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--c);
    cursor: pointer;
  }
  /* Empty without a fallback: the item keeps its own colour. */
  .swatch:disabled {
    opacity: 0.4;
    cursor: default;
  }
  .swatch.empty {
    background: linear-gradient(135deg, transparent 45%, #dc2626 45%, #dc2626 55%, transparent 55%), var(--panel);
  }
  .panel {
    position: fixed;
    z-index: 1100;
    /* Ten swatches in a row (User defined); text wraps, also on the ribbon. */
    width: 290px;
    white-space: normal;
    font-size: 13px;
    text-align: left;
    padding: 10px;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--panel);
    box-shadow: var(--shadow);
  }
  .top {
    display: flex;
    gap: 6px;
    margin-bottom: 8px;
  }
  .wide {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    height: 26px;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: none;
    cursor: pointer;
  }
  .wide:hover {
    background: var(--hover);
  }
  .wide.on {
    border-color: var(--accent);
    color: var(--accent);
  }
  .custom input {
    width: 18px;
    height: 16px;
    padding: 0;
    border: 0;
    background: none;
  }
  .group {
    margin-top: 6px;
  }
  .group span {
    color: var(--muted);
    font-size: 11px;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    margin-top: 3px;
  }
  .dot {
    width: 22px;
    height: 22px;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--c);
    cursor: pointer;
  }
  .dot:hover {
    transform: scale(1.12);
  }
  .dot.on {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .note {
    margin: 8px 0 0;
    color: var(--muted);
    font-size: 11px;
  }
</style>
