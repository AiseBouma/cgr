<script lang="ts" module>
  import type { IconName } from './icons';

  export interface Command {
    label: string;
    /** Shown instead of label where the group already says what it is about (label stays the accessible name); '' shows only the icon. */
    short?: string;
    /** Every button has one; a colour control can do without, it shows its swatch. */
    icon?: IconName;
    action: () => void;
    /** Shown in the tooltip, with the shortcut if there is one. */
    hint?: string;
    shortcut?: string;
    disabled?: boolean;
    /** Draws the button as switched on. */
    active?: boolean;
    /** The width of the control in pixels (a text field, number or drop-down), for a row of groups that must fit. */
    width?: number;
    /** Large buttons show the icon above the label; the rest stack in threes. */
    large?: boolean;
    primary?: boolean;
    /** Instead of a button: a drop-down or a colour picker, with the icon and label before it. */
    control?:
      | { type: 'select'; value: string; options: { value: string; label: string }[]; onchange: (value: string) => void }
      | { type: 'color'; value: string; onchange: (value: string) => void }
      /** A colour that may also be a palette colour (brand.primary). */
      | { type: 'named-color'; value: string; onchange: (value: string) => void }
      /** Text with suggestions (a datalist); applied on Enter or when the field is left. */
      | { type: 'text'; value: string; placeholder?: string; suggestions: { value: string; label: string }[]; onchange: (value: string) => void }
      /** A number in a field, within min and max; unit is shown after it. Applied on Enter or when the field is left. */
      | { type: 'number'; value: number; min: number; max: number; unit?: string; onchange: (value: number) => void }
      /** A column of radio buttons, one per option. */
      | { type: 'radio'; value: string; options: { value: string; label: string }[]; onchange: (value: string) => void };
  }
  export interface Group {
    label: string;
    commands: Command[];
  }
  export interface Tab {
    label: string;
    groups: Group[];
  }
</script>

<script lang="ts">
  // A ribbon in the style of Word: tabs along the top, each showing groups
  // of commands with the group name underneath.
  import logo from './assets/logo.png';
  import ColorPicker from './ColorPicker.svelte';
  import { ICONS } from './icons';

  let { tabs, title = '' }: { tabs: Tab[]; title?: string } = $props();
  let current = $state('Home');

  // The open list of a text field with suggestions (fixed on the screen, so the ribbon does not cut it off).
  type TextControl = { value: string; suggestions: { value: string; label: string }[]; onchange: (value: string) => void };
  let combo = $state<{ owner: TextControl; x: number; y: number; w: number } | null>(null);

  function toggleCombo(button: HTMLElement, ctl: TextControl) {
    if (combo?.owner === ctl) return void (combo = null);
    const r = button.closest('.combo')!.getBoundingClientRect();
    combo = { owner: ctl, x: r.left, y: r.bottom + 2, w: Math.max(r.width, 240) };
  }

  function pick(value: string) {
    const owner = combo?.owner;
    combo = null;
    owner?.onchange(value);
  }

  function comboOutside(e: PointerEvent) {
    if (combo && !(e.target as HTMLElement).closest?.('.combo-list, .combo-open')) combo = null;
  }
  const tab = $derived(tabs.find((t) => t.label === current) ?? tabs[0]);
</script>

{#snippet radios(c: Command)}
  {#if c.control?.type === 'radio'}
    {@const ctl = c.control}
    <div class="radios" class:disabled={c.disabled} role="radiogroup" aria-label={c.label} title={c.hint ?? c.label}>
      {#each ctl.options as o}
        <label>
          <input type="radio" name="ribbon-{c.label}" value={o.value} checked={ctl.value === o.value} disabled={c.disabled} onchange={() => ctl.onchange(o.value)} />
          {o.label}
        </label>
      {/each}
    </div>
  {/if}
{/snippet}

{#snippet control(c: Command)}
  <label class="ctl" class:disabled={c.disabled} class:swatch={!c.icon} class:bare={c.short === ''} title={c.hint ?? c.label}>
    {#if c.icon}<svg viewBox="0 0 24 24" width="16" height="16"><path d={ICONS[c.icon]} /></svg>{/if}
    {#if !c.icon && c.control?.type === 'color'}
      <input type="color" value={c.control.value} disabled={c.disabled} aria-label={c.label} oninput={(e) => (c.control as { onchange: (v: string) => void }).onchange(e.currentTarget.value)} />
    {/if}
    {#if c.short !== ''}<span>{c.short ?? c.label}</span>{/if}
    {#if c.control?.type === 'select'}
      <select value={c.control.value} disabled={c.disabled} aria-label={c.label} style={c.width ? `width:${c.width}px;min-width:0` : undefined} onchange={(e) => (c.control as { onchange: (v: string) => void }).onchange(e.currentTarget.value)}>
        {#each c.control.options as o}<option value={o.value}>{o.label}</option>{/each}
      </select>
    {:else if c.control?.type === 'text'}
      {@const ctl = c.control}
      <!-- A text field with a list of its own: a datalist would only offer what matches the text in the field. -->
      <span class="combo" style={c.width ? `width:${c.width}px` : undefined}>
        <input type="text" value={ctl.value} placeholder={ctl.placeholder ?? ''} disabled={c.disabled} aria-label={c.label} onchange={(e) => ctl.onchange(e.currentTarget.value)} />
        <button type="button" class="combo-open" disabled={c.disabled} aria-label="Choose {c.label}" aria-expanded={combo?.owner === ctl}
          onclick={(e) => { e.preventDefault(); toggleCombo(e.currentTarget, ctl); }}></button>
      </span>
    {:else if c.control?.type === 'number'}
      {@const ctl = c.control}
      <span class="number" style={c.width ? `width:${c.width}px` : undefined}>
        <input type="number" value={ctl.value} min={ctl.min} max={ctl.max} step="1" disabled={c.disabled} aria-label={c.label}
          onchange={(e) => {
            const el = e.currentTarget;
            const v = Number(el.value);
            if (el.value === '' || !isFinite(v)) return void (el.value = String(ctl.value));
            const fixed = Math.min(ctl.max, Math.max(ctl.min, Math.round(v)));
            el.value = String(fixed);
            ctl.onchange(fixed);
          }} />
        {#if ctl.unit}<span class="unit">{ctl.unit}</span>{/if}
      </span>
    {:else if c.control?.type === 'named-color'}
      <ColorPicker value={c.control.value} allowEmpty={false} label={c.label} disabled={c.disabled} onchange={c.control.onchange} />
    {:else if c.control?.type === 'color' && c.icon}
      <input type="color" value={c.control.value} disabled={c.disabled} aria-label={c.label} oninput={(e) => (c.control as { onchange: (v: string) => void }).onchange(e.currentTarget.value)} />
    {/if}
  </label>
{/snippet}

{#snippet button(c: Command)}
  {#if c.control?.type === 'radio'}{@render radios(c)}{:else if c.control}{@render control(c)}{:else}{@render plain(c)}{/if}
{/snippet}

{#snippet plain(c: Command)}
  <button
    class="cmd"
    class:large={c.large}
    class:active={c.active}
    class:primary={c.primary}
    disabled={c.disabled}
    aria-pressed={c.active}
    title={(c.hint ?? c.label) + (c.shortcut ? ` (${c.shortcut})` : '')}
    onclick={c.action}
  >
    <svg viewBox="0 0 24 24" width={c.large ? 26 : 16} height={c.large ? 26 : 16}><path d={c.icon ? ICONS[c.icon] : ''} /></svg>
    <span>{c.label}</span>
  </button>
{/snippet}

<svelte:window onpointerdown={comboOutside} onkeydown={(e) => e.key === 'Escape' && (combo = null)} onresize={() => (combo = null)} />

{#if combo}
  <div class="combo-list" role="listbox" style="left:{combo.x}px;top:{combo.y}px;min-width:{combo.w}px">
    {#each combo.owner.suggestions as o}
      <button type="button" role="option" aria-selected={o.value === combo?.owner.value} class:current={o.value === combo?.owner.value} style="font-family:{o.value}" title={o.value}
        onclick={() => pick(o.value)}>{o.label}</button>
    {/each}
  </div>
{/if}

<div class="ribbon">
  <div class="tabs" role="tablist">
    <img class="logo" src={logo} alt="cgr GUI Designer" title="cgr GUI Designer" />
    {#each tabs as t}
      <button role="tab" aria-selected={t.label === tab.label} class:current={t.label === tab.label} onclick={() => (current = t.label)}>{t.label}</button>
    {/each}
    <span class="title">{title}</span>
  </div>
  <!-- A wide tab scrolls sideways, also with the mouse wheel. -->
  <div
    class="body"
    role="tabpanel"
    onwheel={(e) => {
      const el = e.currentTarget;
      if (el.scrollWidth > el.clientWidth && Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
        el.scrollLeft += e.deltaY;
        e.preventDefault();
      }
    }}
  >
    {#each tab.groups as g}
      {@const small = g.commands.filter((c) => !c.large)}
      <div class="group">
        <div class="commands">
          {#each g.commands.filter((c) => c.large) as c}{@render button(c)}{/each}
          {#if small.length}
            <div class="stack">{#each small as c}{@render button(c)}{/each}</div>
          {/if}
        </div>
        <div class="group-label">{g.label}</div>
      </div>
    {/each}
  </div>
</div>

<style>
  .ribbon {
    background: var(--panel);
    border-bottom: 1px solid var(--border);
  }
  .tabs {
    display: flex;
    align-items: flex-end;
    gap: 2px;
    padding: 6px 10px 0;
  }
  .logo {
    align-self: center;
    width: 26px;
    height: 26px;
    margin: 0 8px 2px 0;
  }
  .tabs button {
    padding: 6px 14px 7px;
    border: 0;
    border-bottom: 2px solid transparent;
    background: none;
    color: var(--muted);
  }
  .tabs button:hover {
    color: var(--text);
  }
  .tabs button.current {
    border-bottom-color: var(--accent);
    color: var(--accent);
    font-weight: 600;
  }
  .title {
    flex: 1;
    padding: 6px 4px 7px;
    color: var(--muted);
    text-align: right;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* The groups have a fixed height and the body takes theirs: a tab wider
     than the window gets a horizontal scrollbar below them, and the ribbon
     grows by its height instead of scrolling vertically. */
  .body {
    display: flex;
    padding: 6px 6px 4px;
    border-top: 1px solid var(--border);
    overflow-x: auto;
    overflow-y: hidden;
  }
  .body > .group {
    flex: none;
    height: 86px;
  }
  .group {
    display: flex;
    flex-direction: column;
    padding: 0 8px;
    border-right: 1px solid var(--border);
  }
  .group:last-child {
    border-right: 0;
  }
  .commands {
    flex: 1;
    display: flex;
    align-items: stretch;
    gap: 2px;
  }
  .stack {
    display: grid;
    grid-auto-flow: column;
    grid-template-rows: repeat(3, 1fr);
    gap: 0 2px;
  }
  .group-label {
    padding-top: 2px;
    color: var(--muted);
    font-size: 11px;
    text-align: center;
    white-space: nowrap;
  }
  .cmd {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--radius);
    background: none;
    white-space: nowrap;
  }
  .cmd.large {
    flex-direction: column;
    justify-content: center;
    gap: 5px;
    min-width: 58px;
    padding: 4px 8px;
  }
  .cmd:hover:not(:disabled) {
    background: var(--hover);
  }
  .cmd.active {
    background: var(--accent-soft);
    color: var(--accent);
  }
  .cmd.primary {
    color: var(--accent);
  }
  .cmd:disabled {
    color: var(--muted);
    opacity: 0.5;
  }
  .ctl {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 6px;
    white-space: nowrap;
  }
  .ctl span {
    min-width: 40px;
  }
  .radios {
    display: flex;
    flex-direction: column;
    justify-content: space-around;
    padding: 0 8px 0 2px;
    white-space: nowrap;
  }
  .radios label {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .radios input {
    margin: 0;
    accent-color: var(--accent);
  }
  .radios.disabled {
    color: var(--muted);
    opacity: 0.5;
  }
  .ctl.swatch {
    padding: 0 4px;
  }
  .ctl.swatch span {
    min-width: 0;
  }
  .ctl.swatch input[type='color'] {
    width: 22px;
    height: 20px;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: 4px;
  }
  .ctl.bare select {
    min-width: 0;
    width: 82px;
  }
  .ctl.disabled {
    color: var(--muted);
    opacity: 0.5;
  }
  .ctl select {
    height: 22px;
    min-width: 92px;
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--panel);
  }
  .ctl input[type='text'] {
    width: 150px;
    height: 22px;
    padding: 0 6px;
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--panel);
    color: inherit;
    font: inherit;
  }
  .combo {
    display: flex;
    align-items: stretch;
    height: 22px;
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--panel);
  }
  .ctl .combo input[type='text'] {
    flex: 1;
    min-width: 0;
    width: auto;
    height: auto;
    border: 0;
    background: none;
  }
  .combo-open {
    flex: none;
    width: 20px;
    padding: 0;
    border: 0;
    border-left: 1px solid var(--border);
    border-radius: 0 4px 4px 0;
    background: none;
    cursor: pointer;
  }
  .combo-open::after {
    content: '';
    display: block;
    margin: 0 auto;
    width: 0;
    height: 0;
    border: 4px solid transparent;
    border-top-color: currentColor;
    transform: translateY(2px);
  }
  .combo-open:hover {
    background: var(--hover);
  }
  .combo-list {
    position: fixed;
    z-index: 100;
    max-height: 320px;
    overflow: auto;
    padding: 4px;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--panel);
    box-shadow: var(--shadow);
  }
  .combo-list button {
    display: block;
    width: 100%;
    padding: 5px 10px;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--text);
    font-size: 14px;
    text-align: left;
    white-space: nowrap;
    cursor: pointer;
  }
  .combo-list button:hover {
    background: var(--hover);
  }
  .combo-list button.current {
    background: var(--accent-soft);
    color: var(--accent);
  }
  .ctl .number {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .ctl input[type='number'] {
    width: 58px;
    height: 22px;
    padding: 0 4px 0 6px;
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--panel);
    color: inherit;
    font: inherit;
  }
  .ctl .unit {
    min-width: 0;
    color: var(--muted);
  }
  .ctl input[type='color'] {
    width: 40px;
    height: 22px;
    padding: 0 2px;
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--panel);
  }
  svg {
    flex: none;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.7;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
</style>
