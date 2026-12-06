<script lang="ts">
  // The menu editor: the menu bar of the window as a tree of menus, commands and separators, with the properties of
  // the entry selected. Opened with MenuBar in the components panel or a click on the menu bar above the GUI.
  import { ed, endCoalesce } from './designer.svelte';
  import {
    addEntry,
    addSubmenu,
    deleteEntry,
    find,
    flatMenu,
    indent,
    indentProblem,
    menuEd,
    moveEntry,
    outdent,
    outdentProblem,
    plainCaption,
    setCaption,
    setEnabled,
    setMenuHandler,
    setName,
    setShortcut,
    shortcutOf,
  } from './menu.svelte';
  import { goToMenuHandler } from './project.svelte';
  import type { MenuEntry } from './types';

  const rows = $derived(flatMenu());
  const current = $derived(find(menuEd.selected)?.entry);
  const place = $derived(find(menuEd.selected));
  let error = $state('');

  // Another entry: no old error.
  $effect(() => {
    void menuEd.selected;
    error = '';
  });

  /** Commits a field: an error stays below the fields and the field gets its old value back. */
  function commit(input: HTMLInputElement, result: string, old: string) {
    error = result;
    if (result) input.value = old;
  }

  function shortcutKeys(e: KeyboardEvent, entry: MenuEntry) {
    // With Ctrl or Alt, or a function key, the keys pressed are the shortcut.
    if (!(e.ctrlKey || e.altKey || e.metaKey || /^F([1-9]|1[0-9]|2[0-4])$/.test(e.key))) return;
    const s = shortcutOf(e);
    if (!s) return;
    e.preventDefault();
    e.stopPropagation();
    const input = e.currentTarget as HTMLInputElement;
    input.value = s;
    commit(input, setShortcut(entry, s), entry.shortcut);
  }

  const kindLabel = { menu: 'Menu', command: 'Command', separator: 'Separator' };
</script>

<div class="overlay">
  <div class="menued" role="dialog" aria-label="Menu bar" data-testid="menu-editor">
    <div class="head">
      <div class="dialog-title">Menu bar</div>
      <span class="note">The menu bar of the window. A command runs its handler, and is <code>g.Name</code> in the code.</span>
    </div>
    <div class="body">
      <div class="left">
        <div class="tools">
          <button onclick={() => addEntry('menu')} title="A menu in the menu bar (File, Edit, ...)">+ Menu</button>
          <button onclick={() => addEntry('command')} title="A command: into the selected menu, or after the selected entry">+ Command</button>
          <button onclick={() => addEntry('separator')} title="A line between commands">+ Separator</button>
          <button onclick={addSubmenu} title="A menu inside the selected menu">+ Submenu</button>
        </div>
        <div class="list" role="listbox" aria-label="Entries">
          {#each rows as { e, depth } (e.id)}
            <button
              role="option"
              aria-selected={e.id === menuEd.selected}
              class="entry {e.kind}"
              class:on={e.id === menuEd.selected}
              class:off={e.kind === 'command' && !e.enabled}
              style="padding-left:{10 + depth * 18}px"
              onclick={() => (menuEd.selected = e.id)}
            >
              {#if e.kind === 'separator'}
                <span class="line"></span>
              {:else}
                <span class="caption">{plainCaption(e.caption) || '(no caption)'}{e.kind === 'menu' && depth > 0 ? ' ▸' : ''}</span>
                {#if e.kind === 'command'}<span class="short">{e.shortcut}</span>{/if}
              {/if}
            </button>
          {:else}
            <p class="empty">No menu bar yet. Add a menu (File), then its commands.</p>
          {/each}
        </div>
        <div class="tools">
          <button onclick={() => moveEntry(-1)} disabled={!place || place.index === 0} title="Up among its neighbours">↑</button>
          <button onclick={() => moveEntry(1)} disabled={!place || place.index === place.list.length - 1} title="Down among its neighbours">↓</button>
          <button onclick={outdent} disabled={!place || outdentProblem() !== ''} title="Out of its menu: {outdentProblem() || 'after that menu'}">←</button>
          <button onclick={indent} disabled={!place || indentProblem() !== ''} title="Into the menu above it: {indentProblem() || 'at its end'}">→</button>
          <button class="danger" onclick={deleteEntry} disabled={!place} title="Delete (a menu with everything in it)">Delete</button>
        </div>
      </div>
      <div class="right">
        {#if current}
          {@const e = current}
          <div class="kind">{kindLabel[e.kind]}</div>
          {#if e.kind !== 'separator'}
            <label>
              <span>Caption</span>
              <input
                type="text"
                value={e.caption}
                data-field="caption"
                onfocus={endCoalesce}
                oninput={(ev) => setCaption(e, ev.currentTarget.value)}
              />
            </label>
            <p class="help">&amp; before a letter makes it the one for Alt: <code>&amp;File</code>, <code>Save &amp;as…</code>.</p>
          {/if}
          {#if e.kind === 'command'}
            <label>
              <span>Name</span>
              <input type="text" value={e.name} data-field="name" onchange={(ev) => commit(ev.currentTarget, setName(e, ev.currentTarget.value), e.name)} />
            </label>
            <label>
              <span>Shortcut</span>
              <input
                type="text"
                value={e.shortcut}
                placeholder="press keys, or type Ctrl+O"
                data-field="shortcut"
                onkeydown={(ev) => shortcutKeys(ev, e)}
                onchange={(ev) => commit(ev.currentTarget, setShortcut(e, ev.currentTarget.value), e.shortcut)}
              />
            </label>
            <label>
              <span>Handler</span>
              <span class="pair">
                <input type="text" value={e.handler} placeholder="(none)" data-field="handler" onchange={(ev) => commit(ev.currentTarget, setMenuHandler(e, ev.currentTarget.value), e.handler)} />
                <button class="goto" title="Open the handler in VS Code" aria-label="Open the handler in VS Code" onclick={() => goToMenuHandler(e)}>&lt;/&gt;</button>
              </span>
            </label>
            <label class="check">
              <input type="checkbox" checked={e.enabled} data-field="enabled" onchange={(ev) => setEnabled(e, ev.currentTarget.checked)} />
              <span>Enabled</span>
            </label>
            <p class="help">
              In the code: <code>g.{e.name}.setEnabled(false)</code>, <code>g.{e.name}.setCaption("…")</code>. A handler can be
              shared with a Button: give both the same name.
            </p>
          {:else if e.kind === 'menu'}
            <p class="help">{e.items.length ? `${e.items.length} entries.` : 'Empty: add commands with + Command.'}</p>
          {/if}
          {#if error}<p class="error" role="alert">{error}</p>{/if}
        {:else}
          <p class="help">Select an entry to change it.</p>
        {/if}
      </div>
    </div>
    <div class="dialog-buttons">
      <!-- svelte-ignore a11y_autofocus -->
      <button autofocus onclick={() => (menuEd.open = false)}>Close</button>
    </div>
  </div>
</div>

<style>
  .menued {
    display: flex;
    flex-direction: column;
    gap: 12px;
    width: 760px;
    max-width: calc(100vw - 40px);
    height: 500px;
    max-height: calc(100vh - 40px);
    padding: 18px 20px;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--panel);
    box-shadow: var(--shadow);
  }
  .head {
    display: flex;
    align-items: baseline;
    gap: 12px;
  }
  .note,
  .help {
    color: var(--muted);
    font-size: 12px;
  }
  .help {
    margin: 2px 0 8px;
  }
  .body {
    flex: 1;
    display: flex;
    gap: 16px;
    min-height: 0;
  }
  .left {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .right {
    width: 300px;
    overflow: auto;
  }
  .tools {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .tools button,
  .goto {
    height: 26px;
    padding: 0 8px;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: none;
    color: inherit;
    font: inherit;
  }
  .tools button:disabled {
    opacity: 0.45;
  }
  .tools button.danger {
    margin-left: auto;
  }
  .list {
    flex: 1;
    overflow: auto;
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  .entry {
    display: flex;
    align-items: center;
    width: 100%;
    min-height: 26px;
    padding: 2px 10px;
    border: none;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
  }
  .entry.menu {
    font-weight: 600;
  }
  .entry.off .caption {
    color: var(--muted);
  }
  .entry.on {
    background: var(--accent-soft);
  }
  .caption {
    flex: 1;
  }
  .short {
    color: var(--muted);
    font-size: 12px;
  }
  .line {
    flex: 1;
    border-top: 1px solid var(--border);
  }
  .empty {
    padding: 12px;
    color: var(--muted);
  }
  .kind {
    margin-bottom: 8px;
    font-weight: 600;
  }
  label {
    display: grid;
    grid-template-columns: 70px 1fr;
    align-items: center;
    gap: 8px;
    margin-bottom: 6px;
  }
  label.check {
    display: flex;
  }
  label input[type='text'] {
    min-width: 0;
    height: 26px;
    padding: 0 6px;
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--panel);
    color: inherit;
    font: inherit;
  }
  .pair {
    display: flex;
    gap: 4px;
  }
  .pair input {
    flex: 1;
  }
  .error {
    color: #dc2626;
    font-size: 12px;
  }
</style>
