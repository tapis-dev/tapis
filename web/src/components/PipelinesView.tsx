import { useEffect, useId, useMemo, useRef, useState } from "react";
import { CheckCircle2, FileCode2, FlaskConical, Globe2, Plus, Search, Sparkles, Trash2, Upload } from "lucide-react";
import type { UIStrings } from "../i18n";
import { apiFetch } from "../lib/api";
import type { DraftPipelineResult, DryRunResult, PipelineConfig, TemplateSummary } from "../types";
import { ModalDialog } from "./ModalDialog";

const STARTER_YAML = `# yaml-language-server: $schema=./schemas/pipeline.schema.json
pipeline: custom_claims
version: 1
description: "Extract expense claims and verify totals automatically"

source:
  type: upload

extractor:
  provider: auto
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
  canManage?: boolean;
  t: UIStrings["pipelines"];
  onChanged: (selectedName?: string) => Promise<void>;
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

type PendingEditorAction =
  | { type: "select"; pipeline: PipelineConfig }
  | { type: "new" }
  | { type: "template"; tmpl: TemplateSummary };

export function PipelinesView({
  pipelines,
  activePipeline,
  canManage = true,
  t,
  onChanged,
  onNotify,
}: PipelinesViewProps) {
  const [selectedName, setSelectedName] = useState<string>(activePipeline);
  const [yamlText, setYamlText] = useState<string>("");
  const [baselineYaml, setBaselineYaml] = useState<string>("");
  const [saving, setSaving] = useState<boolean>(false);
  const [deleting, setDeleting] = useState<boolean>(false);
  const [testing, setTesting] = useState<boolean>(false);
  const [previewResult, setPreviewResult] = useState<DryRunResult | null>(null);
  const [yamlErr, setYamlErr] = useState<string>("");
  const [templateErr, setTemplateErr] = useState<string>("");
  const [templates, setTemplates] = useState<TemplateSummary[]>([]);
  const [regionFilter, setRegionFilter] = useState<string>("all");
  const [industryFilter, setIndustryFilter] = useState<string>("all");
  const [templateQuery, setTemplateQuery] = useState<string>("");
  const [loadedTemplateTitle, setLoadedTemplateTitle] = useState<string>("");
  const [pendingAction, setPendingAction] = useState<PendingEditorAction | null>(null);
  const [confirmDeleteName, setConfirmDeleteName] = useState<string | null>(null);
  const [draftModalOpen, setDraftModalOpen] = useState<boolean>(false);
  const [draftDesc, setDraftDesc] = useState<string>("");
  const [draftFile, setDraftFile] = useState<File | null>(null);
  const [drafting, setDrafting] = useState<boolean>(false);
  const [draftErr, setDraftErr] = useState<string>("");
  const editorId = useId();
  const draftPromptId = useId();
  const testFileInputRef = useRef<HTMLInputElement | null>(null);
  const draftFileInputRef = useRef<HTMLInputElement | null>(null);
  const hydratedRef = useRef<boolean>(false);

  const isDirty = yamlText !== baselineYaml;

  // Dynamically derive available regions & industries from live discovered templates
  // so community PRs adding JP/KR/EU/healthcare/legal work with zero frontend edits.
  const regions = useMemo(() => {
    const seen = new Set<string>();
    for (const item of templates) {
      const r = (item.region || item.category || "GLOBAL").toUpperCase();
      seen.add(r);
    }
    const sorted = Array.from(seen).sort((a, b) => {
      if (a === "GLOBAL") return -1;
      if (b === "GLOBAL") return 1;
      return a.localeCompare(b);
    });
    return [
      { key: "all", label: t.catAll },
      ...sorted.map((r) => ({ key: r, label: r === "GLOBAL" ? t.catGlobal : r })),
    ];
  }, [templates, t.catAll, t.catGlobal]);

  const industries = useMemo(() => {
    const seen = new Set<string>();
    for (const item of templates) {
      const ind = (item.industry || "general").toLowerCase();
      seen.add(ind);
    }
    return Array.from(seen).sort((a, b) => a.localeCompare(b));
  }, [templates]);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      const res = await apiFetch<{ templates?: TemplateSummary[] }>("/api/v1/templates");
      if (cancelled) return;
      if (res.ok && res.data) {
        setTemplates(res.data.templates || []);
        setTemplateErr("");
      } else {
        setTemplateErr(`${t.templateLoadErr} ${res.errorMessage}`);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [t.templateLoadErr]);

  // Hydrate editor on first load or when the selected workflow disappears,
  // without clobbering unsaved YAML edits during SSE refreshes.
  useEffect(() => {
    if (selectedName === "__new__") return;
    if (pipelines.length === 0) return;
    const found = pipelines.find((p) => p.pipeline === selectedName) ?? pipelines[0];
    if (!found) return;
    const nextYaml = found.raw_yaml || "";
    if (!hydratedRef.current) {
      hydratedRef.current = true;
      setSelectedName(found.pipeline);
      setYamlText(nextYaml);
      setBaselineYaml(nextYaml);
      setYamlErr("");
      setLoadedTemplateTitle("");
      setPreviewResult(null);
      return;
    }
    if (found.pipeline !== selectedName) {
      // Previously selected workflow was deleted externally; switch only if clean.
      if (!isDirty) {
        setSelectedName(found.pipeline);
        setYamlText(nextYaml);
        setBaselineYaml(nextYaml);
        setYamlErr("");
        setLoadedTemplateTitle("");
        setPreviewResult(null);
      }
      return;
    }
    if (!isDirty && nextYaml !== baselineYaml) {
      setYamlText(nextYaml);
      setBaselineYaml(nextYaml);
    }
  }, [pipelines, selectedName, isDirty, baselineYaml]);

  useEffect(() => {
    if (!isDirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [isDirty]);

  const applyEditorAction = (action: PendingEditorAction) => {
    if (action.type === "select") {
      const nextYaml = action.pipeline.raw_yaml || "";
      hydratedRef.current = true;
      setSelectedName(action.pipeline.pipeline);
      setYamlText(nextYaml);
      setBaselineYaml(nextYaml);
      setYamlErr("");
      setPreviewResult(null);
      setLoadedTemplateTitle("");
      return;
    }
    if (action.type === "new") {
      hydratedRef.current = true;
      setSelectedName("__new__");
      setYamlText(STARTER_YAML);
      setBaselineYaml("");
      setYamlErr("");
      setPreviewResult(null);
      setLoadedTemplateTitle("");
      return;
    }
    hydratedRef.current = true;
    setSelectedName("__new__");
    setYamlText(action.tmpl.raw_yaml);
    setBaselineYaml("");
    setYamlErr("");
    setPreviewResult(null);
    setLoadedTemplateTitle(`${action.tmpl.title} (${action.tmpl.id})`);
  };

  const requestEditorAction = (action: PendingEditorAction) => {
    if (action.type === "select" && action.pipeline.pipeline === selectedName) {
      return;
    }
    if (isDirty) {
      setPendingAction(action);
      return;
    }
    applyEditorAction(action);
  };

  const visibleTemplates = useMemo(() => {
    const q = templateQuery.trim().toLowerCase();
    return templates.filter((item) => {
      const r = (item.region || item.category || "GLOBAL").toUpperCase();
      const ind = (item.industry || "general").toLowerCase();
      if (regionFilter !== "all" && r !== regionFilter) return false;
      if (industryFilter !== "all" && ind !== industryFilter) return false;
      if (q) {
        const hay = [
          item.id,
          item.title,
          item.description,
          r,
          ind,
          ...(item.tags ?? []),
          ...(item.languages ?? []),
        ]
          .join(" ")
          .toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [templates, regionFilter, industryFilter, templateQuery]);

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
      setBaselineYaml(yamlText);
      setLoadedTemplateTitle("");
      if (savedName) setSelectedName(savedName);
      await onChanged(savedName);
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

  const handleConfirmDelete = async () => {
    if (!confirmDeleteName || deleting) return;
    const targetName = confirmDeleteName;
    setDeleting(true);
    try {
      const res = await apiFetch(`/api/v1/pipelines/${encodeURIComponent(targetName)}`, { method: "DELETE" });
      if (res.ok) {
        onNotify(`${t.deletedToastPrefix} "${targetName}".`);
        setConfirmDeleteName(null);
        setBaselineYaml(yamlText);
        hydratedRef.current = false;
        await onChanged();
      } else {
        onNotify(`${t.deleteFailedPrefix} ${res.errorMessage}`, "error");
      }
    } finally {
      setDeleting(false);
    }
  };

  const handleLoadTemplate = (tmpl: TemplateSummary) => {
    requestEditorAction({ type: "template", tmpl });
  };

  const handleGenerateDraft = async () => {
    if (!draftFile && !draftDesc.trim()) {
      setDraftErr(t.draftNeedInputErr);
      return;
    }
    setDraftErr("");
    setDrafting(true);
    try {
      const fd = new FormData();
      if (draftDesc.trim()) fd.append("description", draftDesc.trim());
      if (draftFile) fd.append("file", draftFile);
      const res = await apiFetch<DraftPipelineResult>("/api/v1/pipelines/draft", {
        method: "POST",
        body: fd,
        timeoutMs: 120_000,
      });
      if (res.ok && res.data?.yaml) {
        hydratedRef.current = true;
        setSelectedName("__new__");
        setYamlText(res.data.yaml);
        setBaselineYaml("");
        setYamlErr("");
        setPreviewResult(null);
        const warnNote =
          res.data.warnings && res.data.warnings.length > 0
            ? ` (${res.data.warnings.join(" | ")})`
            : "";
        setLoadedTemplateTitle(`${res.data.pipeline} [${res.data.model}]: ${res.data.summary}${warnNote}`);
        setDraftModalOpen(false);
        setDraftDesc("");
        setDraftFile(null);
        if (draftFileInputRef.current) draftFileInputRef.current.value = "";
        onNotify(`${t.draftDonePrefix}: ${res.data.pipeline} (${res.data.model}, ${res.data.latency_ms}ms)`);
      } else {
        const msg = res.errorMessage;
        setDraftErr(msg);
        onNotify(`${t.draftFailedPrefix} ${msg}`, "error");
      }
    } finally {
      setDrafting(false);
    }
  };

  return (
    <main id="main-workspace" tabIndex={-1} className="split-workspace view-enter">
      <section className="queue-column" aria-label={t.listTitle}>
        <div className="queue-controls">
          <h2 className="queue-controls-title">
            <span>{t.listTitle} ({pipelines.length})</span>
            <button
              type="button"
              className="btn btn-sm btn-neon"
              disabled={!canManage}
              onClick={() => requestEditorAction({ type: "new" })}
            >
              <Plus size={14} aria-hidden="true" />
              {t.newTemplate}
            </button>
          </h2>
        </div>

        <ul className="queue-list" role="list">
          {pipelines.map((p) => (
            <li key={p.pipeline}>
              <button
                type="button"
                aria-current={selectedName === p.pipeline ? "true" : undefined}
                className={`queue-card tone-approved ${selectedName === p.pipeline ? "selected" : ""}`}
                onClick={() => requestEditorAction({ type: "select", pipeline: p })}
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
        {!canManage && (
          <div role="status" className="policy-strip mismatch">
            <span>{t.readOnlyAdminNotice}</span>
          </div>
        )}

        {templateErr && (
          <div role="alert" className="validation-banner">
            {templateErr}
          </div>
        )}

        {templates.length > 0 && (
          <section className="panel-card" aria-label={t.galleryTitle}>
            <div className="panel-heading">
              <h2>
                <Globe2 size={16} aria-hidden="true" />
                {t.galleryTitle} ({visibleTemplates.length})
              </h2>
              <div className="toolbar-group template-filter-bar">
                <div className="queue-search-wrap template-search-wrap">
                  <Search size={14} className="queue-search-icon" aria-hidden="true" />
                  <input
                    type="search"
                    dir="auto"
                    className="queue-search-input"
                    aria-label={t.searchPlaceholder}
                    placeholder={t.searchPlaceholder}
                    value={templateQuery}
                    onChange={(e) => setTemplateQuery(e.target.value)}
                  />
                </div>
                {industries.length > 1 && (
                  <select
                    className="pipeline-select template-industry-select"
                    aria-label={t.industryFilterAria}
                    value={industryFilter}
                    onChange={(e) => setIndustryFilter(e.target.value)}
                  >
                    <option value="all">{t.allIndustries}</option>
                    {industries.map((ind) => (
                      <option key={ind} value={ind}>
                        {ind.charAt(0).toUpperCase() + ind.slice(1)}
                      </option>
                    ))}
                  </select>
                )}
              </div>
            </div>

            <div className="toolbar-group" role="group" aria-label={t.filterAriaLabel} style={{ marginBottom: "0.75rem" }}>
              {regions.map((reg) => (
                <button
                  key={reg.key}
                  type="button"
                  className={`cat-pill ${regionFilter === reg.key ? "active" : ""}`}
                  aria-pressed={regionFilter === reg.key}
                  onClick={() => setRegionFilter(reg.key)}
                >
                  {reg.label}
                </button>
              ))}
            </div>

            {visibleTemplates.length === 0 ? (
              <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: "0.75rem", padding: "0.75rem 0", color: "var(--ink-muted)", fontSize: "0.84rem" }}>
                <span>{t.noTemplateMatch}</span>
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => {
                    setRegionFilter("all");
                    setIndustryFilter("all");
                    setTemplateQuery("");
                  }}
                >
                  {t.clearFiltersBtn}
                </button>
              </div>
            ) : (
              <div className="template-grid">
                {visibleTemplates.map((tmpl) => {
                  const alreadyInstalled = pipelines.some((p) => p.pipeline === tmpl.pipeline);
                  const regBadge = (tmpl.region || tmpl.category || "GLOBAL").toUpperCase();
                  const indBadge = (tmpl.industry || "").toLowerCase();
                  return (
                    <article className="template-card" key={tmpl.id}>
                      <div className="field-head">
                        <div style={{ display: "inline-flex", gap: "0.3rem", flexWrap: "wrap" }}>
                          <span className="badge badge-ink mono">{regBadge}</span>
                          {indBadge && <span className="badge badge-neutral">{indBadge}</span>}
                        </div>
                        {alreadyInstalled ? (
                          <span className="badge badge-neon">{t.activeBadge}</span>
                        ) : (
                          <span className="badge badge-neutral mono">{tmpl.field_count} {t.fieldsSuffix}</span>
                        )}
                      </div>
                      <h3 className="template-card-title" dir="auto">{tmpl.title}</h3>
                      <p className="template-card-desc" dir="auto">{tmpl.description}</p>
                      <div className="template-card-foot">
                        <span className="mono" style={{ fontSize: "0.72rem", color: "var(--ink-muted)" }}>
                          {tmpl.rule_count} {tmpl.rule_count === 1 && t.rulesSuffix === "checks" ? "check" : t.rulesSuffix}
                          {tmpl.trigger_count > 0
                            ? ` | ${tmpl.trigger_count} ${tmpl.trigger_count === 1 && t.policySuffix === "review triggers" ? "review trigger" : t.policySuffix}`
                            : ""}
                        </span>
                        <button
                          type="button"
                          className="btn btn-sm"
                          disabled={!canManage}
                          onClick={() => handleLoadTemplate(tmpl)}
                        >
                          <Sparkles size={14} aria-hidden="true" />
                          {t.loadTemplate}
                        </button>
                      </div>
                    </article>
                  );
                })}
              </div>
            )}
          </section>
        )}

        <section className="panel-card" aria-label={t.studioTitle}>
          <div className="panel-heading">
            <h2>
              <FileCode2 size={16} aria-hidden="true" />
              {t.studioTitle}
              {isDirty && canManage && (
                <span className="badge badge-warn" style={{ marginLeft: "0.45rem" }}>
                  {t.unsavedBadge}
                </span>
              )}
            </h2>
            <div className="toolbar-group">
              <input
                ref={testFileInputRef}
                type="file"
                accept=".pdf,.png,.jpg,.jpeg,.webp,.gif,.svg,.tif,.tiff,.bmp,.heic,.heif,.xlsx,.docx,.pptx,.eml,.html,.htm,.csv,.tsv,.xml,.json,.md,.txt"
                hidden
                tabIndex={-1}
                aria-hidden="true"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) void handlePreviewTest(f);
                }}
              />
              {canManage && (
                <button
                  type="button"
                  className="btn btn-sm btn-ink"
                  disabled={testing || saving || deleting || drafting}
                  onClick={() => {
                    setDraftErr("");
                    setDraftModalOpen(true);
                  }}
                >
                  <Sparkles size={14} aria-hidden="true" />
                  {t.draftBtn}
                </button>
              )}
              <button
                type="button"
                className="btn btn-sm"
                disabled={!canManage || testing || saving || deleting}
                onClick={() => void handlePreviewTest()}
              >
                <FlaskConical size={14} aria-hidden="true" />
                {testing ? t.testing : t.testSample}
              </button>
              <button
                type="button"
                className="btn btn-sm"
                disabled={!canManage || testing || saving || deleting}
                onClick={() => testFileInputRef.current?.click()}
              >
                <Upload size={14} aria-hidden="true" />
                {t.testFile}
              </button>
              {canManage && selectedName !== "__new__" && pipelines.length > 1 && (
                <button
                  type="button"
                  className="btn btn-sm btn-danger-outline"
                  disabled={saving || deleting}
                  onClick={() => setConfirmDeleteName(selectedName)}
                >
                  <Trash2 size={14} aria-hidden="true" />
                  {t.deleteBtn}
                </button>
              )}
              {canManage && (
                <button
                  type="button"
                  className="btn btn-sm btn-neon"
                  disabled={saving || deleting}
                  onClick={() => void handleSave()}
                >
                  <CheckCircle2 size={14} aria-hidden="true" />
                  {t.saveActivate}
                </button>
              )}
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
            <div id={`${editorId}-err`} role="alert" className="validation-banner" style={{ marginBottom: "0.75rem" }}>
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
                className="mono dark-code-scroll"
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
              className="mono dark-code-scroll"
              rows={24}
              spellCheck={false}
              aria-invalid={Boolean(yamlErr) || undefined}
              aria-describedby={yamlErr ? `${editorId}-err` : undefined}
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
              readOnly={!canManage}
              onChange={(e) => {
                if (canManage) setYamlText(e.target.value);
              }}
            />
          </div>
        </section>
      </div>

      <ModalDialog
        open={Boolean(pendingAction)}
        title={t.unsavedTitle}
        onClose={() => setPendingAction(null)}
      >
        <p>{t.unsavedDesc}</p>
        <div className="modal-actions">
          <button type="button" className="btn btn-sm" autoFocus onClick={() => setPendingAction(null)}>
            {t.stayBtn}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-danger-outline"
            onClick={() => {
              if (!pendingAction) return;
              const next = pendingAction;
              setPendingAction(null);
              applyEditorAction(next);
            }}
          >
            {t.discardBtn}
          </button>
        </div>
      </ModalDialog>

      <ModalDialog
        open={draftModalOpen}
        title={t.draftModalTitle}
        busy={drafting}
        onClose={() => {
          if (!drafting) setDraftModalOpen(false);
        }}
      >
        <p style={{ marginBottom: "0.75rem" }}>{t.draftModalDesc}</p>
        {draftErr && (
          <div role="alert" className="validation-banner" style={{ marginBottom: "0.75rem" }}>
            {draftErr}
          </div>
        )}
        <div className="field-card" style={{ marginBottom: "0.75rem" }}>
          <label>{t.draftFileLabel}</label>
          <input
            ref={draftFileInputRef}
            type="file"
            accept=".pdf,.png,.jpg,.jpeg,.webp,.gif,.svg,.tif,.tiff,.bmp,.heic,.heif,.xlsx,.docx,.pptx,.eml,.html,.htm,.csv,.tsv,.xml,.json,.md,.txt"
            hidden
            tabIndex={-1}
            aria-hidden="true"
            onChange={(e) => {
              const f = e.target.files?.[0] ?? null;
              setDraftFile(f);
              setDraftErr("");
            }}
          />
          <div style={{ display: "flex", alignItems: "center", gap: "0.5rem", flexWrap: "wrap", marginTop: "0.35rem" }}>
            <button
              type="button"
              className="btn btn-sm"
              disabled={drafting}
              onClick={() => draftFileInputRef.current?.click()}
            >
              <Upload size={14} aria-hidden="true" />
              {t.draftFileChoose}
            </button>
            {draftFile && (
              <>
                <span className="badge badge-neutral mono">{draftFile.name}</span>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  disabled={drafting}
                  onClick={() => {
                    setDraftFile(null);
                    if (draftFileInputRef.current) draftFileInputRef.current.value = "";
                  }}
                >
                  {t.draftFileClear}
                </button>
              </>
            )}
          </div>
        </div>
        <div className="field-card" style={{ marginBottom: "0.85rem" }}>
          <label htmlFor={draftPromptId}>{t.draftPromptLabel}</label>
          <textarea
            id={draftPromptId}
            rows={4}
            placeholder={t.draftPromptPlaceholder}
            value={draftDesc}
            disabled={drafting}
            onChange={(e) => {
              setDraftDesc(e.target.value);
              setDraftErr("");
            }}
            style={{ width: "100%", resize: "vertical", marginTop: "0.35rem" }}
          />
        </div>
        <div className="modal-actions">
          <button
            type="button"
            className="btn btn-sm"
            disabled={drafting}
            onClick={() => setDraftModalOpen(false)}
          >
            {t.cancelBtn}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-neon"
            disabled={drafting}
            onClick={() => void handleGenerateDraft()}
          >
            <Sparkles size={14} aria-hidden="true" />
            {drafting ? t.draftGenerating : t.draftGenerateBtn}
          </button>
        </div>
      </ModalDialog>

      <ModalDialog
        open={Boolean(confirmDeleteName)}
        title={t.deleteConfirmTitle}
        busy={deleting}
        onClose={() => setConfirmDeleteName(null)}
      >
        <p>
          {t.deleteConfirmDesc} (<code className="mono">{confirmDeleteName}</code>)
        </p>
        <div className="modal-actions">
          <button
            type="button"
            className="btn btn-sm"
            autoFocus
            disabled={deleting}
            onClick={() => setConfirmDeleteName(null)}
          >
            {t.cancelBtn}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-danger-outline"
            disabled={deleting}
            onClick={() => void handleConfirmDelete()}
          >
            <Trash2 size={14} aria-hidden="true" />
            {t.confirmDeleteBtn}
          </button>
        </div>
      </ModalDialog>
    </main>
  );
}
