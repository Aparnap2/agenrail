<script lang="ts">
  import { onMount } from 'svelte';
  import {
    Api, ApiError, formatMicros, statusKind,
    type Approval, type AuditEvent, type Client, type DocumentFile,
    type KnowledgeHit, type SecretView, type Spend, type Step,
  } from './api';

  let { client, api, onClose, onChanged }: {
    client: Client;
    api: Api;
    onClose: () => void;
    onChanged: () => void;
  } = $props();

  let tab = $state<'overview' | 'secrets' | 'knowledge' | 'runs' | 'approvals'>('overview');
  let busy = $state(false);
  let error = $state('');
  let spend = $state<Spend | null>(null);
  let secrets = $state<SecretView[]>([]);
  let secretSlot = $state('');
  let secretPurpose = $state('tool-execution');
  let secretValue = $state('');
  let documents = $state<DocumentFile[]>([]);
  let searchQuery = $state('');
  let hits = $state<KnowledgeHit[]>([]);
  let steps = $state<Step[]>([]);
  let approvals = $state<Approval[]>([]);
  let auditStepId = $state('');
  let audit = $state<AuditEvent[]>([]);

  async function act(fn: () => Promise<unknown>, after?: () => void) {
    busy = true;
    error = '';
    try {
      await fn();
      after?.();
      onChanged();
    } catch (e) {
      error = e instanceof ApiError ? e.code : 'request_failed';
    } finally {
      busy = false;
    }
  }

  async function loadTab() {
    error = '';
    try {
      if (tab === 'overview') spend = await api.spend(client.id);
      if (tab === 'secrets') secrets = await api.listSecrets(client.id);
      if (tab === 'knowledge') documents = await api.listDocuments(client.id);
      if (tab === 'runs') steps = await api.listStepsForClient(client.id);
      if (tab === 'approvals') {
        const all = await api.listApprovals();
        approvals = all.filter((a) => a.tenantId === client.id);
      }
    } catch (e) {
      error = e instanceof ApiError ? e.code : 'load_failed';
    }
  }

  onMount(loadTab);
  $effect(() => {
    void tab;
    void loadTab();
  });

  async function transition(to: string) {
    await act(async () => {
      client = await api.transitionClient(client.id, to);
    });
  }

  async function saveSecret() {
    await act(async () => {
      await api.putSecret(client.id, secretSlot, secretPurpose, secretValue);
      secretValue = '';
      secrets = await api.listSecrets(client.id);
    });
  }

  async function upload(ev: Event) {
    const input = ev.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    await act(async () => {
      await api.uploadDocument(client.id, file);
      documents = await api.listDocuments(client.id);
    });
    input.value = '';
  }

  async function doSearch() {
    await act(async () => {
      hits = await api.knowledgeSearch(client.id, searchQuery);
    });
  }

  async function showAudit(step: Step) {
    auditStepId = step.id;
    audit = await api.stepAudit(client.id, step.id).catch(() => []);
  }
</script>

<div class="drawer-overlay" role="presentation" onclick={onClose}></div>
<aside class="drawer" aria-label={`Client ${client.name}`}>
  <div class="drawer-head">
    <div style="flex:1">
      <h1 style="font-size:17px;margin:0">{client.name}</h1>
      <div class="dim mono">{client.slug} · {client.blueprint} {client.blueprintVersion}</div>
    </div>
    <span class="pill {statusKind(client.status)}">{client.status}</span>
    <button class="btn small" onclick={onClose} aria-label="Close client drawer">✕ Close</button>
  </div>

  {#if error}<div class="error-box" role="alert">Request failed: {error}</div>{/if}

  <div class="tabs" role="tablist">
    {#each ['overview', 'secrets', 'knowledge', 'runs', 'approvals'] as t}
      <button class="tab" role="tab" aria-selected={tab === t} onclick={() => (tab = t as typeof tab)}>{t}</button>
    {/each}
  </div>

  {#if tab === 'overview'}
    <div class="row" style="margin-bottom:12px">
      {#if client.status === 'intake'}<button class="btn" disabled={busy} onclick={() => transition('building')}>Start building</button>{/if}
      {#if client.status === 'building'}<button class="btn primary" disabled={busy} onclick={() => transition('live')}>Go live</button>{/if}
      {#if client.status === 'live'}<button class="btn" disabled={busy} onclick={() => transition('paused')}>Pause</button>{/if}
      {#if client.status === 'paused'}<button class="btn primary" disabled={busy} onclick={() => transition('live')}>Resume</button>{/if}
      {#if client.status !== 'offboarded'}<button class="btn danger" disabled={busy} onclick={() => { if (confirm('Offboard this client? It can no longer execute tools.')) transition('offboarded'); }}>Offboard</button>{/if}
    </div>
    {#if spend}
      <h3>Spend</h3>
      <p>
        Used <strong>{formatMicros(spend.usedMicros, spend.currency)}</strong>
        {#if spend.capMicros > 0}of {formatMicros(spend.capMicros, spend.currency)}{/if}
        · actual {formatMicros(spend.actualMicros, spend.currency)} · reserved {formatMicros(spend.reservedMicros, spend.currency)}
        · unmetered {spend.unmeteredCount}
      </p>
      {#if spend.warning80 && !spend.capReached}<div class="banner" style="margin-top:10px">⚠ Budget at 80%+ of cap.</div>{/if}
      {#if spend.capReached}<div class="banner bad" style="margin-top:10px">Budget cap reached — executions are denied.</div>{/if}
    {:else}
      <p class="loading">Loading spend…</p>
    {/if}
    <h3>Blueprint snapshot</h3>
    <pre class="detail">{JSON.stringify(client.snapshot, null, 2)}</pre>
  {/if}

  {#if tab === 'secrets'}
    <p class="dim">Values are encrypted at rest and never shown after save. Test verifies without revealing.</p>
    {#if secrets.length === 0}<div class="empty">No secrets stored for this client.</div>{/if}
    <table>
      <thead><tr><th>Slot</th><th>Purpose</th><th>Ver</th><th>Status</th><th></th></tr></thead>
      <tbody>
        {#each secrets as s}
          <tr>
            <td class="mono">{s.slot}</td><td class="mono">{s.purpose}</td><td>v{s.version}</td>
            <td><span class="pill {statusKind(s.status)}">{s.status}</span></td>
            <td class="row">
              <button class="btn small" disabled={busy} onclick={() => act(async () => { const ok = await api.testSecret(client.id, s.slot, s.purpose); error = ok ? '' : 'test_failed'; })}>Test</button>
              <button class="btn small danger" disabled={busy} onclick={() => { if (confirm(`Revoke ${s.slot}?`)) act(async () => { await api.revokeSecret(client.id, s.slot, s.purpose); secrets = await api.listSecrets(client.id); }); }}>Revoke</button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
    <h2>Add / rotate secret</h2>
    <form onsubmit={(e) => { e.preventDefault(); saveSecret(); }}>
      <div class="field"><label for="secret-slot">Slot</label><input id="secret-slot" type="text" placeholder="provider_key" bind:value={secretSlot} required /></div>
      <div class="field"><label for="secret-purpose">Purpose</label><input id="secret-purpose" type="text" bind:value={secretPurpose} required /></div>
      <div class="field"><label for="secret-value">Value (encrypted immediately, never shown again)</label><input id="secret-value" type="password" autocomplete="off" bind:value={secretValue} required /></div>
      <button class="btn primary" disabled={busy} type="submit">Save secret</button>
    </form>
  {/if}

  {#if tab === 'knowledge'}
    <div class="field">
      <label for="doc-upload">Upload document (PDF/TXT/Markdown)</label>
      <input id="doc-upload" type="file" accept=".pdf,.txt,.md,.json" onchange={upload} disabled={busy} />
    </div>
    {#if documents.length === 0}<div class="empty">No documents yet.</div>{/if}
    <table>
      <thead><tr><th>Name</th><th>Type</th><th>Size</th><th></th></tr></thead>
      <tbody>
        {#each documents as d}
          <tr>
            <td>{d.name}</td><td class="mono">{d.mime}</td><td>{d.size} B</td>
            <td><button class="btn small danger" disabled={busy} onclick={() => { if (confirm('Delete this document and its index?')) act(async () => { await api.deleteDocument(client.id, d.id); documents = await api.listDocuments(client.id); }); }}>Delete</button></td>
          </tr>
        {/each}
      </tbody>
    </table>
    <h2>Search knowledge</h2>
    <form class="row" onsubmit={(e) => { e.preventDefault(); doSearch(); }}>
      <input class="grow-input" type="text" placeholder="Ask the indexed documents…" aria-label="Knowledge search query" bind:value={searchQuery} />
      <button class="btn primary" disabled={busy} type="submit">Search</button>
    </form>
    {#each hits as hit}
      <div class="hit">
        <span class="mono faint">{hit.fileName} · chunk {hit.chunkId} · dist {hit.distance.toFixed(3)}</span>
        <p>{hit.text}</p>
      </div>
    {/each}
  {/if}

  {#if tab === 'runs'}
    {#if steps.length === 0}<div class="empty">No runs for this client yet.</div>{/if}
    <table>
      <thead><tr><th>Tool</th><th>Status</th><th>Summary</th><th></th></tr></thead>
      <tbody>
        {#each steps as step}
          <tr>
            <td class="mono">{step.toolName}</td>
            <td><span class="pill {statusKind(step.status)}">{step.status}</span></td>
            <td>{step.resultSummary || step.error}</td>
            <td><button class="btn small" onclick={() => showAudit(step)}>Audit</button></td>
          </tr>
        {/each}
      </tbody>
    </table>
    {#if auditStepId}
      <h3>Audit — {auditStepId}</h3>
      <div class="timeline">
        {#each audit as ev}
          <div class="timeline-item"><span class="mono">{ev.eventType}</span> <span class="faint mono">{ev.createdAt}</span><pre class="detail">{ev.detail}</pre></div>
        {/each}
        {#if audit.length === 0}<p class="dim">No audit events.</p>{/if}
      </div>
    {/if}
  {/if}

  {#if tab === 'approvals'}
    {#if approvals.length === 0}<div class="empty">No approvals for this client.</div>{/if}
    {#each approvals as a}
      <div class="queue-item">
        <span class="pill {statusKind(a.stepStatus)}">{a.stepStatus}</span>
        <div class="grow"><span class="mono">{a.toolName}</span> <span class="faint mono">digest {a.digest.slice(0, 10)}…</span></div>
        {#if a.status === 'pending'}
          <button class="btn small primary" disabled={busy} onclick={() => act(async () => { await api.approve(a.id); approvals = await api.listApprovals().then((l) => l.filter((x) => x.tenantId === client.id)); })}>Approve</button>
          <button class="btn small" disabled={busy} onclick={() => act(async () => { await api.dispatch(a.id); approvals = await api.listApprovals().then((l) => l.filter((x) => x.tenantId === client.id)); })}>Dispatch</button>
          <button class="btn small danger" disabled={busy} onclick={() => { if (confirm('Reject this approval?')) act(async () => { await api.reject(a.id); approvals = await api.listApprovals().then((l) => l.filter((x) => x.tenantId === client.id)); }); }}>Reject</button>
        {/if}
      </div>
    {/each}
  {/if}
</aside>
