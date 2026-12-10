export interface TapisClientOptions {
  baseUrl?: string;
  /** Single admin token or multi-user RBAC password/token. */
  token?: string;
  /** Optional username when connecting to a multi-user RBAC Tapis server (TAPIS_USERS). */
  username?: string;
  /** Default request timeout in milliseconds (default: 60000). */
  timeoutMs?: number;
}

export interface ValidationErrorItem {
  rule: string;
  field: string;
  message: string;
  severity?: string;
}

export interface TapisDocument {
  id: string;
  pipeline_name: string;
  filename: string;
  content_type?: string;
  status: string;
  vendor_key: string;
  idempotency_key: string;
  final_data: Record<string, unknown>;
  created_at?: string;
  updated_at?: string;
}

export interface IngestResult {
  document: TapisDocument;
  extraction?: {
    id?: string;
    attempt?: number;
    model?: string;
    data?: Record<string, unknown>;
    min_confidence?: number;
    token_cost_usd?: number;
    latency_ms?: number;
    validation_errors?: ValidationErrorItem[];
  };
  pipeline?: Record<string, unknown>;
  learned_fields?: string[];
  documents?: IngestResult[];
  split_count?: number;
  deduplicated?: boolean;
  validation_errors?: ValidationErrorItem[];
  review_triggers?: Array<{ name?: string; message: string }>;
}

export interface RouteIngestResult {
  routed_pipeline: string;
  matched_keywords?: string[];
  split_count?: number;
  document?: IngestResult;
  documents?: IngestResult[];
}

export interface ApproveOptions {
  note?: string;
  reviewer?: string;
  /** Override soft/hard validation errors when permitted by role (admin/manager). */
  force?: boolean;
  /** Opt in to saving vendor field edits into Vendor Learning Rules (default: false). */
  saveMemory?: boolean;
}

export class TapisError extends Error {
  readonly status: number;
  readonly payload?: unknown;
  readonly validationErrors: ValidationErrorItem[];

  constructor(message: string, status: number, payload?: unknown) {
    super(message);
    this.name = "TapisError";
    this.status = status;
    this.payload = payload;
    if (
      payload &&
      typeof payload === "object" &&
      Array.isArray((payload as Record<string, unknown>).validation_errors)
    ) {
      this.validationErrors = (payload as Record<string, unknown>)
        .validation_errors as ValidationErrorItem[];
    } else {
      this.validationErrors = [];
    }
  }
}

export class TapisClient {
  private readonly baseUrl: string;
  private readonly token: string;
  private readonly username: string;
  private readonly timeoutMs: number;

  constructor(opts: TapisClientOptions = {}) {
    this.baseUrl = (opts.baseUrl ?? "http://localhost:8080").replace(/\/+$/, "");
    this.token = (opts.token ?? "").trim();
    this.username = (opts.username ?? "").trim();
    this.timeoutMs = opts.timeoutMs ?? 60_000;
  }

  private authHeaders(extra: Record<string, string> = {}): Record<string, string> {
    const headers: Record<string, string> = { ...extra };
    if (this.token) {
      if (this.username) {
        headers["X-Tapis-Token"] = this.token;
        headers["X-Tapis-User"] = this.username;
      } else {
        headers["Authorization"] = `Bearer ${this.token}`;
      }
    }
    return headers;
  }

  private async request(
    path: string,
    init: RequestInit = {},
    timeoutMs = this.timeoutMs,
  ): Promise<Response> {
    const controller = new AbortController();
    const timer = timeoutMs > 0 ? setTimeout(() => controller.abort(), timeoutMs) : null;
    try {
      const mergedHeaders = new Headers(init.headers);
      for (const [k, v] of Object.entries(this.authHeaders())) {
        if (!mergedHeaders.has(k)) {
          mergedHeaders.set(k, v);
        }
      }
      const res = await fetch(`${this.baseUrl}${path}`, {
        ...init,
        headers: mergedHeaders,
        signal: init.signal ?? controller.signal,
      });
      if (!res.ok) {
        let payload: unknown;
        let msg = `Tapis request failed: HTTP ${res.status}`;
        const raw = await res.text();
        if (raw) {
          try {
            payload = JSON.parse(raw);
            if (payload && typeof payload === "object" && typeof (payload as Record<string, unknown>).error === "string") {
              msg = (payload as Record<string, unknown>).error as string;
            } else {
              msg = raw;
            }
          } catch {
            msg = raw;
          }
        }
        throw new TapisError(msg, res.status, payload);
      }
      return res;
    } finally {
      if (timer !== null) clearTimeout(timer);
    }
  }

  private async requestJSON<T>(
    path: string,
    init: RequestInit = {},
    timeoutMs = this.timeoutMs,
  ): Promise<T> {
    const res = await this.request(path, init, timeoutMs);
    return (await res.json()) as T;
  }

  private toBlob(data: Blob | Uint8Array): Blob {
    if (data instanceof Blob) return data;
    const copy = new Uint8Array(data.byteLength);
    copy.set(data);
    return new Blob([copy]);
  }

  // ---- Health & Metrics ----

  async health(): Promise<{ status: string; service: string; version: string }> {
    return this.requestJSON("/api/v1/health");
  }

  async metrics(pipeline?: string): Promise<Record<string, unknown>> {
    const qs = pipeline ? `?pipeline=${encodeURIComponent(pipeline)}` : "";
    return this.requestJSON(`/api/v1/metrics${qs}`);
  }

  // ---- Pipelines & Templates ----

  async listPipelines(): Promise<{ pipelines: Record<string, unknown>[] }> {
    return this.requestJSON("/api/v1/pipelines");
  }

  async upsertPipeline(yaml: string): Promise<{ pipeline: Record<string, unknown> }> {
    return this.requestJSON("/api/v1/pipelines", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ yaml }),
    });
  }

  async deletePipeline(name: string): Promise<{ deleted: string }> {
    return this.requestJSON(`/api/v1/pipelines/${encodeURIComponent(name)}`, {
      method: "DELETE",
    });
  }

  async dryRunPipeline(
    yaml: string,
    file?: { filename: string; data: Blob | Uint8Array },
  ): Promise<Record<string, unknown>> {
    if (file) {
      const form = new FormData();
      form.append("yaml", yaml);
      form.append("file", this.toBlob(file.data), file.filename);
      return this.requestJSON("/api/v1/pipelines/dry-run", { method: "POST", body: form }, 90_000);
    }
    return this.requestJSON(
      "/api/v1/pipelines/dry-run",
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ yaml, use_sample: true }),
      },
      60_000,
    );
  }

  async listTemplates(): Promise<{ templates: Record<string, unknown>[] }> {
    return this.requestJSON("/api/v1/templates");
  }

  // ---- Ingestion & Exports ----

  async ingestBlob(
    pipeline: string,
    filename: string,
    data: Blob | Uint8Array,
    opts: { split?: boolean; async?: boolean } = {},
  ): Promise<IngestResult> {
    const form = new FormData();
    form.append("file", this.toBlob(data), filename);
    const params = new URLSearchParams();
    if (opts.split) params.set("split", "true");
    if (opts.async) params.set("async", "true");
    const qs = params.toString() ? `?${params.toString()}` : "";
    return this.requestJSON(
      `/api/v1/pipelines/${encodeURIComponent(pipeline)}/ingest${qs}`,
      { method: "POST", body: form },
      90_000,
    );
  }

  async routeIngest(
    filename: string,
    data: Blob | Uint8Array,
    opts: { split?: boolean } = {},
  ): Promise<RouteIngestResult> {
    const form = new FormData();
    form.append("file", this.toBlob(data), filename);
    const qs = opts.split ? "?split=true" : "";
    return this.requestJSON(`/api/v1/route/ingest${qs}`, { method: "POST", body: form }, 90_000);
  }

  async loadSample(pipeline: string): Promise<IngestResult> {
    return this.requestJSON(`/api/v1/pipelines/${encodeURIComponent(pipeline)}/sample`, {
      method: "POST",
    });
  }

  async draftPipeline(opts: {
    description?: string;
    filename?: string;
    data?: Blob | Uint8Array;
    provider?: string;
    model?: string;
    reasoningEffort?: string;
    localOnly?: boolean;
  }): Promise<{
    pipeline: string;
    yaml: string;
    summary: string;
    model: string;
    attempts: number;
    token_cost_usd?: number;
    latency_ms: number;
    warnings?: string[];
  }> {
    if (opts.data && opts.filename) {
      const form = new FormData();
      if (opts.description) form.append("description", opts.description);
      if (opts.provider) form.append("provider", opts.provider);
      if (opts.model) form.append("model", opts.model);
      if (opts.reasoningEffort) form.append("reasoning_effort", opts.reasoningEffort);
      if (opts.localOnly) form.append("local_only", "true");
      form.append("file", this.toBlob(opts.data), opts.filename);
      return this.requestJSON("/api/v1/pipelines/draft", { method: "POST", body: form }, 120_000);
    }
    return this.requestJSON(
      "/api/v1/pipelines/draft",
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          description: opts.description ?? "",
          provider: opts.provider ?? "",
          model: opts.model ?? "",
          reasoning_effort: opts.reasoningEffort ?? "",
          local_only: Boolean(opts.localOnly),
        }),
      },
      120_000,
    );
  }

  async exportPipeline(
    pipeline: string,
    format: "csv_flat" | "jsonl" = "csv_flat",
    status = "",
  ): Promise<string> {
    const params = new URLSearchParams({ format });
    if (status) params.set("status", status);
    const res = await this.request(
      `/api/v1/pipelines/${encodeURIComponent(pipeline)}/export?${params.toString()}`,
    );
    return res.text();
  }

  async getPipelineInsights(pipeline: string): Promise<{
    pipeline: string;
    recurring_count: number;
    insights: Array<{
      field: string;
      correction_count: number;
      distinct_vendors: number;
      recurring: boolean;
      sample_notes?: string[];
      suggested_action: string;
    }>;
  }> {
    return this.requestJSON(`/api/v1/pipelines/${encodeURIComponent(pipeline)}/insights`);
  }

  async optimizeInstructions(
    pipeline: string,
    opts: { provider?: string; model?: string; reasoningEffort?: string } = {},
  ): Promise<{
    pipeline: string;
    already_optimal: boolean;
    current_instructions: string;
    proposed_instructions: string;
    proposed_yaml?: string;
    rationale: string;
    targeted_fields: string[];
    model?: string;
    latency_ms: number;
  }> {
    return this.requestJSON(
      `/api/v1/pipelines/${encodeURIComponent(pipeline)}/optimize-instructions`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          provider: opts.provider ?? "",
          model: opts.model ?? "",
          reasoning_effort: opts.reasoningEffort ?? "",
        }),
      },
      120_000,
    );
  }

  // ---- Documents & Visual HITL Review ----

  async listDocuments(
    pipeline?: string,
    status?: string,
    limit?: number,
  ): Promise<{ documents: TapisDocument[] }> {
    const params = new URLSearchParams();
    if (pipeline) params.set("pipeline", pipeline);
    if (status) params.set("status", status);
    if (limit && limit > 0) params.set("limit", String(limit));
    const qs = params.toString();
    return this.requestJSON(`/api/v1/documents${qs ? `?${qs}` : ""}`);
  }

  async getDocument(documentId: string): Promise<Record<string, unknown>> {
    return this.requestJSON(`/api/v1/documents/${encodeURIComponent(documentId)}`);
  }

  async getDocumentFile(documentId: string): Promise<ArrayBuffer> {
    const res = await this.request(`/api/v1/documents/${encodeURIComponent(documentId)}/file`);
    return res.arrayBuffer();
  }

  async getDocumentPreview(documentId: string): Promise<{
    kind: string;
    content_type: string;
    format_label?: string;
    preview_text?: string;
    truncated?: boolean;
  }> {
    return this.requestJSON(`/api/v1/documents/${encodeURIComponent(documentId)}/preview`);
  }

  async approve(
    documentId: string,
    data: Record<string, unknown>,
    noteOrOpts: string | ApproveOptions = "",
    reviewer = "sdk",
  ): Promise<IngestResult> {
    const opts: ApproveOptions =
      typeof noteOrOpts === "string" ? { note: noteOrOpts, reviewer } : noteOrOpts;
    return this.requestJSON(`/api/v1/documents/${encodeURIComponent(documentId)}/approve`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        data,
        note: opts.note ?? "",
        reviewer: opts.reviewer ?? "sdk",
        force: Boolean(opts.force),
        save_memory: Boolean(opts.saveMemory),
      }),
    });
  }

  async reject(documentId: string, reason: string, reviewer = "sdk"): Promise<IngestResult> {
    return this.requestJSON(`/api/v1/documents/${encodeURIComponent(documentId)}/reject`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ reason, reviewer }),
    });
  }

  async reextract(documentId: string, model = ""): Promise<IngestResult> {
    return this.requestJSON(
      `/api/v1/documents/${encodeURIComponent(documentId)}/reextract`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ model }),
      },
      90_000,
    );
  }

  async retryDelivery(documentId: string): Promise<Record<string, unknown>> {
    return this.requestJSON(`/api/v1/documents/${encodeURIComponent(documentId)}/retry-delivery`, {
      method: "POST",
    });
  }

  // ---- Deliveries & Vendor Learning Rules ----

  async listDeliveries(pipeline?: string): Promise<{ deliveries: Record<string, unknown>[] }> {
    const qs = pipeline ? `?pipeline=${encodeURIComponent(pipeline)}` : "";
    return this.requestJSON(`/api/v1/deliveries${qs}`);
  }

  async listCorrections(pipeline?: string): Promise<{ corrections: Record<string, unknown>[] }> {
    const qs = pipeline ? `?pipeline=${encodeURIComponent(pipeline)}` : "";
    return this.requestJSON(`/api/v1/corrections${qs}`);
  }

  async deleteCorrection(id: number | string): Promise<{ deleted: string }> {
    return this.requestJSON(`/api/v1/corrections/${encodeURIComponent(String(id))}`, {
      method: "DELETE",
    });
  }

  // ---- Golden Evals ----

  async listEvalRuns(pipeline?: string): Promise<{ runs: Record<string, unknown>[] }> {
    const qs = pipeline ? `?pipeline=${encodeURIComponent(pipeline)}` : "";
    return this.requestJSON(`/api/v1/eval/runs${qs}`);
  }

  async runEval(pipeline: string, provider = "", model = "", limit = 50): Promise<Record<string, unknown>> {
    return this.requestJSON(
      "/api/v1/eval/run",
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ pipeline, provider, model, limit }),
      },
      120_000,
    );
  }

  // ---- Settings & Compliance (Admin) ----

  async getSettings(): Promise<Record<string, unknown>> {
    return this.requestJSON("/api/v1/settings");
  }

  async saveSettings(payload: Record<string, unknown>): Promise<Record<string, unknown>> {
    return this.requestJSON("/api/v1/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
  }

  async testProvider(
    provider = "",
    model = "",
    reasoningEffort = "",
  ): Promise<Record<string, unknown>> {
    return this.requestJSON("/api/v1/settings/test", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ provider, model, reasoning_effort: reasoningEffort }),
    });
  }

  async listProviders(): Promise<{ providers: Record<string, unknown>[] }> {
    return this.requestJSON("/api/v1/providers");
  }

  async fetchLiveModels(
    provider = "",
    apiBase = "",
    apiKey = "",
  ): Promise<{
    ok: boolean;
    provider: string;
    base_url: string;
    models: Array<{ id: string; display_name?: string }>;
  }> {
    return this.requestJSON("/api/v1/settings/models", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ provider, api_base: apiBase, api_key: apiKey }),
    });
  }

  async testAlert(webhookUrl = ""): Promise<Record<string, unknown>> {
    return this.requestJSON("/api/v1/settings/test-alert", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ url: webhookUrl }),
    });
  }

  async purgeExpired(): Promise<{ purged_blobs: number }> {
    return this.requestJSON("/api/v1/compliance/purge-expired", { method: "POST" });
  }

  // ---- Tamper-Evident Audit Ledger & Readiness ----

  async readyz(): Promise<{ status: string; service: string; version: string }> {
    return this.requestJSON("/api/v1/readyz");
  }

  async verifyAuditChain(): Promise<{
    valid: boolean;
    total_events: number;
    head_hash: string;
    first_tampered_seq?: number;
    first_tampered_id?: string;
    failure_reason?: string;
  }> {
    try {
      return await this.requestJSON("/api/v1/audit/verify");
    } catch (err) {
      if (err instanceof TapisError && err.status === 409 && err.payload && typeof err.payload === "object") {
        return err.payload as {
          valid: boolean;
          total_events: number;
          head_hash: string;
          first_tampered_seq?: number;
          first_tampered_id?: string;
          failure_reason?: string;
        };
      }
      throw err;
    }
  }

  async listAuditEvents(
    pipeline = "",
    documentId = "",
    limit = 0,
  ): Promise<{ events: Record<string, unknown>[] }> {
    const params = new URLSearchParams();
    if (pipeline) params.set("pipeline", pipeline);
    if (documentId) params.set("document_id", documentId);
    if (limit > 0) params.set("limit", String(limit));
    const qs = params.toString();
    return this.requestJSON(`/api/v1/audit/events${qs ? `?${qs}` : ""}`);
  }
}
