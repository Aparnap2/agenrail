<script lang="ts">
  import { ApiError } from './api';

  let { link }: { link: string } = $props();

  let slot = $state('');
  let purpose = $state('tool-execution');
  let value = $state('');
  let message = $state('');
  let error = $state('');
  let busy = $state(false);

  async function submitSecret(e: Event) {
    e.preventDefault();
    busy = true;
    message = '';
    error = '';
    try {
      const resp = await fetch(`/api/intake/${link}/secret`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ slot, purpose, value }),
      });
      if (!resp.ok) throw new ApiError(resp.status, 'intake_failed');
      message = 'Secret received and encrypted. Thank you.';
      value = '';
    } catch {
      error = 'This intake link is invalid, expired, or exhausted. Please request a new link.';
    } finally {
      busy = false;
    }
  }

  async function upload(ev: Event) {
    const input = ev.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    busy = true;
    error = '';
    try {
      const form = new FormData();
      form.append('file', file);
      const resp = await fetch(`/api/intake/${link}/files`, { method: 'POST', body: form });
      if (!resp.ok) throw new ApiError(resp.status, 'intake_failed');
      message = 'Document received.';
    } catch {
      error = 'Upload failed — the link may be invalid or exhausted.';
    } finally {
      busy = false;
      input.value = '';
    }
  }
</script>

<main class="setup-wrap">
  <p class="eyebrow" style="color:var(--accent);font-weight:700;letter-spacing:.08em;font-size:11px;text-transform:uppercase">Agenrail intake</p>
  <h1>Secure client intake</h1>
  <p class="sub">This link is scoped to your client only. Secrets are encrypted immediately and never shown back.</p>
  {#if message}<div class="banner ok" role="status">{message}</div>{/if}
  {#if error}<div class="banner bad" role="alert">{error}</div>{/if}
  <form class="card" onsubmit={submitSecret}>
    <h3>Submit a secret</h3>
    <div class="field"><label for="intake-slot">Slot</label><input id="intake-slot" type="text" bind:value={slot} required /></div>
    <div class="field"><label for="intake-purpose">Purpose</label><input id="intake-purpose" type="text" bind:value={purpose} required /></div>
    <div class="field"><label for="intake-value">Value</label><input id="intake-value" type="password" autocomplete="off" bind:value={value} required /></div>
    <button class="btn primary" type="submit" disabled={busy}>Submit secret</button>
  </form>
  <div class="card">
    <h3>Upload a document</h3>
    <input type="file" aria-label="Intake document file" onchange={upload} disabled={busy} />
  </div>
</main>
