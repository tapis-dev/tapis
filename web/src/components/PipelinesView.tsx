import { useEffect, useId, useMemo, useRef, useState } from "react";
import { CheckCircle2, FileCode2, FlaskConical, Globe2, Plus, Sparkles, Trash2, Upload } from "lucide-react";
import type { DryRunResult, PipelineConfig, TemplateSummary } from "../types";

const STARTER_YAML = `# yaml-language-server: $schema=./schemas/pipeline.schema.json
pipeline: custom_claims
version: 1
description: "Extract expense claims and verify totals deterministically"

source:
  type: upload

extractor:
  provider: auto
  model: gemini-2.5-flash
  use_vendor_memory: true

schema:
  vendor_name: { type: string, required: true, normalize: [trim] }
  claim_no: { type: string, required: true, normalize: [trim] }
  claim_date: { type: date, required: true, normalize: [date_dmy_to_iso] }
  currency: { type: string, default: "USD", enum: ["USD", "EUR", "MYR", "SGD"], normalize: [currency_code] }
  reimbursable: { type: boolean, default: true }
  subtotal: { type: number, required: true, normalize: [number_clean, round2] }
  tax: { type: number, default: 0, normalize: [number_clean, round2] }
  total: { type: number, required: true, normalize: [number_clean, round2] }

validators:
  - name: total_math
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.01
    message: "Subtotal + tax must equal total"

routing:
  min_confidence: 0.90
  on_duplicate: review_queue
  match_keywords: ["claim", "reimbursement"]

sink:
  type: jsonl
  path: ./data/custom_claims.jsonl
  idempotency_key: "{{vendor_name}}:{{claim_no}}"
`;

interface PipelinesViewProps {
  pipelines: PipelineConfig[];
  activePipeline: string;
  onChanged: (selectedName?: string) => Promise<void>;
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

const CATEGORIES = [
  { key: "all", label: "All" },
  { key: "global", label: "Global" },
  { key: "apac", label: "APAC" },
  { key: "eu", label: "EU" },
  { key: "logistics", label: "Logistics" },
];

export function PipelinesView({ pipelines, activePipeline, onChanged, onNotify }: PipelinesViewProps) {
  const [selectedName, setSelectedName] = useState<string>(activePipeline);
  const [yamlText, setYamlText] = useState<string>("");
  const [saving, setSaving] = useState<boolean>(false);
  const [dryRunning, setDryRunning] = useState<boolean>(false);
  const [dryResult, setDryResult] = useState<DryRunResult | null>(null);
  const [yamlErr, setYamlErr] = useState<string>("");
  const [templates, setTemplates] = useState<TemplateSummary[]>([]);
  const [catFilter, setCatFilter] = useState<string>("all");
  const [loadedTemplateTitle, setLoadedTemplateTitle] = useState<string>("");
  const editorId = useId();
  const dryFileInputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const res = await fetch("/api/v1/templates");
        if (!res.ok || cancelled) return;
        const j = await res.json();
        setTemplates(j.templates || []);
      } catch {
        // Ignore offline fetch issues
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (selectedName === "__new__") return;
    const found = pipelines.find((p) => p.pipeline === selectedName) ?? pipelines[0];
    if (found) {
      setSelectedName(found.pipeline);
      setYamlText(found.raw_yaml || "");
      setYamlErr("");
      setLoadedTemplateTitle("");
      setDryResult(null);
    }
  }, [pipelines, selectedName]);

  const visibleTemplates = useMemo(() => {
    if (catFilter === "all") return templates;
    return templates.filter((t) => t.category === catFilter);
  }, [templates, catFilter]);

  const handleSave = async () => {
    setSaving(true);
    setYamlErr("");
    try {
      const res = await fetch("/api/v1/pipelines", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ yaml: yamlText }),
      });
      const json = await res.json();
      if (!res.ok) {
        setYamlErr(json.error || res.statusText);
        return;
      }
      const savedName = json.pipeline?.pipeline as string | undefined;
      onNotify(`Pipeline "${savedName}" validated and hot-reloaded cleanly.`);
      setLoadedTemplateTitle("");
      await onChanged(savedName);
      if (savedName) setSelectedName(savedName);
    } finally {
      setSaving(false);
    }
  };

  const handleDryRun = async (file?: File) => {
    setDryRunning(true);
    setYamlErr("");
    setDryResult(null);
    try {
      let res: Response;
      if (file) {
        const fd = new FormData();
        fd.append("yaml", yamlText);
        fd.append("file", file);
        res = await fetch("/api/v1/pipelines/dry-run", { method: "POST", body: fd });
      } else {
        res = await fetch("/api/v1/pipelines/dry-run", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ yaml: yamlText, use_sample: true }),
        });
      }
      const json = await res.json();
      if (!res.ok) {
        setYamlErr(json.error || res.statusText);
        return;
      }
      setDryResult(json as DryRunResult);
      onNotify(`Dry-run completed in memory (${json.latency_ms}ms, zero database/sink writes).`);
    } finally {
      setDryRunning(false);
      if (dryFileInputRef.current) dryFileInputRef.current.value = "";
    }
  };

  const handleDelete = async (name: string) => {
    const res = await fetch(`/api/v1/pipelines/${encodeURIComponent(name)}`, { method: "DELETE" });
    if (res.ok) {
      onNotify(`Deleted pipeline "${name}".`);
      await onChanged();
    } else {
      const j = await res.json();
      onNotify(`Delete failed: ${j.error || res.statusText}`, "error");
    }
  };

  const handleLoadTemplate = (tmpl: TemplateSummary) => {
    setSelectedName("__new__");
    setYamlText(tmpl.raw_yaml);
    setYamlErr("");
    setDryResult(null);
    setLoadedTemplateTitle(`${tmpl.title} (${tmpl.id})`);
  };

  return (
    <main id="main-workspace" tabIndex={-1} className="split-workspace">
      <section className="queue-column" aria-label="Registered pipelines">
        <div className="queue-controls">
          <div className="queue-controls-title">
            <span>Pipelines ({pipelines.length})</span>
            <button
              type="button"
              className="btn btn-sm btn-neon"
              onClick={() => {
                setSelectedName("__new__");
                setYamlText(STARTER_YAML);
                setYamlErr("");
                setDryResult(null);
                setLoadedTemplateTitle("");
              }}
            >
              <Plus size={13} aria-hidden="true" />
              New YAML
            </button>
          </div>
        </div>

        <ul className="queue-list" role="list">
          {pipelines.map((p) => (
            <li key={p.pipeline}>
              <button
                type="button"
                className={`queue-card tone-approved ${selectedName === p.pipeline ? "selected" : ""}`}
                onClick={() => {
                  setSelectedName(p.pipeline);
                  setYamlText(p.raw_yaml || "");
                  setYamlErr("");
                  setDryResult(null);
                  setLoadedTemplateTitle("");
                }}
              >
                <span className="queue-card-title">{p.pipeline}</span>
                <span className="meta-row">
                  <span>source: {p.source?.type ?? "upload"}</span>
                  <span className="badge badge-neutral mono">sink: {p.sink?.type ?? "jsonl"}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      </section>

      <div style={{ display: "flex", flexDirection: "column", gap: "1rem", minWidth: 0 }}>
        {/* Embedded Global & Regional Workflow Template Gallery */}
        {templates.length > 0 && (
          <section className="panel-card" aria-label="Community workflow template gallery">
            <div className="panel-heading">
              <h2>
                <Globe2 size={17} aria-hidden="true" />
                Workflow Template Gallery ({visibleTemplates.length})
              </h2>
              <div className="toolbar-group" role="group" aria-label="Filter templates by region or industry">
                {CATEGORIES.map((cat) => (
                  <button
                    key={cat.key}
                    type="button"
                    className={`cat-pill ${catFilter === cat.key ? "active" : ""}`}
                    aria-pressed={catFilter === cat.key}
                    onClick={() => setCatFilter(cat.key)}
                  >
                    {cat.label}
                  </button>
                ))}
              </div>
            </div>

            <div className="template-grid">
              {visibleTemplates.map((tmpl) => {
                const alreadyInstalled = pipelines.some((p) => p.pipeline === tmpl.pipeline);
                return (
                  <article className="template-card" key={tmpl.id}>
                    <div className="field-head">
                      <span className="badge badge-ink mono">{tmpl.category.toUpperCase()}</span>
                      {alreadyInstalled ? (
                        <span className="badge badge-neon">ACTIVE</span>
                      ) : (
                        <span className="badge badge-neutral mono">{tmpl.field_count} fields</span>
                      )}
                    </div>
                    <h3 className="template-card-title">{tmpl.title}</h3>
                    <p className="template-card-desc">{tmpl.description}</p>
                    <div className="template-card-foot">
                      <span className="mono" style={{ fontSize: "0.7rem", color: "var(--ink-muted)" }}>
                        {tmpl.rule_count} rules
                        {tmpl.trigger_count > 0 ? ` | ${tmpl.trigger_count} policy` : ""}
                      </span>
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() => handleLoadTemplate(tmpl)}
                      >
                        <Sparkles size={12} aria-hidden="true" />
                        Load Template
                      </button>
                    </div>
                  </article>
                );
              })}
            </div>
          </section>
        )}

        <section className="panel-card" aria-label="YAML pipeline editor">
          <div className="panel-heading">
            <h2>
              <FileCode2 size={17} aria-hidden="true" />
              Declarative YAML Pipeline Studio
            </h2>
            <div className="toolbar-group">
              <input
                ref={dryFileInputRef}
                type="file"
                accept=".pdf,.png,.jpg,.jpeg,.webp,.svg,.txt"
                className="visually-hidden"
                aria-label="Dry-run local file against YAML"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) void handleDryRun(f);
                }}
              />
              <button
                type="button"
                className="btn btn-sm"
                disabled={dryRunning || saving}
                onClick={() => void handleDryRun()}
              >
                <FlaskConical size={13} aria-hidden="true" />
                {dryRunning ? "Running..." : "Dry-Run Sample"}
              </button>
              <button
                type="button"
                className="btn btn-sm"
                disabled={dryRunning || saving}
                onClick={() => dryFileInputRef.current?.click()}
              >
                <Upload size={13} aria-hidden="true" />
                Dry-Run File
              </button>
              {selectedName !== "__new__" && pipelines.length > 1 && (
                <button
                  type="button"
                  className="btn btn-sm btn-danger-outline"
                  onClick={() => void handleDelete(selectedName)}
                >
                  <Trash2 size={13} aria-hidden="true" />
                  Delete
                </button>
              )}
              <button
                type="button"
                className="btn btn-sm btn-neon"
                disabled={saving}
                onClick={() => void handleSave()}
              >
                <CheckCircle2 size={14} aria-hidden="true" />
                Validate &amp; Hot-Reload
              </button>
            </div>
          </div>

          {loadedTemplateTitle && (
            <div className="policy-strip matched" style={{ marginBottom: "0.75rem" }}>
              <span>
                Loaded template <strong>{loadedTemplateTitle}</strong> into editor. Run <strong>Dry-Run Sample</strong> or click{" "}
                <strong>Validate &amp; Hot-Reload</strong> to activate.
              </span>
            </div>
          )}

          {yamlErr && (
            <div role="alert" className="validation-banner" style={{ marginBottom: "0.75rem" }}>
              <strong>YAML Validation Error:</strong> {yamlErr}
            </div>
          )}

          {dryResult && (
            <div className="panel-card" style={{ marginBottom: "0.85rem", background: "var(--bg-canvas)" }}>
              <div className="panel-heading" style={{ marginBottom: "0.5rem" }}>
                <h3>
                  Dry-Run Sandbox Result ({dryResult.filename})
                  {dryResult.would_auto_approve ? (
                    <span className="badge badge-neon">WOULD AUTO-APPROVE</span>
                  ) : (
                    <span className="badge badge-warn">WOULD ROUTE TO REVIEW</span>
                  )}
                </h3>
                <span className="badge badge-neutral mono">
                  {dryResult.model} | {dryResult.latency_ms}ms | min_conf {Math.round(dryResult.min_confidence * 100)}%
                </span>
              </div>
              {dryResult.validation_errors.length > 0 && (
                <div className="validation-banner" style={{ marginBottom: "0.6rem" }}>
                  <strong>Validation Errors ({dryResult.validation_errors.length}):</strong>
                  <ul>
                    {dryResult.validation_errors.map((e, idx) => (
                      <li key={idx}>
                        <code>{e.rule}</code> ({e.field}): {e.message}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              {dryResult.review_triggers.length > 0 && (
                <div className="policy-strip mismatch" style={{ marginBottom: "0.6rem" }}>
                  <span>
                    <strong>Policy Review Trigger:</strong> {dryResult.review_triggers.map((t) => t.message).join("; ")}
                  </span>
                </div>
              )}
              <pre
                className="mono"
                style={{
                  margin: 0,
                  padding: "0.75rem",
                  borderRadius: "var(--radius-sm)",
                  background: "var(--surface-ink)",
                  color: "#d9f7e2",
                  fontSize: "0.75rem",
                  overflowX: "auto",
                  maxHeight: "220px",
                }}
              >
                {JSON.stringify(dryResult.normalized_data, null, 2)}
              </pre>
            </div>
          )}

          <div className="field-card">
            <label htmlFor={editorId}>Pipeline YAML Definition (persisted to SQLite and hot-reloaded live)</label>
            <textarea
              id={editorId}
              className="mono"
              rows={24}
              spellCheck={false}
              style={{
                width: "100%",
                fontFamily: "var(--font-mono)",
                fontSize: "0.82rem",
                lineHeight: 1.5,
                background: "var(--surface-ink)",
                color: "#e6f5ea",
                borderRadius: "var(--radius-md)",
                padding: "1rem",
                border: "1.5px solid var(--border-strong)",
              }}
              value={yamlText}
              onChange={(e) => setYamlText(e.target.value)}
            />
          </div>
        </section>
      </div>
    </main>
  );
}
