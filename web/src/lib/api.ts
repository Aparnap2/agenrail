// Agenrail owner/agent API client. All authorization is server-side;
// the UI never decides access, it only renders backend-confirmed state.

export class ApiError extends Error {
  status: number;
  code: string;
  constructor(status: number, code: string) {
    super(code);
    this.status = status;
    this.code = code;
  }
}

export interface Client {
  id: string;
  slug: string;
  name: string;
  status: string;
  blueprint: string;
  blueprintVersion: string;
  snapshot: unknown;
  spendCapMicros: number;
  currency: string;
  createdAt: string;
}

export interface SecretView {
  slot: string;
  purpose: string;
  version: number;
  status: string;
  expiresAt: string | null;
}

export interface Approval {
  id: string;
  stepId: string;
  tenantId: string;
  toolName: string;
  stepStatus: string;
  status: string;
  digest: string;
  expiresAt: string;
  createdAt: string;
}

export interface Step {
  id: string;
  runId: string;
  tenantId: string;
  toolName: string;
  toolVersion: string;
  status: string;
  resultSummary: string;
  error: string;
  createdAt: string;
  approvalId: string;
}

export interface Spend {
  capMicros: number;
  currency: string;
  usedMicros: number;
  actualMicros: number;
  reservedMicros: number;
  unmeteredCount: number;
  warning80: boolean;
  capReached: boolean;
}

export interface AuditEvent {
  id: number;
  eventType: string;
  detail: string;
  createdAt: string;
}

export interface DocumentFile {
  id: string;
  name: string;
  size: number;
  mime: string;
  createdAt: string;
}

export interface KnowledgeHit {
  chunkId: string;
  documentId: string;
  fileName: string;
  text: string;
  distance: number;
}

type Raw = Record<string, unknown>;

function str(v: unknown): string {
  return typeof v === 'string' ? v : '';
}
function num(v: unknown): number {
  return typeof v === 'number' ? v : 0;
}

export function normalizeClient(raw: Raw): Client {
  return {
    id: str(raw.ID ?? raw.id),
    slug: str(raw.Slug ?? raw.slug),
    name: str(raw.Name ?? raw.name),
    status: str(raw.Status ?? raw.status),
    blueprint: str(raw.BlueprintName ?? raw.blueprint),
    blueprintVersion: str(raw.BlueprintVersion),
    snapshot: raw.BlueprintSnapshotJSON ?? null,
    spendCapMicros: num(raw.SpendCapMicros),
    currency: str(raw.Currency) || 'USD',
    createdAt: str(raw.CreatedAt),
  };
}

export function normalizeApproval(raw: Raw): Approval {
  return {
    id: str(raw.ID),
    stepId: str(raw.StepID),
    tenantId: str(raw.TenantID),
    toolName: str(raw.ToolName),
    stepStatus: str(raw.StepStatus),
    status: str(raw.Status),
    digest: str(raw.Digest),
    expiresAt: str(raw.ExpiresAt),
    createdAt: str(raw.CreatedAt),
  };
}

export function normalizeStep(raw: Raw): Step {
  return {
    id: str(raw.ID),
    runId: str(raw.RunID),
    tenantId: str(raw.TenantID),
    toolName: str(raw.ToolName),
    toolVersion: str(raw.ToolVersion),
    status: str(raw.Status),
    resultSummary: str(raw.ResultSummary),
    error: str(raw.Error),
    createdAt: str(raw.CreatedAt),
    approvalId: str(raw.ApprovalID),
  };
}

export function normalizeSpend(raw: Raw): Spend {
  return {
    capMicros: num(raw.CapMicros),
    currency: str(raw.Currency) || 'USD',
    usedMicros: num(raw.UsedMicros),
    actualMicros: num(raw.ActualMicros),
    reservedMicros: num(raw.ReservedMicros),
    unmeteredCount: num(raw.UnmeteredCount),
    warning80: raw.Warning80 === true,
    capReached: raw.CapReached === true,
  };
}

export class Api {
  token: string;
  constructor(token: string) {
    this.token = token;
  }

  async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const init: RequestInit = { method, headers: { Authorization: `Bearer ${this.token}` } };
    if (body !== undefined) {
      init.headers = { ...(init.headers as Record<string, string>), 'Content-Type': 'application/json' };
      init.body = JSON.stringify(body);
    }
    const resp = await fetch(path, init);
    const text = await resp.text();
    let payload: Raw = {};
    try {
      payload = JSON.parse(text) as Raw;
    } catch {
      payload = { raw: text };
    }
    if (!resp.ok) {
      throw new ApiError(resp.status, str(payload.error) || `http_${resp.status}`);
    }
    return payload as T;
  }

  async listClients(): Promise<Client[]> {
    const data = await this.request<Raw>('GET', '/api/agenrail/v1/clients');
    return ((data.clients as Raw[]) ?? []).map(normalizeClient);
  }

  async transitionClient(id: string, to: string): Promise<Client> {
    const data = await this.request<Raw>('POST', `/api/agenrail/v1/clients/${id}/transition`, { to });
    return normalizeClient(data);
  }

  async listApprovals(status = ''): Promise<Approval[]> {
    const q = status ? `?status=${encodeURIComponent(status)}` : '';
    const data = await this.request<Raw>('GET', `/api/agenrail/v1/approvals${q}`);
    return ((data.approvals as Raw[]) ?? []).map(normalizeApproval);
  }

  async listSteps(): Promise<Step[]> {
    const data = await this.request<Raw>('GET', '/api/agenrail/v1/runs?limit=100');
    return ((data.steps as Raw[]) ?? []).map(normalizeStep);
  }

  async listStepsForClient(clientId: string): Promise<Step[]> {
    const data = await this.request<Raw>('GET', `/api/agenrail/v1/runs?client_id=${clientId}&limit=100`);
    return ((data.steps as Raw[]) ?? []).map(normalizeStep);
  }

  async stepAudit(clientId: string, stepId: string): Promise<AuditEvent[]> {
    const data = await this.request<Raw>('GET', `/api/agenrail/v1/steps/${stepId}/audit?client_id=${clientId}`);
    return ((data.audit as Raw[]) ?? []).map((e) => ({
      id: num(e.ID),
      eventType: str(e.EventType),
      detail: str(e.Detail),
      createdAt: str(e.CreatedAt),
    }));
  }

  async spend(clientId: string): Promise<Spend> {
    return normalizeSpend(await this.request<Raw>('GET', `/api/agenrail/v1/clients/${clientId}/spend`));
  }

  async approve(approvalId: string): Promise<unknown> {
    return this.request('POST', `/api/agenrail/v1/approvals/${approvalId}/approve`, {});
  }

  async reject(approvalId: string): Promise<unknown> {
    return this.request('POST', `/api/agenrail/v1/approvals/${approvalId}/reject`, {});
  }

  async dispatch(approvalId: string): Promise<unknown> {
    return this.request('POST', `/api/agenrail/v1/approvals/${approvalId}/dispatch`, {});
  }

  async listSecrets(clientId: string): Promise<SecretView[]> {
    const data = await this.request<Raw>('GET', `/api/agenrail/v1/clients/${clientId}/secrets`);
    return ((data.secrets as Raw[]) ?? []).map((s) => ({
      slot: str(s.Slot ?? s.slot),
      purpose: str(s.Purpose ?? s.purpose),
      version: num(s.Version),
      status: str(s.Status),
      expiresAt: (s.ExpiresAt as string | null) ?? null,
    }));
  }

  async putSecret(clientId: string, slot: string, purpose: string, value: string): Promise<unknown> {
    return this.request('PUT', `/api/agenrail/v1/clients/${clientId}/secrets`, { slot, purpose, value });
  }

  async testSecret(clientId: string, slot: string, purpose: string): Promise<boolean> {
    const data = await this.request<Raw>('POST', `/api/agenrail/v1/clients/${clientId}/secrets/test`, { slot, purpose });
    return data.ok === true;
  }

  async revokeSecret(clientId: string, slot: string, purpose: string): Promise<unknown> {
    return this.request('DELETE', `/api/agenrail/v1/clients/${clientId}/secrets?slot=${encodeURIComponent(slot)}&purpose=${encodeURIComponent(purpose)}`);
  }

  async listDocuments(clientId: string): Promise<DocumentFile[]> {
    const data = await this.request<Raw>('GET', `/api/agenrail/v1/clients/${clientId}/documents`);
    return ((data.documents as Raw[]) ?? []).map((d) => ({
      id: str(d.ID ?? d.id),
      name: str(d.Name),
      size: num(d.SizeBytes),
      mime: str(d.MIME),
      createdAt: str(d.CreatedAt),
    }));
  }

  async uploadDocument(clientId: string, file: File): Promise<unknown> {
    const form = new FormData();
    form.append('file', file);
    const resp = await fetch(`/api/agenrail/v1/clients/${clientId}/documents`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${this.token}` },
      body: form,
    });
    if (!resp.ok) throw new ApiError(resp.status, 'upload_failed');
    return resp.json();
  }

  async deleteDocument(clientId: string, fileId: string): Promise<unknown> {
    return this.request('DELETE', `/api/agenrail/v1/clients/${clientId}/documents/${fileId}`);
  }

  async knowledgeSearch(clientId: string, query: string): Promise<KnowledgeHit[]> {
    const data = await this.request<Raw>('POST', `/api/agenrail/v1/clients/${clientId}/knowledge/search`, { query, k: 5 });
    return ((data.hits as Raw[]) ?? []).map((h) => ({
      chunkId: str(h.ChunkID ?? h.chunkId),
      documentId: str(h.DocumentID ?? h.documentId),
      fileName: str(h.FileName ?? h.fileName),
      text: str(h.Text ?? h.text),
      distance: num(h.Distance ?? h.distance),
    }));
  }

  // SSE audit stream (owner-authenticated fetch reader; EventSource cannot
  // set Authorization headers).
  async streamEvents(onEvent: () => void, signal: AbortSignal): Promise<void> {
    const resp = await fetch('/api/agenrail/v1/events', {
      headers: { Authorization: `Bearer ${this.token}` },
      signal,
    });
    if (!resp.ok || !resp.body) throw new ApiError(resp.status, 'events_unavailable');
    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    for (;;) {
      const { done, value } = await reader.read();
      if (done) return;
      const text = decoder.decode(value, { stream: true });
      if (text.includes('event: audit')) onEvent();
    }
  }
}

export function formatMicros(micros: number, currency: string): string {
  return `${(micros / 1_000_000).toFixed(2)} ${currency}`;
}

export function statusKind(status: string): string {
  switch (status) {
    case 'succeeded':
    case 'live':
    case 'completed':
    case 'indexed':
      return 'ok';
    case 'failed':
    case 'rejected':
    case 'expired':
    case 'offboarded':
    case 'denied':
      return 'bad';
    case 'waiting_approval':
    case 'pending':
      return 'waiting';
    case 'uncertain':
      return 'uncertain';
    case 'approved':
    case 'executing':
    case 'running':
    case 'active':
      return 'active';
    case 'paused':
      return 'warn';
    default:
      return 'neutral';
  }
}
