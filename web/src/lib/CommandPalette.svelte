<script lang="ts">
  import { filterCommands, type PaletteCommand } from './palette';

  let { commands, onRun, onClose }: {
    commands: PaletteCommand[];
    onRun: (command: PaletteCommand) => void;
    onClose: () => void;
  } = $props();

  let query = $state('');
  let activeIndex = $state(0);
  let filtered = $derived(filterCommands(commands, query));

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      onClose();
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      activeIndex = Math.min(activeIndex + 1, Math.max(filtered.length - 1, 0));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      activeIndex = Math.max(activeIndex - 1, 0);
    } else if (e.key === 'Enter') {
      const cmd = filtered[activeIndex];
      if (cmd) {
        onRun(cmd);
        onClose();
      }
    }
  }
</script>

<div class="palette-overlay" role="presentation" onclick={onClose}>
  <div
    class="palette"
    role="dialog"
    aria-modal="true"
    aria-label="Command palette"
    onclick={(e) => e.stopPropagation()}
    onkeydown={onKeydown}
  >
    <input
      type="text"
      placeholder="Type a command or client name…"
      aria-label="Command search"
      bind:value={query}
      oninput={() => (activeIndex = 0)}
      autofocus
    />
    <div role="listbox" aria-label="Commands">
      {#each filtered as cmd, i}
        <button
          type="button"
          class="palette-item {i === activeIndex ? 'active' : ''}"
          role="option"
          aria-selected={i === activeIndex}
          id="palette-item-{cmd.id}"
          onclick={() => { onRun(cmd); onClose(); }}
          onmouseenter={() => (activeIndex = i)}
          style="width:100%;text-align:left;background:transparent;border:0;color:inherit;font:inherit"
        >
          <span>{cmd.label}</span>
          <span class="hint">{cmd.hint}</span>
        </button>
      {/each}
      {#if filtered.length === 0}
        <div class="empty" style="border:0">No matching commands.</div>
      {/if}
    </div>
  </div>
</div>
