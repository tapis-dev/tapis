import { useCallback, useEffect, useId, useMemo, useRef, useState } from "react";

interface BoundingBox {
  page: number;
  x: number;
  y: number;
  width: number;
  height: number;
}

interface ValidationError {
  rule: string;
  field: string;
  message: string;
}

interface DocumentRecord {
  id: string;
  pipeline_name: string;
  filename: string;
  content_type: string;
  status: string;
  vendor_key: string;
  idempotency_key: string;
  final_data: Record<string, unknown>;
  reject_reason?: string;
  created_at: string;
}

interface ExtractionRecord {
  id: string;
  attempt: number;
  model: string;
  data: Record<string, unknown>;
  confidences: Record<string, number>;
  bounding_boxes?: Record<string, BoundingBox>;
  validation_errors: ValidationError[];
  min_confidence: number;
  token_cost_usd: number;
  latency_ms: number;
}

interface FieldSpec {
  type: string;
  required?: boolean;
  description?: string;
}

interface PipelineConfig {
  pipeline: string;
  version: number;
  description?: string;
  schema: Record<string, FieldSpec>;
}

interface DocumentDetail {
  document: DocumentRecord;
  extraction?: ExtractionRecord;
  pipeline?: PipelineConfig;
}

interface Metrics {
  total_documents: number;
  needs_review: number;
  auto_approved: number;
  human_approved: number;
  delivered: number;
  rejected: number;
  stp_rate: number;
  total_corrections: number;
  total_cost_usd: number;
}

const ORDERED_FIELDS = [
  "vendor_name",
  "invoice_no",
  "invoice_date",
  "currency",
  "subtotal",
  "tax",
  "total",
];

export default function App() {
  const [pipelines, setPipelines] = useState<PipelineConfig[]>([]);
  const [activePipeline, setActivePipeline] = useState<string>("supplier_invoices");
  const [statusFilter, setStatusFilter] = useState<string>("NEEDS_REVIEW");
  const [docs, setDocs] = useState<DocumentRecord[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [detail, setDetail] = useState<DocumentDetail | null>(null);
  const [metrics, setMetrics] = useState<Metrics | null>(null);
  const [formData, setFormData] = useState<Record<string, unknown>>({});
  const [reviewNote, setReviewNote] = useState<string>("");
  const [activeField, setActiveField] = useState<string | null>(null);
  const [validationErrors, setValidationErrors] = useState<ValidationError[]>([]);
  const [statusMsg, setStatusMsg] = useState<string>("");
  const [busy, setBusy] = useState<boolean>(false);
  const [zoom, setZoom] = useState<number>(1);
  const [rotation, setRotation] = useState<number>(0);

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const noteId = useId();
  const pipelineSelectId = useId();

  const fetchOverview = useCallback(
    async (pipe: string, filter: string, preferredId?: string | null) => {
      const [pipeRes, metRes, docRes] = await Promise.all([
        fetch("/api/v1/pipelines"),
        fetch(`/api/v1/metrics?pipeline=${encodeURIComponent(pipe)}`),
        fetch(
          `/api/v1/documents?pipeline=${encodeURIComponent(pipe)}${
            filter ? `&status=${encodeURIComponent(filter)}` : ""
          }`
        ),
      ]);
      if (pipeRes.ok) {
        const pj = await pipeRes.json();
        const list: PipelineConfig[] = pj.pipelines || [];
        setPipelines(list);
        if (list.length > 0 && !list.some((p) => p.pipeline === pipe)) {
          setActivePipeline(list[0].pipeline);
        }
      }
      if (metRes.ok) {
        setMetrics(await metRes.json());
      }
      if (docRes.ok) {
        const dj = await docRes.json();
        const list: DocumentRecord[] = dj.documents || [];
        setDocs(list);
        const nextId =
          preferredId && list.some((d) => d.id === preferredId)
            ? preferredId
            : list[0]?.id ?? null;
        setSelectedId(nextId);
      }
    },
    []
  );

  useEffect(() => {
    void fetchOverview(activePipeline, statusFilter);
  }, [activePipeline, statusFilter, fetchOverview]);

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      setFormData({});
      setValidationErrors([]);
      return;
    }
    let cancelled = false;
    (async () => {
      const res = await fetch(`/api/v1/documents/${encodeURIComponent(selectedId)}`);
      if (!res.ok || cancelled) return;
      const d: DocumentDetail = await res.json();
      setDetail(d);
      const initial =
        d.document.final_data && Object.keys(d.document.final_data).length > 0
          ? d.document.final_data
          : d.extraction?.data ?? {};
      setFormData({ ...initial });
      setValidationErrors(d.extraction?.validation_errors ?? []);
      setReviewNote("");
      setZoom(1);
      setRotation(0);

      const firstErrField = d.extraction?.validation_errors?.[0]?.field ?? null;
      setActiveField(firstErrField);
    })();
    return () => {
      cancelled = true;
    };
  }, [selectedId]);

  const errorByField = useMemo(() => {
    const map: Record<string, ValidationError[]> = {};
    for (const err of validationErrors) {
      if (!map[err.field]) map[err.field] = [];
      map[err.field].push(err);
    }
    return map;
  }, [validationErrors]);

  const scalarFields = useMemo(() => {
    const schema = detail?.pipeline?.schema ?? {};
    const keys = Object.keys(schema).filter((k) => schema[k].type !== "array");
    const ordered = [
      ...ORDERED_FIELDS.filter((k) => keys.includes(k)),
      ...keys.filter((k) => !ORDERED_FIELDS.includes(k)).sort(),
    ];
    // Sort flagged fields to the top so reviewers see issues immediately.
    return ordered.sort((a, b) => {
      const aErr = (errorByField[a]?.length ?? 0) > 0 ? 0 : 1;
      const bErr = (errorByField[b]?.length ?? 0) > 0 ? 0 : 1;
      return aErr - bErr;
    });
  }, [detail, errorByField]);

  const handleLoadSample = async () => {
    setBusy(true);
    setStatusMsg("");
    try {
      const res = await fetch(
        `/api/v1/pipelines/${encodeURIComponent(activePipeline)}/sample`,
        { method: "POST" }
      );
      if (!res.ok) {
        const err = await res.json();
        setStatusMsg(`Sample failed: ${err.error ?? res.statusText}`);
        return;
      }
      const created: DocumentDetail = await res.json();
      if (created.document.status === "DELIVERED") {
        setStatusMsg(
          `Vendor Correction Flywheel applied: ${created.document.filename} auto-approved & delivered!`
        );
        setStatusFilter("");
        await fetchOverview(activePipeline, "", created.document.id);
      } else {
        setStatusMsg(
          `Sample ingested and intercepted by deterministic validator (${created.extraction?.validation_errors.length ?? 0} issue).`
        );
        setStatusFilter("NEEDS_REVIEW");
        await fetchOverview(activePipeline, "NEEDS_REVIEW", created.document.id);
      }
    } finally {
      setBusy(false);
    }
  };

  const handleFileUpload = async (file: File) => {
    setBusy(true);
    setStatusMsg("");
    try {
      const body = new FormData();
      body.append("file", file);
      const res = await fetch(
        `/api/v1/pipelines/${encodeURIComponent(activePipeline)}/ingest`,
        { method: "POST", body }
      );
      const json = await res.json();
      if (!res.ok) {
        setStatusMsg(`Upload failed: ${json.error ?? res.statusText}`);
        return;
      }
      setStatusMsg(
        json.deduplicated
          ? `Exact duplicate skipped (SHA-256 matched existing document ${json.document.id}).`
          : `Ingested ${file.name} -> status ${json.document.status}.`
      );
      const nextFilter = json.document.status === "NEEDS_REVIEW" ? "NEEDS_REVIEW" : "";
      setStatusFilter(nextFilter);
      await fetchOverview(activePipeline, nextFilter, json.document.id);
    } finally {
      setBusy(false);
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  };

  const handleApprove = useCallback(async () => {
    if (!detail || busy) return;
    setBusy(true);
    setStatusMsg("");
    try {
      const payload: Record<string, unknown> = { ...formData };
      const schema = detail.pipeline?.schema ?? {};
      for (const [k, spec] of Object.entries(schema)) {
        if (spec.type === "number" && typeof payload[k] === "string") {
          const parsed = Number(String(payload[k]).replace(/,/g, "").trim());
          if (!Number.isNaN(parsed)) payload[k] = parsed;
        }
      }
      const res = await fetch(
        `/api/v1/documents/${encodeURIComponent(detail.document.id)}/approve`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            data: payload,
            note: reviewNote,
            reviewer: "local-reviewer",
          }),
        }
      );
      const json = await res.json();
      if (res.status === 422) {
        setValidationErrors(json.validation_errors ?? []);
        setStatusMsg("Deterministic validation still failing. Fix highlighted fields first.");
        return;
      }
      if (!res.ok) {
        setStatusMsg(`Approve failed: ${json.error ?? res.statusText}`);
        return;
      }
      setValidationErrors([]);
      setStatusMsg(
        `Approved & delivered ${detail.document.filename}. Vendor correction memory updated!`
      );
      await fetchOverview(activePipeline, statusFilter);
    } finally {
      setBusy(false);
    }
  }, [detail, busy, formData, reviewNote, fetchOverview, activePipeline, statusFilter]);

  const handleReject = useCallback(async () => {
    if (!detail || busy) return;
    setBusy(true);
    setStatusMsg("");
    try {
      const res = await fetch(
        `/api/v1/documents/${encodeURIComponent(detail.document.id)}/reject`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            reason: reviewNote || "Rejected in visual review workbench",
          }),
        }
      );
      if (!res.ok) {
        const j = await res.json();
        setStatusMsg(`Reject failed: ${j.error ?? res.statusText}`);
        return;
      }
      setStatusMsg(`Rejected ${detail.document.filename}.`);
      await fetchOverview(activePipeline, statusFilter);
    } finally {
      setBusy(false);
    }
  }, [detail, busy, reviewNote, fetchOverview, activePipeline, statusFilter]);

  const handleReextract = async () => {
    if (!detail || busy) return;
    setBusy(true);
    setStatusMsg("");
    try {
      const res = await fetch(
        `/api/v1/documents/${encodeURIComponent(detail.document.id)}/reextract`,
        { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }
      );
      if (res.ok) {
        const updated: DocumentDetail = await res.json();
        setDetail(updated);
        setFormData({ ...(updated.extraction?.data ?? {}) });
        setValidationErrors(updated.extraction?.validation_errors ?? []);
        setStatusMsg(`Re-extracted with ${updated.extraction?.model}.`);
        await fetchOverview(activePipeline, statusFilter, updated.document.id);
      }
    } finally {
      setBusy(false);
    }
  };

  // Keyboard-first review shortcuts (IME-safe via isComposing check).
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || !detail) return;
      if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
        e.preventDefault();
        void handleApprove();
      } else if ((e.metaKey || e.ctrlKey) && e.key === "Backspace") {
        e.preventDefault();
        void handleReject();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [detail, handleApprove, handleReject]);

  const activeBox: BoundingBox | null =
    activeField && detail?.extraction?.bounding_boxes
      ? detail.extraction.bounding_boxes[activeField] ?? null
      : null;

  const lineItems = Array.isArray(formData.line_items)
    ? (formData.line_items as Array<Record<string, unknown>>)
    : [];

  return (
    <div className="app-shell">
      <a href="#workbench-main" className="skip-link visually-hidden">
        Skip to review workbench
      </a>

      <header className="topbar">
        <div className="brand">
          <h1>Tapis</h1>
          <span className="badge">tapis.dev</span>
          {pipelines.length > 0 && (
            <>
              <label htmlFor={pipelineSelectId} className="visually-hidden">
                Active pipeline
              </label>
              <select
                id={pipelineSelectId}
                value={activePipeline}
                onChange={(e) => setActivePipeline(e.target.value)}
                className="tab-btn"
              >
                {pipelines.map((p) => (
                  <option key={p.pipeline} value={p.pipeline}>
                    {p.pipeline} (v{p.version})
                  </option>
                ))}
              </select>
            </>
          )}
        </div>

        <div className="topbar-actions">
          <input
            ref={fileInputRef}
            type="file"
            accept=".pdf,.png,.jpg,.jpeg,.webp,.svg,.txt"
            className="visually-hidden"
            aria-label="Upload document file"
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) void handleFileUpload(f);
            }}
          />
          <button
            type="button"
            className="btn"
            disabled={busy}
            onClick={() => fileInputRef.current?.click()}
          >
            Upload Document
          </button>
          <button
            type="button"
            className="btn primary"
            disabled={busy}
            onClick={() => void handleLoadSample()}
          >
            Load Sample Invoice
          </button>
        </div>
      </header>

      {metrics && (
        <section className="metrics-bar" aria-label="Pipeline metrics">
          <div className="metric-card">
            <span className="metric-label">Needs Review</span>
            <span className="metric-value">{metrics.needs_review}</span>
          </div>
          <div className="metric-card">
            <span className="metric-label">Delivered</span>
            <span className="metric-value">{metrics.delivered}</span>
          </div>
          <div className="metric-card">
            <span className="metric-label">Straight-Through (STP)</span>
            <span className="metric-value">{(metrics.stp_rate * 100).toFixed(0)}%</span>
          </div>
          <div className="metric-card">
            <span className="metric-label">Vendor Corrections Learned</span>
            <span className="metric-value">{metrics.total_corrections}</span>
          </div>
          <div className="metric-card">
            <span className="metric-label">Extraction Cost</span>
            <span className="metric-value">${metrics.total_cost_usd.toFixed(4)}</span>
          </div>
        </section>
      )}

      <div className="workspace">
        <aside className="queue-sidebar">
          <div className="queue-header">
            <h2>Document Queue ({docs.length})</h2>
            <nav aria-label="Document status filters" className="filter-tabs">
              {[
                { key: "NEEDS_REVIEW", label: "Review" },
                { key: "DELIVERED", label: "Delivered" },
                { key: "REJECTED", label: "Rejected" },
                { key: "", label: "All" },
              ].map((t) => (
                <button
                  key={t.label}
                  type="button"
                  className="tab-btn"
                  aria-pressed={statusFilter === t.key}
                  onClick={() => setStatusFilter(t.key)}
                >
                  {t.label}
                </button>
              ))}
            </nav>
          </div>

          <ul className="doc-list" role="list">
            {docs.map((doc) => (
              <li key={doc.id}>
                <button
                  type="button"
                  className={`doc-item-btn ${selectedId === doc.id ? "selected" : ""}`}
                  onClick={() => setSelectedId(doc.id)}
                >
                  <span className="doc-title">{doc.filename}</span>
                  <span className="doc-meta">
                    <span>{doc.vendor_key || "unclassified"}</span>
                    <span className={`badge status-${doc.status.toLowerCase()}`}>
                      {doc.status}
                    </span>
                  </span>
                </button>
              </li>
            ))}
            {docs.length === 0 && (
              <li className="doc-meta" style={{ padding: "0.75rem" }}>
                Queue is empty. Click "Load Sample Invoice" above to run a live HITL demo.
              </li>
            )}
          </ul>
        </aside>

        <main id="workbench-main" tabIndex={-1} className="main-workbench">
          {statusMsg && (
            <div role="status" aria-live="polite" className="status-toast">
              {statusMsg}
            </div>
          )}

          {!detail ? (
            <div className="empty-state">
              <h2>Deterministic Document-to-Database Review</h2>
              <p>
                Drop a messy invoice or click <strong>Load Sample Invoice</strong> to test
                deterministic math validation, side-by-side visual review, and the Vendor
                Correction Flywheel.
              </p>
              <button
                type="button"
                className="btn primary"
                disabled={busy}
                onClick={() => void handleLoadSample()}
              >
                Load Sample Messy Invoice
              </button>
            </div>
          ) : (
            <div className="split-pane">
              <div className="panel">
                <div className="panel-header">
                  <h2>Source Document: {detail.document.filename}</h2>
                  <div className="preview-toolbar">
                    <button
                      type="button"
                      className="tab-btn"
                      onClick={() => setZoom((z) => Math.max(0.6, +(z - 0.15).toFixed(2)))}
                    >
                      -
                    </button>
                    <span className="conf-tag">{Math.round(zoom * 100)}%</span>
                    <button
                      type="button"
                      className="tab-btn"
                      onClick={() => setZoom((z) => Math.min(2.0, +(z + 0.15).toFixed(2)))}
                    >
                      +
                    </button>
                    <button
                      type="button"
                      className="tab-btn"
                      onClick={() => setRotation((r) => (r + 90) % 360)}
                    >
                      Rotate 90
                    </button>
                  </div>
                </div>

                <div className="preview-stage">
                  {detail.document.content_type.includes("pdf") ? (
                    <iframe
                      title={`Preview of ${detail.document.filename}`}
                      src={`/api/v1/documents/${encodeURIComponent(detail.document.id)}/file`}
                      style={{ width: "100%", height: "680px", border: 0 }}
                    />
                  ) : (
                    <div
                      className="preview-canvas"
                      style={{
                        transform: `scale(${zoom}) rotate(${rotation}deg)`,
                      }}
                    >
                      <img
                        src={`/api/v1/documents/${encodeURIComponent(detail.document.id)}/file`}
                        alt={`Source document ${detail.document.filename}`}
                      />
                      {activeBox && (
                        <div
                          className={`bbox-overlay ${
                            activeField && (errorByField[activeField]?.length ?? 0) > 0
                              ? "error"
                              : ""
                          }`}
                          style={{
                            left: `${activeBox.x * 100}%`,
                            top: `${activeBox.y * 100}%`,
                            width: `${activeBox.width * 100}%`,
                            height: `${activeBox.height * 100}%`,
                          }}
                        />
                      )}
                    </div>
                  )}
                </div>
              </div>

              <div className="panel">
                <div className="panel-header">
                  <h2>
                    Extracted Fields{" "}
                    <span className={`badge status-${detail.document.status.toLowerCase()}`}>
                      {detail.document.status}
                    </span>
                  </h2>
                  <button
                    type="button"
                    className="tab-btn"
                    disabled={busy}
                    onClick={() => void handleReextract()}
                  >
                    Re-extract
                  </button>
                </div>

                <form
                  className="review-body"
                  method="POST"
                  onSubmit={(e) => {
                    e.preventDefault();
                    void handleApprove();
                  }}
                >
                  {validationErrors.length > 0 && (
                    <div role="alert" className="alert-box">
                      <strong>
                        Deterministic Validation Alert ({validationErrors.length})
                      </strong>
                      <ul>
                        {validationErrors.map((err, idx) => (
                          <li key={`${err.rule}-${idx}`}>
                            <code>{err.field}</code>: {err.message}
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}

                  {scalarFields.map((field) => {
                    const spec = detail.pipeline?.schema?.[field];
                    const errs = errorByField[field] ?? [];
                    const conf = detail.extraction?.confidences?.[field];
                    const inputId = `field-${field}`;
                    const errId = `err-${field}`;
                    const isLowConf = typeof conf === "number" && conf < 0.9;
                    const hasIssue = errs.length > 0 || isLowConf;

                    return (
                      <div className="field-group" key={field}>
                        <div className="field-label-row">
                          <label htmlFor={inputId}>
                            {field}
                            {spec?.required ? " *" : ""}
                          </label>
                          {typeof conf === "number" && (
                            <span className={`conf-tag ${isLowConf ? "low" : ""}`}>
                              conf {(conf * 100).toFixed(0)}%
                            </span>
                          )}
                        </div>
                        <input
                          id={inputId}
                          name={field}
                          type={spec?.type === "date" ? "date" : "text"}
                          inputMode={spec?.type === "number" ? "decimal" : undefined}
                          spellCheck={false}
                          required={Boolean(spec?.required)}
                          aria-invalid={hasIssue ? "true" : undefined}
                          aria-describedby={errs.length > 0 ? errId : undefined}
                          value={
                            formData[field] === undefined || formData[field] === null
                              ? ""
                              : String(formData[field])
                          }
                          onFocus={() => setActiveField(field)}
                          onChange={(e) => {
                            const val = e.target.value;
                            setFormData((prev) => ({ ...prev, [field]: val }));
                            if (errs.length > 0) {
                              setValidationErrors((prev) =>
                                prev.filter((item) => item.field !== field)
                              );
                            }
                          }}
                        />
                        {errs.length > 0 && (
                          <span id={errId} className="field-error-text">
                            {errs[0].message}
                          </span>
                        )}
                      </div>
                    );
                  })}

                  {lineItems.length > 0 && (
                    <div
                      className="field-group"
                      onMouseEnter={() => setActiveField("line_items")}
                    >
                      <table className="line-items-table">
                        <caption className="visually-hidden">Extracted line items</caption>
                        <thead>
                          <tr>
                            <th scope="col">Description</th>
                            <th scope="col">Qty</th>
                            <th scope="col">Unit</th>
                            <th scope="col">Amount</th>
                          </tr>
                        </thead>
                        <tbody>
                          {lineItems.map((row, i) => (
                            <tr key={i}>
                              <td>{String(row.description ?? "")}</td>
                              <td>{String(row.qty ?? "")}</td>
                              <td>{String(row.unit_price ?? "")}</td>
                              <td>{String(row.amount ?? "")}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}

                  <div className="field-group">
                    <label htmlFor={noteId}>
                      Vendor Memory Note (saved as future few-shot rule)
                    </label>
                    <textarea
                      id={noteId}
                      name="review_note"
                      rows={2}
                      placeholder="e.g. SST 6% is stamped near bottom right for this supplier"
                      value={reviewNote}
                      onChange={(e) => setReviewNote(e.target.value)}
                    />
                  </div>

                  <div className="action-bar">
                    <span className="kbd-hints">
                      <kbd>Tab</kbd> next field | <kbd>Cmd/Ctrl+Enter</kbd> approve |{" "}
                      <kbd>Cmd/Ctrl+Backspace</kbd> reject
                    </span>
                    <div style={{ display: "flex", gap: "0.5rem" }}>
                      <button
                        type="button"
                        className="btn danger"
                        disabled={busy}
                        onClick={() => void handleReject()}
                      >
                        Reject
                      </button>
                      <button type="submit" className="btn primary" disabled={busy}>
                        Approve &amp; Sync
                      </button>
                    </div>
                  </div>
                </form>
              </div>
            </div>
          )}
        </main>
      </div>
    </div>
  );
}
