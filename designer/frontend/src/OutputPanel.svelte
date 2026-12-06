<script lang="ts">
  // Output of "cgrc app dev" and "cgrc app build", below the GUI.
  import { tick } from 'svelte';
  import { proj, stop } from './project.svelte';

  let box = $state<HTMLPreElement>();

  // Follow the output while the view is at the bottom; stay put if the
  // user has scrolled up to read something.
  let follow = true;
  $effect(() => {
    void proj.output.length;
    if (follow) void tick().then(() => box && (box.scrollTop = box.scrollHeight));
  });
</script>

<div class="output" data-testid="output">
  <div class="bar">
    <span class="title">Output</span>
    <span class="state" class:on={proj.running !== ''}>{proj.running ? `cgrc app ${proj.running} is running` : 'idle'}</span>
    <span class="grow"></span>
    {#if proj.running}<button onclick={stop}>Stop</button>{/if}
    <button onclick={() => (proj.output = [])}>Clear</button>
    <button aria-label="Close output" title="Close" onclick={() => (proj.showOutput = false)}>✕</button>
  </div>
  <pre bind:this={box} onscroll={() => box && (follow = box.scrollHeight - box.scrollTop - box.clientHeight < 24)}>{proj.output.join('\n')}</pre>
</div>

<style>
  .output {
    flex: 0 0 190px;
    display: flex;
    flex-direction: column;
    min-height: 0;
    background: var(--panel);
    border-top: 1px solid var(--border);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 8px 4px 12px;
    border-bottom: 1px solid var(--border);
  }
  .title {
    color: var(--muted);
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }
  .state {
    color: var(--muted);
    font-size: 12px;
  }
  .state.on {
    color: var(--accent);
  }
  .grow {
    flex: 1;
  }
  button {
    height: 22px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--radius);
    background: none;
    color: var(--muted);
  }
  button:hover {
    background: var(--hover);
    color: var(--text);
  }
  pre {
    flex: 1;
    min-height: 0;
    margin: 0;
    padding: 8px 12px;
    overflow: auto;
    font: 12px/1.45 ui-monospace, "Cascadia Mono", Consolas, Menlo, monospace;
    user-select: text;
    cursor: text;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
