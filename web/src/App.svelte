<script lang="ts">
  const gates = [
    { name: 'Gate 1', detail: 'Application bootstrap', state: 'active' },
    { name: 'Gate 2', detail: 'Architecture-critical integration', state: 'pending' },
    { name: 'Gate 3', detail: 'Security-sensitive product', state: 'pending' },
  ];
</script>

<main>
  <header>
    <p class="eyebrow">Agenrail</p>
    <h1>Control plane for client AI agents</h1>
    <p class="lede">
      This is the embedded Svelte placeholder shipped with the Gate 1 application bootstrap.
      Product surfaces arrive only after their architecture and security gates pass.
    </p>
  </header>

  <section class="gates" aria-label="Implementation gates">
    {#each gates as gate}
      <article class={gate.state === 'active' ? 'active' : ''}>
        <span class="gate-name">{gate.name}</span>
        <span class="gate-detail">{gate.detail}</span>
        <span class="gate-state">{gate.state}</span>
      </article>
    {/each}
  </section>

  <footer>
    <span>Self-hosted</span>
    <span>PocketBase embedded</span>
    <span>No secrets or agent execution in this build</span>
  </footer>
</main>
