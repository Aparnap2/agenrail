<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import {
    Api, ApiError, formatMicros, statusKind,
    type Approval, type Client, type Spend, type Step,
  } from './lib/api';
  import ClientDrawer from './lib/ClientDrawer.svelte';
  import CommandPalette from './lib/CommandPalette.svelte';
  import IntakeView from './lib/IntakeView.svelte';
  import type { PaletteCommand } from './lib/palette';

  const intakeMatch = window.location.hash.match(/^#\/intake\/(.+)$/);

  let token = $state(localStorage.getItem('agenrail-owner-token') ?? '');
  let tokenInput = $state('');
  let loginError = $state('');
  let view = $state<'triage' | 'clients' | 'approvals' | 'runs'>('triage');
  let clients = $state<Client[]>([]);
  let approvals = $state<Approval[]>([]);
  let steps = $state<Step[]>([]);
  let spends = $state<Record<string, Spend>>({});
  let loading = $state(false);
  let loadError = $state('');
  let selectedClient = $state<Client | null>(null);
  let paletteOpen = $state(false);
  let keyWarningAck = $state(localStorage.getItem('agenrail-key-ack') === '1');
  let abortController: AbortController | null = null;
  let pollTimer: ReturnType<typeof setInterval> | null = null;

  const api = $derived(new Api(token));

  function routeFromHash() {
    const hash = window.location.hash || '#/';
    if (hash.startsWith('#/clients')) view = 'clients';
    else if (hash.startsWith('#/approvals')) view = 'approvals';
    else if (hash.startsWith('#/runs')) view = 'runs';
    else view = 'triage';
  }

  async function loadAll() {
    if (!token) return;
    loading = true;
    loadError = '';
    try {
      const [clientList, approvalList, stepList] = await Promise.all([
        api.listClients(),
        api.listApprovals(),
        api.listSteps(),
      ]);
      clients = clientList;
      approvals = approvalList;
      steps = stepList;
      const spendEntries = await Promise.all(
        clientList.map(async (c) => {
          try {
            return [c.id, await api.spend(c.id)] as const;
          } catch {
            return null;
          }
        }),
      );
      spends = Object.fromEntries(spendEntries.filter(Boolean) as [string, Spend][]);
      if (selectedClient) {
        const refreshed = clients.find((c) => c.id === selectedClient?.id);
        if (refreshed) selectedClient = refreshed;
      }
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        token = '';
        localStorage.removeItem('agenrail-owner-token');
        loginError = 'Session expired — paste the owner token again.';
      } else {
        loadError = e instanceof ApiError ? e.code : 'load_failed';
      }
    } finally {
      loading = false;
    }
  }

  function startRealtime() {
    stopRealtime();
    abortController = new AbortController();
    const signal = abortController.signal;
    let reloadTimer: ReturnType<typeof setTimeout> | null = null;
    api
      .streamEvents(() => {
        if (reloadTimer) clearTimeout(reloadTimer);
        reloadTimer = setTimeout(() => void loadAll(), 300);
      }, signal)
      .catch(() => {
        if (!signal.aborted) {
          pollTimer = setInterval(() => void loadAll(), 15000);
        }
      });
  }

  function stopRealtime() {
    abortController?.abort();
    abortController = null;
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  }

  async function login(e: Event) {
    e.preventDefault();
    loginError = '';
    token = tokenInput.trim();
    try {
      clients = await new Api(token).listClients();
      localStorage.setItem('agenrail-owner-token', token);
      await loadAll();
      startRealtime();
    } catch {
      token = '';
      loginError = 'That owner token was not accepted. Check the .owner-token file in the data directory.';
    }
  }

  function logout() {
    stopRealtime();
    token = '';
    localStorage.removeItem('agenrail-owner-token');
    clients = [];
    approvals = [];
    steps = [];
  }

  const pendingApprovals = $derived(approvals.filter((a) => a.status === 'pending'));
  const uncertainSteps = $derived(steps.filter((s) => s.status === 'uncertain'));
  const failedSteps = $derived(steps.filter((s) => s.status === 'failed' || s.status === 'rejected'));
  const budgetWarnings = $derived(
    clients.filter((c) => spends[c.id]?.warning80 && !spends[c.id]?.capReached),
  );

  async function actOnApproval(approval: Approval, action: 'approve' | 'reject' | 'dispatch') {
    try {
      if (action === 'approve') await api.approve(approval.id);
      if (action === 'reject') await api.reject(approval.id);
      if (action === 'dispatch') await api.dispatch(approval.id);
      await loadAll();
    } catch (err) {
      loadError = err instanceof ApiError ? err.code : 'action_failed';
    }
  }

  function paletteCommands(): PaletteCommand[] {
    const cmds: PaletteCommand[] = [
      { id: 'nav-triage', label: 'Go to Morning Triage', hint: 'view', keywords: 'triage home queue dashboard' },
      { id: 'nav-clients', label: 'Go to Clients', hint: 'view', keywords: 'clients drawer' },
      { id: 'nav-approvals', label: 'Go to Approvals', hint: 'view', keywords: 'approvals queue pending' },
      { id: 'nav-runs', label: 'Go to Runs', hint: 'view', keywords: 'runs executions steps' },
    ];
    for (const c of clients) {
      cmds.push({
        id: `client-${c.id}`,
        label: `Client: ${c.name}`,
        hint: c.slug,
        keywords: `${c.name} ${c.slug} drawer ${c.status}`,
      });
    }
    for (const a of pendingApprovals) {
      cmds.push({
        id: `approve-${a.id}`,
        label: `Approve: ${a.toolName}`,
        hint: 'pending approval',
        keywords: `approve ${a.toolName} ${a.tenantId}`,
      });
    }
    return cmds;
  }

  async function runPaletteCommand(cmd: PaletteCommand) {
    if (cmd.id === 'nav-triage') selectView('triage');
    else if (cmd.id === 'nav-clients') selectView('clients');
    else if (cmd.id === 'nav-approvals') selectView('approvals');
    else if (cmd.id === 'nav-runs') selectView('runs');
    else if (cmd.id.startsWith('client-')) {
      const id = cmd.id.slice('client-'.length);
      selectedClient = clients.find((c) => c.id === id) ?? null;
      selectView('clients');
    } else if (cmd.id.startsWith('approve-')) {
      const approval = approvals.find((a) => a.id === cmd.id.slice('approve-'.length));
      if (approval) await actOnApproval(approval, 'approve');
    }
  }

  function selectView(next: typeof view) {
    view = next;
    window.location.hash = next === 'triage' ? '#/' : `#/${next}`;
  }

  function onKeydown(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      paletteOpen = !paletteOpen;
    }
  }

  onMount(() => {
    routeFromHash();
    window.addEventListener('hashchange', routeFromHash);
    window.addEventListener('keydown', onKeydown);
    if (token) {
      void loadAll().then(startRealtime);
    }
  });

  onDestroy(() => {
    window.removeEventListener('hashchange', routeFromHash);
    window.removeEventListener('keydown', onKeydown);
    stopRealtime();
  });

  function fmtDate(iso: string): string {
    if (!iso) return '';
    const d = new Date(iso);
    return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
  }
</script>

{#if intakeMatch}
  <IntakeView link={decodeURIComponent(intakeMatch[1])} />
{:else if !token}
  <main class="setup-wrap">
    <p style="color:var(--accent);font-weight:700;letter-spacing:.08em;font-size:11px;text-transform:uppercase;margin:0">Agenrail</p>
    <h1>Operator sign-in</h1>
    <p class="sub">
      Paste the owner token from <span class="mono">.owner-token</span> in the data directory.
      Back up <span class="mono">.master.key</span> outside this machine — without it, stored secrets cannot be recovered.
    </p>
    {#if loginError}<div class="banner bad" role="alert">{loginError}</div>{/if}
    <form class="card" onsubmit={login}>
      <div class="field">
        <label for="owner-token">Owner token</label>
        <input id="owner-token" type="password" autocomplete="off" bind:value={tokenInput} required />
      </div>
      <button class="btn primary" type="submit">Sign in</button>
    </form>
  </main>
{:else}
  <header class="topbar">
    <div class="brand">Agenrail<small>operator console</small></div>
    <div class="spacer"></div>
    <button class="kbd-hint" onclick={() => (paletteOpen = true)}>⌘K commands</button>
    <button class="btn small" onclick={logout}>Sign out</button>
  </header>

  <div class="layout">
    <nav class="sidebar" aria-label="Primary">
      <button class="nav-item" aria-current={view === 'triage' ? 'page' : undefined} onclick={() => selectView('triage')}>
        Morning Triage
      </button>
      <button class="nav-item" aria-current={view === 'clients' ? 'page' : undefined} onclick={() => selectView('clients')}>
        Clients <span class="count" style="background:var(--neutral-bg);color:var(--text-dim)">{clients.length}</span>
      </button>
      <button class="nav-item" aria-current={view === 'approvals' ? 'page' : undefined} onclick={() => selectView('approvals')}>
        Approvals {#if pendingApprovals.length}<span class="count">{pendingApprovals.length} pending</span>{/if}
      </button>
      <button class="nav-item" aria-current={view === 'runs' ? 'page' : undefined} onclick={() => selectView('runs')}>
        Runs
      </button>
    </nav>

    <main class="main">
      {#if !keyWarningAck}
        <div class="banner" role="alert">
          <span>
            <strong>Back up your master key.</strong>
            Copy <span class="mono">.master.key</span> to secure offline storage. Without it, encrypted secrets cannot be recovered.
          </span>
          <button class="btn small" onclick={() => { keyWarningAck = true; localStorage.setItem('agenrail-key-ack', '1'); }}>Acknowledged</button>
        </div>
      {/if}
      {#if loadError}<div class="error-box" role="alert">Could not refresh data: {loadError} <button class="btn small" onclick={() => void loadAll()}>Retry</button></div>{/if}
      {#if loading && clients.length === 0}<p class="loading">Loading…</p>{/if}

      {#if view === 'triage'}
        <h1>Morning Triage</h1>
        <p class="sub">Action queue first (uncertain → pending approvals → failures → budget), then client health. Updates live.</p>

        <h2>Needs attention</h2>
        {#each uncertainSteps as step}
          <div class="queue-item" style="border-color:var(--uncertain)">
            <span class="pill uncertain">uncertain</span>
            <div class="grow"><span class="mono">{step.toolName}</span> <span class="faint mono">{step.id}</span> — outcome unknown, reconcile before any retry</div>
            <button class="btn small" onclick={() => selectView('runs')}>Inspect</button>
          </div>
        {/each}
        {#each pendingApprovals as a}
          <div class="queue-item" style="border-color:var(--waiting)">
            <span class="pill waiting">waiting approval</span>
            <div class="grow"><span class="mono">{a.toolName}</span> · <span class="faint">{clients.find((c) => c.id === a.tenantId)?.name ?? a.tenantId}</span> · expires {fmtDate(a.expiresAt)}</div>
            <button class="btn small primary" onclick={() => actOnApproval(a, 'approve')}>Approve</button>
            <button class="btn small" onclick={() => selectView('approvals')}>Review</button>
          </div>
        {/each}
        {#each failedSteps.slice(0, 5) as step}
          <div class="queue-item">
            <span class="pill bad">{step.status}</span>
            <div class="grow"><span class="mono">{step.toolName}</span> <span class="dim">{step.error || step.resultSummary}</span></div>
            <span class="when">{fmtDate(step.createdAt)}</span>
          </div>
        {/each}
        {#each budgetWarnings as c}
          <div class="queue-item">
            <span class="pill warn">budget 80%+</span>
            <div class="grow">{c.name} — {formatMicros(spends[c.id]?.usedMicros ?? 0, spends[c.id]?.currency ?? 'USD')} used</div>
            <button class="btn small" onclick={() => (selectedClient = c)}>Open</button>
          </div>
        {/each}
        {#if uncertainSteps.length + pendingApprovals.length + failedSteps.length + budgetWarnings.length === 0}
          <div class="empty">All clear — nothing needs attention.</div>
        {/if}

        <h2>Client health</h2>
        {#if clients.length === 0 && !loading}<div class="empty">No clients yet. Create one from the Clients view.</div>{/if}
        <table>
          <thead><tr><th>Client</th><th>Status</th><th>Spend</th><th>Blueprint</th></tr></thead>
          <tbody>
            {#each clients as c}
              <tr class="clickable" onclick={() => (selectedClient = c)}>
                <td><strong>{c.name}</strong> <span class="faint mono">{c.slug}</span></td>
                <td><span class="pill {statusKind(c.status)}">{c.status}</span></td>
                <td>{spends[c.id] ? formatMicros(spends[c.id].usedMicros, spends[c.id].currency) : '—'}</td>
                <td class="mono">{c.blueprint} {c.blueprintVersion}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}

      {#if view === 'clients'}
        <h1>Clients</h1>
        <p class="sub">Tenant identity is resolved from agent tokens — client_id in requests is never trusted.</p>
        <table>
          <thead><tr><th>Client</th><th>Status</th><th>Spend cap</th><th>Created</th></tr></thead>
          <tbody>
            {#each clients as c}
              <tr class="clickable" onclick={() => (selectedClient = c)}>
                <td><strong>{c.name}</strong> <span class="faint mono">{c.slug}</span></td>
                <td><span class="pill {statusKind(c.status)}">{c.status}</span></td>
                <td>{c.spendCapMicros > 0 ? formatMicros(c.spendCapMicros, c.currency) : 'uncapped'}</td>
                <td class="faint">{fmtDate(c.createdAt)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
        {#if clients.length === 0 && !loading}<div class="empty">No clients yet.</div>{/if}
      {/if}

      {#if view === 'approvals'}
        <h1>Approvals</h1>
        <p class="sub">Approval binds the canonical payload digest. Changed arguments, policy, secret, or tool version invalidate it — dispatch revalidates before any provider call.</p>
        {#if pendingApprovals.length === 0}<div class="empty">No pending approvals.</div>{/if}
        {#each pendingApprovals as a}
          <div class="card">
            <div class="row">
              <span class="pill waiting">pending</span>
              <strong class="mono">{a.toolName}</strong>
              <span class="dim">{clients.find((c) => c.id === a.tenantId)?.name ?? a.tenantId}</span>
              <span class="faint mono">expires {fmtDate(a.expiresAt)}</span>
            </div>
            <p class="mono dim" style="margin:8px 0">digest {a.digest}</p>
            <div class="row">
              <button class="btn primary" onclick={() => actOnApproval(a, 'approve')}>Approve</button>
              <button class="btn" onclick={async () => { await actOnApproval(a, 'approve'); await actOnApproval(a, 'dispatch'); }}>Approve + dispatch</button>
              <button class="btn danger" onclick={() => { if (confirm('Reject this approval? It will never execute.')) actOnApproval(a, 'reject'); }}>Reject</button>
            </div>
          </div>
        {/each}
      {/if}

      {#if view === 'runs'}
        <h1>Runs</h1>
        <p class="sub">Tool steps across clients. Uncertain steps must reconcile before any retry.</p>
        <table>
          <thead><tr><th>Tool</th><th>Client</th><th>Status</th><th>Summary / error</th><th>When</th></tr></thead>
          <tbody>
            {#each steps as step}
              <tr>
                <td class="mono">{step.toolName}</td>
                <td>{clients.find((c) => c.id === step.tenantId)?.name ?? step.tenantId}</td>
                <td><span class="pill {statusKind(step.status)}">{step.status}</span></td>
                <td>{step.resultSummary || step.error}</td>
                <td class="faint mono">{fmtDate(step.createdAt)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
        {#if steps.length === 0 && !loading}<div class="empty">No executions yet.</div>{/if}
      {/if}
    </main>
  </div>

  {#if selectedClient}
    <ClientDrawer
      client={selectedClient}
      {api}
      onClose={() => (selectedClient = null)}
      onChanged={() => void loadAll()}
    />
  {/if}

  {#if paletteOpen}
    <CommandPalette commands={paletteCommands()} onRun={runPaletteCommand} onClose={() => (paletteOpen = false)} />
  {/if}
{/if}
