export interface TapisClientOptions {
  baseUrl?: string;
}

export interface IngestResult {
  document: {
    id: string;
    pipeline_name: string;
    filename: string;
    status: string;
    vendor_key: string;
    idempotency_key: string;
    final_data: Record<string, unknown>;
  };
  deduplicated?: boolean;
}

export class TapisClient {
  private readonly baseUrl: string;

  constructor(opts: TapisClientOptions = {}) {
    this.baseUrl = (opts.baseUrl ?? "http://localhost:8080").replace(/\/+$/, "");
  }

  async health(): Promise<{ status: string; service: string; version: string }> {
    const res = await fetch(`${this.baseUrl}/api/v1/health`);
    if (!res.ok) throw new Error(`Tapis health failed: HTTP ${res.status}`);
    return res.json();
  }

  async ingestBlob(pipeline: string, filename: string, data: Blob | Uint8Array): Promise<IngestResult> {
    const form = new FormData();
    const blob = data instanceof Blob ? data : new Blob([data]);
    form.append("file", blob, filename);
    const res = await fetch(`${this.baseUrl}/api/v1/pipelines/${encodeURIComponent(pipeline)}/ingest`, {
      method: "POST",
      body: form,
    });
    if (!res.ok) throw new Error(`Tapis ingest failed: ${await res.text()}`);
    return res.json();
  }

  async approve(documentId: string, data: Record<string, unknown>, note = "", reviewer = "sdk"): Promise<IngestResult> {
    const res = await fetch(`${this.baseUrl}/api/v1/documents/${encodeURIComponent(documentId)}/approve`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ data, note, reviewer }),
    });
    if (!res.ok) throw new Error(`Tapis approve failed: ${await res.text()}`);
    return res.json();
  }

  async listDocuments(pipeline?: string, status?: string): Promise<{ documents: IngestResult["document"][] }> {
    const params = new URLSearchParams();
    if (pipeline) params.set("pipeline", pipeline);
    if (status) params.set("status", status);
    const res = await fetch(`${this.baseUrl}/api/v1/documents?${params.toString()}`);
    if (!res.ok) throw new Error(`Tapis listDocuments failed: HTTP ${res.status}`);
    return res.json();
  }

  async runEval(pipeline: string, provider = "", model = ""): Promise<Record<string, unknown>> {
    const res = await fetch(`${this.baseUrl}/api/v1/eval/run`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ pipeline, provider, model }),
    });
    if (!res.ok) throw new Error(`Tapis runEval failed: ${await res.text()}`);
    return res.json();
  }
}
