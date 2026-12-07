import { useEffect, useId, useMemo, useRef, useState } from "react";
import { CheckCircle2, FileCode2, FlaskConical, Globe2, Plus, Sparkles, Trash2, Upload } from "lucide-react";
import type { UIStrings } from "../i18n";
import { apiFetch } from "../lib/api";
import type { DryRunResult, PipelineConfig, TemplateSummary } from "../types";

const STARTER_YAML = `# yaml-language-server: $schema=./schemas/pipeline.schema.json
pipeline: custom_claims
version: 1
description: "Extract expense claims and verify totals automatically"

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
  t: UIStrings["pipelines"];
  onChanged: (selectedName?: string) => Promise<void>;
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

export function PipelinesView({ pipelines, activePipeline, t, onChanged, onNotify }: PipelinesViewProps) {
  const [selectedName, setSelectedName] = useState<string>(activePipeline);
  const [yamlText, setYamlText] = useState<string>("");
  const [saving, setSaving] = useState<boolean>(false);
  const [testing, setTesting] = useState<boolean>(false);
  const [previewResult, setPreviewResult] = useState<DryRunResult | null>(null);
  const [yamlErr, setYamlErr] = useState<string>("");
  const [templates, setTemplates] = useState<TemplateSummary[]>([]);
  const [catFilter, setCatFilter] = useState<string>("all");
  const [loadedTemplateTitle, setLoadedTemplateTitle] = useState<string>("");
  const editorId = useId();
  const testFileInputRef = useRef<HTMLInputElement | null>(null);

  const categories = [
    { key: "all", label: t.catAll },
    { key: "global", label: t.catGlobal },
    { key: "apac", label: t.catApac },
    { key: "eu", label: t.catEu },
    { key: "logistics", label: t.catLogistics },
  ];

  useEffect(() => {
    let cancelled = false;
    (async () => {
      const res = await apiFetch<{ templates?: TemplateSummary[] }>("/api/v1/templates");
      if (res.ok && res.data && !cancelled) {
        setTemplates(res.data.templates || []);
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
      setPreviewResult(null);
    }
  }, [pipelines, selectedName]);

  const visibleTemplates = useMemo(() => {
    if (catFilter === "all") return templates;
    return templates.filter((item) => item.category === catFilter);
  }, [templates, catFilter]);

  const handleSave = async () => {
    setSaving(true);
    setYamlErr("");
    try {
      const res = await apiFetch<{ pipeline?: { pipeline?: string } }>("/api/v1/pipelines", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ yaml: yamlText }),
      });
      if (!res.ok) {
        setYamlErr(res.errorMessage);
        return;
      }
      const savedName = res.data?.pipeline?.pipeline;
      onNotify(`${t.savedToastPrefix} "${savedName}" ${t.savedToastSuffix}`);
      setLoadedTemplateTitle("");
      await onChanged(savedName);
      if (savedName) setSelectedName(savedName);
    } finally {
      setSaving(false);
    }
  };

  const handlePreviewTest = async (file?: File) => {
    setTesting(true);
    setYamlErr("");
    setPreviewResult(null);
    try {
      let res;
      if (file) {
        const fd = new FormData();
        fd.append("yaml", yamlText);
        fd.append("file", file);
        res = await apiFetch<DryRunResult>("/api/v1/pipelines/dry-run", {
          method: "POST",
          body: fd,
          timeoutMs: 90_000,
        });
      } else {
        res = await apiFetch<DryRunResult>("/api/v1/pipelines/dry-run", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ yaml: yamlText, use_sample: true }),
          timeoutMs: 60_000,
        });
      }
      if (!res.ok || !res.data) {
        setYamlErr(res.errorMessage);
        return;
      }
      setPreviewResult(res.data);
      onNotify(`${t.testDonePrefix} (${res.data.latency_ms}ms, ${t.testDoneSuffix})`);
    } finally {
      setTesting(false);
      if (testFileInputRef.current) testFileInputRef.current.value = "";
    }
  };

  const handleDelete = async (name: string) => {
    const res = await apiFetch(`/api/v1/pipelines/${encodeURIComponent(name)}`, { method: "DELETE" });
    if (res.ok) {
      onNotify(`${t.deletedToastPrefix} "${name}".`);
      await onChanged();
    } else {
      onNotify(`${t.deleteFailedPrefix} ${res.errorMessage}`, "error");
    }
  };

  const handleLoadTemplate = (tmpl: TemplateSummary) => {
    setSelectedName("__new__");
    setYamlText(tmpl.raw_yaml);
    setYamlErr("");
    setPreviewResult(null);
    setLoadedTemplateTitle(`${tmpl.title} (${tmpl.id})`);
  };

  return (
    <main id="main-workspace" tabIndex={-1} className="split-workspace">
      <section className="queue-column" aria-label={t.listTitle}>
        <div className="queue-controls">
          <div className="queue-controls-title">
            <span>{t.listTitle} ({pipelines.length})</span>
            <button
              type="button"
              className="btn btn-sm btn-neon"
              onClick={() => {
                setSelectedName("__new__");
                setYamlText(STARTER_YAML);
                setYamlErr("");
                setPreviewResult(null);
                setLoadedTemplateTitle("");
              }}
            >
              <Plus size={13} aria-hidden="true" />
              {t.newTemplate}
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
                  setPreviewResult(null);
                  setLoadedTemplateTitle("");
                }}
              >
                <span className="queue-card-title">{p.pipeline}</span>
                <span className="meta-row">
                  <span>{t.sourcePrefix} {p.source?.type ?? "upload"}</span>
                  <span className="badge badge-neutral mono">{t.destPrefix} {p.sink?.type ?? "jsonl"}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      </section>

      <div style={{ display: "flex", flexDirection: "column", gap: "1rem", minWidth: 0 }}>
        {templates.length > 0 && (
          <section className="panel-card" aria-label={t.galleryTitle}>
            <div className="panel-heading">
              <h2>
                <Globe2 size={17} aria-hidden="true" />
                {t.galleryTitle} ({visibleTemplates.length})
              </h2>
              <div className="toolbar-group" role="group" aria-label="Filter templates by region or industry">
                {categories.map((cat) => (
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
                        <span className="badge badge-neon">{t.activeBadge}</span>
                      ) : (
                        <span className="badge badge-neutral mono">{tmpl.field_count} {t.fieldsSuffix}</span>
                      )}
                    </div>
                    <h3 className="template-card-title">{tmpl.title}</h3>
                    <p className="template-card-desc">{tmpl.description}</p>
                    <div className="template-card-foot">
                      <span className="mono" style={{ fontSize: "0.7rem", color: "var(--ink-muted)" }}>
                        {tmpl.rule_count} {t.rulesSuffix}
                        {tmpl.trigger_count > 0 ? ` | ${tmpl.trigger_count} ${t.policySuffix}` : ""}
                      </span>
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() => handleLoadTemplate(tmpl)}
                      >
                        <Sparkles size={12} aria-hidden="true" />
                        {t.loadTemplate}
                      </button>
                    </div>
                  </article>
                );
              })}
            </div>
          </section>
        )}

        <section className="panel-card" aria-label={t.studioTitle}>
          <div className="panel-heading">
            <h2>
              <FileCode2 size={17} aria-hidden="true" />
              {t.studioTitle}
            </h2>
            <div className="toolbar-group">
              <input
                ref={testFileInputRef}
                type="file"
                accept=".pdf,.png,.jpg,.jpeg,.webp,.svg,.txt"
                className="visually-hidden"
                aria-label={t.testFile}
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) void handlePreviewTest(f);
                }}
              />
              <button
                type="button"
                className="btn btn-sm"
                disabled={testing || saving}
                onClick={() => void handlePreviewTest()}
              >
                <FlaskConical size={13} aria-hidden="true" />
                {testing ? t.testing : t.testSample}
              </button>
              <button
                type="button"
                className="btn btn-sm"
                disabled={testing || saving}
                onClick={() => testFileInputRef.current?.click()}
              >
                <Upload size={13} aria-hidden="true" />
                {t.testFile}
              </button>
              {selectedName !== "__new__" && pipelines.length > 1 && (
                <button
                  type="button"
                  className="btn btn-sm btn-danger-outline"
                  onClick={() => void handleDelete(selectedName)}
                >
                  <Trash2 size={13} aria-hidden="true" />
                  {t.deleteBtn}
                </button>
              )}
              <button
                type="button"
                className="btn btn-sm btn-neon"
                disabled={saving}
                onClick={() => void handleSave()}
              >
                <CheckCircle2 size={14} aria-hidden="true" />
                {t.saveActivate}
              </button>
            </div>
          </div>

          {loadedTemplateTitle && (
            <div className="policy-strip matched" style={{ marginBottom: "0.75rem" }}>
              <span>
                {t.loadedBannerPrefix} <strong>{loadedTemplateTitle}</strong> {t.loadedBannerSuffix}
              </span>
            </div>
          )}

          {yamlErr && (
            <div role="alert" className="validation-banner" style={{ marginBottom: "0.75rem" }}>
              <strong>{t.yamlErrorPrefix}</strong> {yamlErr}
            </div>
          )}

          {previewResult && (
            <div className="panel-card" style={{ marginBottom: "0.85rem", background: "var(--bg-canvas)" }}>
              <div className="panel-heading" style={{ marginBottom: "0.5rem" }}>
                <h3>
                  {t.previewTitle} ({previewResult.filename})
                  {previewResult.would_auto_approve ? (
                    <span className="badge badge-neon">{t.wouldAuto}</span>
                  ) : (
                    <span className="badge badge-warn">{t.wouldReview}</span>
                  )}
                </h3>
                <span className="badge badge-neutral mono">
                  {previewResult.model} | {previewResult.latency_ms}ms | {Math.round(previewResult.min_confidence * 100)}%
                </span>
              </div>
              {previewResult.validation_errors.length > 0 && (
                <div className="validation-banner" style={{ marginBottom: "0.6rem" }}>
                  <strong>{t.checksFailed} ({previewResult.validation_errors.length}):</strong>
                  <ul>
                    {previewResult.validation_errors.map((e, idx) => (
                      <li key={idx}>
                        <code>{e.rule}</code> ({e.field}): {e.message}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              {previewResult.review_triggers.length > 0 && (
                <div className="policy-strip mismatch" style={{ marginBottom: "0.6rem" }}>
                  <span>
                    <strong>{t.policyTrigger}:</strong> {previewResult.review_triggers.map((item) => item.message).join("; ")}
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
                {JSON.stringify(previewResult.normalized_data, null, 2)}
              </pre>
            </div>
          )}

          <div className="field-card">
            <label htmlFor={editorId}>{t.editorLabel}</label>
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
