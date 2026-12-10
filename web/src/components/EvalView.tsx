import { Fragment, useCallback, useEffect, useId, useState } from "react";
import { AlertTriangle, CheckCircle2, ChevronDown, ChevronRight, FlaskConical, Play, Sparkles, XCircle } from "lucide-react";
import type { UIStrings } from "../i18n";
import { apiFetch } from "../lib/api";
import type { EvalRunRecord, FieldErrorInsight, OptimizeInstructionsResult, ProviderCatalogItem } from "../types";
import { ProviderLogo } from "./ProviderLogos";

interface EvalViewProps {
  activePipeline: string;
  canManage?: boolean;
  canRunEval?: boolean;
  t: UIStrings["evals"];
  categoryLabels?: {
    cloud: string;
    gateway: string;
    local: string;
    builtin: string;
  };
  onPipelineUpdated?: () => void;
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

export function EvalView({ activePipeline, canManage = true, canRunEval = true, t, categoryLabels, onPipelineUpdated, onNotify }: EvalViewProps) {
  const [runs, setRuns] = useState<EvalRunRecord[]>([]);
  const [insights, setInsights] = useState<FieldErrorInsight[]>([]);
  const [providers, setProviders] = useState<ProviderCatalogItem[]>([]);
  const [provider, setProvider] = useState<string>("");
  const [model, setModel] = useState<string>("");
  const [running, setRunning] = useState<boolean>(false);
  const [optimizing, setOptimizing] = useState<boolean>(false);
  const [applying, setApplying] = useState<boolean>(false);
  const [proposal, setProposal] = useState<OptimizeInstructionsResult | null>(null);
  const [inlineErr, setInlineErr] = useState<string>("");
  const [expandedRunId, setExpandedRunId] = useState<string | null>(null);
  const provId = useId();
  const modelId = useId();

  const loadRuns = useCallback(async () => {
    const [res, provRes, insRes] = await Promise.all([
      apiFetch<{ runs?: EvalRunRecord[] }>(
        `/api/v1/eval/runs?pipeline=${encodeURIComponent(activePipeline)}`
      ),
      apiFetch<{ providers?: ProviderCatalogItem[] }>("/api/v1/providers"),
      apiFetch<{ insights?: FieldErrorInsight[] }>(
        `/api/v1/pipelines/${encodeURIComponent(activePipeline)}/insights`
      ),
    ]);
    if (provRes.ok && Array.isArray(provRes.data?.providers)) {
      setProviders(provRes.data.providers);
    }
    if (insRes.ok && Array.isArray(insRes.data?.insights)) {
      setInsights(insRes.data.insights);
    } else {
      setInsights([]);
    }
    if (res.ok && res.data) {
      setRuns(res.data.runs || []);
      setInlineErr("");
    } else {
      setInlineErr(`${t.loadErrPrefix} ${res.errorMessage}`);
    }
  }, [activePipeline, t.loadErrPrefix]);

  useEffect(() => {
    setProposal(null);
    void loadRuns();
  }, [loadRuns]);

  const handleOptimize = async () => {
    setOptimizing(true);
    setInlineErr("");
    try {
      const res = await apiFetch<OptimizeInstructionsResult>(
        `/api/v1/pipelines/${encodeURIComponent(activePipeline)}/optimize-instructions`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            provider,
            model,
          }),
          timeoutMs: 120_000,
        }
      );
      if (!res.ok || !res.data) {
        const msg = `${t.optimizeFailedPrefix} ${res.errorMessage}`;
        setInlineErr(msg);
        onNotify(msg, "error");
        return;
      }
      if (res.data.already_optimal) {
        setProposal(null);
        onNotify(t.optimizeOptimalToast);
        return;
      }
      setProposal(res.data);
    } finally {
      setOptimizing(false);
    }
  };

  const handleApplyProposal = async () => {
    if (!proposal?.proposed_yaml) return;
    setApplying(true);
    setInlineErr("");
    try {
      const res = await apiFetch<{ pipeline?: { pipeline?: string } }>("/api/v1/pipelines", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ yaml: proposal.proposed_yaml }),
      });
      if (!res.ok) {
        const msg = `${t.proposalApplyFailedPrefix} ${res.errorMessage}`;
        setInlineErr(msg);
        onNotify(msg, "error");
        return;
      }
      setProposal(null);
      onNotify(t.proposalAppliedToast);
      onPipelineUpdated?.();
      await loadRuns();
    } finally {
      setApplying(false);
    }
  };

  const handleRun = async (e: React.FormEvent) => {
    e.preventDefault();
    setRunning(true);
    setInlineErr("");
    try {
      const res = await apiFetch<EvalRunRecord>("/api/v1/eval/run", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          pipeline: activePipeline,
          provider,
          model,
          limit: 50,
        }),
        timeoutMs: 120_000,
      });
      if (!res.ok || !res.data) {
        const msg = `${t.testFailedPrefix} ${res.errorMessage}`;
        setInlineErr(msg);
        onNotify(msg, "error");
        return;
      }
      onNotify(
        `${t.testCompletePrefix} ${(res.data.field_accuracy * 100).toFixed(1)}% (${res.data.sample_count})`
      );
      setExpandedRunId(res.data.id);
      await loadRuns();
    } finally {
      setRunning(false);
    }
  };

  return (
    <main id="main-workspace" tabIndex={-1} className="page-main view-enter">
      <div className="panel-card">
        <div className="panel-heading">
          <h2>
            <FlaskConical size={17} aria-hidden="true" />
            {t.title} ({activePipeline})
          </h2>
          <span className="badge badge-ink">{t.badge}</span>
        </div>

        {inlineErr && (
          <div role="alert" className="validation-banner" style={{ marginBottom: "0.85rem" }}>
            {inlineErr}
          </div>
        )}

        <form onSubmit={(e) => void handleRun(e)} style={{ display: "flex", gap: "0.75rem", flexWrap: "wrap", alignItems: "flex-end", marginBottom: "1rem" }}>
          <div className="field-card" style={{ minWidth: "180px" }}>
            <label htmlFor={provId} style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
              <ProviderLogo provider={provider || "auto"} size={14} />
              {t.providerLabel}
            </label>
            <select
              id={provId}
              className="pipeline-select"
              disabled={running}
              value={provider}
              onChange={(e) => setProvider(e.target.value)}
            >
              <option value="">{t.defaultProvider}</option>
              {providers.length > 0 ? (
                <>
                  {(["cloud", "gateway", "local", "builtin"] as const).map((cat) => {
                    const group = providers.filter((p) => p.category === cat);
                    if (group.length === 0) return null;
                    const label =
                      cat === "cloud"
                        ? (categoryLabels?.cloud ?? "Cloud Providers")
                        : cat === "gateway"
                          ? (categoryLabels?.gateway ?? "Gateways & Custom Endpoints")
                          : cat === "local"
                            ? (categoryLabels?.local ?? "Local & Self-Hosted ($0)")
                            : (categoryLabels?.builtin ?? "Built-in");
                    return (
                      <optgroup key={cat} label={label}>
                        {group.map((p) => (
                          <option key={p.id} value={p.id}>
                            {p.name}
                          </option>
                        ))}
                      </optgroup>
                    );
                  })}
                </>
              ) : (
                <>
                  <option value="demo">{t.providerDemo}</option>
                  <option value="gemini">{t.providerGemini}</option>
                  <option value="anthropic">{t.providerAnthropic}</option>
                  <option value="openai_compat">{t.providerOpenAI}</option>
                </>
              )}
            </select>
          </div>
          <div className="field-card" style={{ minWidth: "220px" }}>
            <label htmlFor={modelId}>{t.modelLabel}</label>
            <input
              id={modelId}
              type="text"
              list={`${modelId}-list`}
              disabled={running}
              placeholder={t.modelPlaceholder}
              value={model}
              onChange={(e) => setModel(e.target.value)}
            />
            <datalist id={`${modelId}-list`}>
              {(providers.find((p) => p.id === provider)?.models ?? []).map((m) => (
                <option key={m.id} value={m.id}>
                  {m.label}
                </option>
              ))}
            </datalist>
          </div>
          <button type="submit" className="btn btn-neon" disabled={!canRunEval || running || optimizing || applying}>
            <Play size={14} aria-hidden="true" />
            {running ? t.running : t.runBtn}
          </button>
          <button
            type="button"
            className="btn"
            disabled={!canManage || running || optimizing || applying}
            title={!canManage ? t.optimizeAdminHint : undefined}
            onClick={() => void handleOptimize()}
          >
            <Sparkles size={14} aria-hidden="true" />
            {optimizing ? t.optimizing : t.optimizeBtn}
          </button>
        </form>

        {insights.length > 0 && (
          <section className="field-card" style={{ marginBottom: "1rem", padding: "0.85rem 1rem" }}>
            <div className="panel-heading" style={{ marginBottom: "0.55rem" }}>
              <h3 style={{ margin: 0, fontSize: "0.9rem", display: "inline-flex", alignItems: "center", gap: "0.4rem" }}>
                <AlertTriangle size={15} aria-hidden="true" />
                {t.insightsTitle}
              </h3>
              <span className="badge badge-neutral">{t.insightsBadge}</span>
            </div>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(230px, 1fr))", gap: "0.6rem" }}>
              {insights.slice(0, 6).map((ins) => (
                <div
                  key={ins.field}
                  style={{
                    padding: "0.55rem 0.7rem",
                    borderRadius: "var(--radius-sm, 6px)",
                    background: "var(--surface-subtle)",
                    border: "1px solid var(--border)",
                    display: "flex",
                    flexDirection: "column",
                    gap: "0.3rem",
                  }}
                >
                  <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: "0.4rem" }}>
                    <strong className="mono" style={{ fontSize: "0.8rem" }}>{ins.field}</strong>
                    {ins.recurring && <span className="badge badge-warn">{t.insightsRecurringTag}</span>}
                  </div>
                  <div style={{ fontSize: "0.76rem", color: "var(--ink-muted)" }}>
                    {ins.correction_count} {t.insightsFixesUnit} / {ins.distinct_vendors} {t.insightsVendorsUnit}
                  </div>
                  <div style={{ fontSize: "0.75rem", color: "var(--ink-soft)" }}>{ins.suggested_action}</div>
                </div>
              ))}
            </div>
          </section>
        )}

        {proposal && !proposal.already_optimal && (
          <section
            className="field-card"
            style={{
              marginBottom: "1rem",
              padding: "0.95rem 1.05rem",
              border: "1px solid var(--accent-border, var(--border))",
              background: "var(--surface-subtle)",
            }}
          >
            <div className="panel-heading" style={{ marginBottom: "0.55rem" }}>
              <h3 style={{ margin: 0, fontSize: "0.92rem", display: "inline-flex", alignItems: "center", gap: "0.4rem" }}>
                <Sparkles size={15} aria-hidden="true" />
                {t.proposalTitle}
              </h3>
              <span className="badge badge-warn">{t.proposalReviewBadge}</span>
            </div>
            <p style={{ margin: "0 0 0.55rem", fontSize: "0.82rem", color: "var(--ink-soft)" }}>
              {proposal.rationale}
            </p>
            {proposal.targeted_fields && proposal.targeted_fields.length > 0 && (
              <div style={{ display: "flex", flexWrap: "wrap", gap: "0.35rem", alignItems: "center", marginBottom: "0.65rem", fontSize: "0.78rem" }}>
                <strong>{t.proposalTargetsLabel}</strong>
                {proposal.targeted_fields.map((f) => (
                  <span key={f} className="hash-chip mono">{f}</span>
                ))}
              </div>
            )}
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))", gap: "0.7rem", marginBottom: "0.75rem" }}>
              <div className="field-card" style={{ padding: "0.6rem 0.75rem" }}>
                <div style={{ fontSize: "0.74rem", fontWeight: 600, marginBottom: "0.3rem", color: "var(--ink-muted)" }}>
                  {t.proposalBeforeLabel}
                </div>
                <pre style={{ margin: 0, whiteSpace: "pre-wrap", fontSize: "0.76rem", fontFamily: "inherit", color: "var(--ink-soft)" }}>
                  {proposal.current_instructions || t.proposalEmpty}
                </pre>
              </div>
              <div className="field-card" style={{ padding: "0.6rem 0.75rem", borderColor: "var(--ok-ink)" }}>
                <div style={{ fontSize: "0.74rem", fontWeight: 600, marginBottom: "0.3rem", color: "var(--ok-ink)" }}>
                  {t.proposalAfterLabel}
                </div>
                <pre style={{ margin: 0, whiteSpace: "pre-wrap", fontSize: "0.76rem", fontFamily: "inherit" }}>
                  {proposal.proposed_instructions}
                </pre>
              </div>
            </div>
            <div style={{ display: "flex", gap: "0.55rem", flexWrap: "wrap", alignItems: "center" }}>
              <button
                type="button"
                className="btn btn-neon btn-sm"
                disabled={!canManage || applying || !proposal.proposed_yaml}
                onClick={() => void handleApplyProposal()}
              >
                <CheckCircle2 size={14} aria-hidden="true" />
                {applying ? t.proposalApplying : t.proposalApplyBtn}
              </button>
              <button
                type="button"
                className="btn btn-sm"
                disabled={applying}
                onClick={() => setProposal(null)}
              >
                {t.proposalDismissBtn}
              </button>
              {proposal.model && (
                <span className="hash-chip mono" style={{ marginLeft: "auto" }}>
                  {proposal.model} | {proposal.latency_ms}ms
                  {proposal.token_cost_usd ? ` | $${proposal.token_cost_usd.toFixed(4)}` : ""}
                </span>
              )}
            </div>
          </section>
        )}

        <div className="table-wrapper">
          <table className="eval-table">
            <caption className="visually-hidden">{t.title}</caption>
            <thead>
              <tr>
                <th scope="col">{t.colRun}</th>
                <th scope="col">{t.colModel}</th>
                <th scope="col">{t.colSamples}</th>
                <th scope="col">{t.colAccuracy}</th>
                <th scope="col">{t.colRulePass}</th>
                <th scope="col">{t.colCost}</th>
                <th scope="col">{t.colSpeed}</th>
                <th scope="col">{t.colDetails}</th>
              </tr>
            </thead>
            <tbody>
              {runs.map((r) => {
                const expanded = expandedRunId === r.id;
                const docResults = r.results ?? [];
                return (
                  <Fragment key={r.id}>
                    <tr>
                      <td className="mono" title={r.id}>
                        {r.id.length > 12 ? `${r.id.slice(0, 12)}…` : r.id}
                      </td>
                      <td>
                        <span className="hash-chip" title={`${r.provider} / ${r.model}`}>
                          {r.provider} / {r.model}
                        </span>
                      </td>
                      <td className="mono">{r.sample_count}</td>
                      <td>
                        <span className={`badge ${r.field_accuracy >= 0.95 ? "badge-neon" : "badge-warn"}`}>
                          {r.field_accuracy >= 0.95 ? <CheckCircle2 size={11} aria-hidden="true" /> : <XCircle size={11} aria-hidden="true" />}
                          {(r.field_accuracy * 100).toFixed(1)}%
                        </span>
                      </td>
                      <td>
                        <span className={`badge ${r.validator_pass >= 0.95 ? "badge-neon" : "badge-danger"}`}>
                          {(r.validator_pass * 100).toFixed(1)}%
                        </span>
                      </td>
                      <td className="mono">${r.total_cost_usd.toFixed(4)}</td>
                      <td className="mono">{r.avg_latency_ms}ms</td>
                      <td>
                        {docResults.length > 0 && (
                          <button
                            type="button"
                            className="btn btn-sm"
                            aria-expanded={expanded}
                            onClick={() => setExpandedRunId(expanded ? null : r.id)}
                          >
                            {expanded ? <ChevronDown size={13} aria-hidden="true" /> : <ChevronRight size={13} aria-hidden="true" />}
                            {expanded ? t.hideDetailsBtn : t.detailsBtn}
                          </button>
                        )}
                      </td>
                    </tr>
                    {expanded && (
                      <tr>
                        <td colSpan={8} style={{ background: "var(--surface-subtle)", padding: "0.75rem 0.9rem" }}>
                          <div className="eval-detail-enter" style={{ display: "flex", flexDirection: "column", gap: "0.5rem" }}>
                            {docResults.map((dr, idx) => (
                              <div key={`${dr.document_id}-${idx}`} className="field-card" style={{ padding: "0.55rem 0.7rem" }}>
                                <div className="field-head">
                                  <strong className="mono" style={{ fontSize: "0.78rem" }}>
                                    <bdi dir="auto">{dr.filename}</bdi> ({dr.document_id})
                                  </strong>
                                  {dr.error ? (
                                    <span className="badge badge-danger">{t.docErrorLabel}</span>
                                  ) : (
                                    <span className="badge badge-neutral mono">
                                      {((dr.field_accuracy ?? 0) * 100).toFixed(0)}% | {dr.latency_ms ?? 0}ms
                                    </span>
                                  )}
                                </div>
                                {dr.error ? (
                                  <span className="field-err-msg">{dr.error}</span>
                                ) : dr.mismatches && dr.mismatches.length > 0 ? (
                                  <div style={{ display: "flex", flexDirection: "column", gap: "0.2rem", marginTop: "0.25rem", fontSize: "0.78rem" }}>
                                    <strong>{t.mismatchLabel}:</strong>
                                    {dr.mismatches.map((mm, mIdx) => (
                                      <div key={`${mm.field}-${mIdx}`} className="mono">
                                        {mm.field}: <span style={{ color: "var(--danger-ink)" }}><bdi dir="auto">{String(mm.got ?? "")}</bdi></span> -&gt;{" "}
                                        <span style={{ color: "var(--ok-ink)", fontWeight: 700 }}><bdi dir="auto">{String(mm.expected ?? "")}</bdi></span>
                                      </div>
                                    ))}
                                  </div>
                                ) : (
                                  <span style={{ fontSize: "0.76rem", color: "var(--ink-muted)" }}>{t.noMismatches}</span>
                                )}
                              </div>
                            ))}
                          </div>
                        </td>
                      </tr>
                    )}
                  </Fragment>
                );
              })}
              {runs.length === 0 && (
                <tr>
                  <td colSpan={8} style={{ color: "var(--ink-muted)", padding: "1.2rem" }}>
                    {t.empty}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </main>
  );
}
