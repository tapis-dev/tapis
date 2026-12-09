import { Fragment, useCallback, useEffect, useId, useState } from "react";
import { CheckCircle2, ChevronDown, ChevronRight, FlaskConical, Play, XCircle } from "lucide-react";
import type { UIStrings } from "../i18n";
import { apiFetch } from "../lib/api";
import type { EvalRunRecord, ProviderCatalogItem } from "../types";
import { ProviderLogo } from "./ProviderLogos";

interface EvalViewProps {
  activePipeline: string;
  t: UIStrings["evals"];
  categoryLabels?: {
    cloud: string;
    gateway: string;
    local: string;
    builtin: string;
  };
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

export function EvalView({ activePipeline, t, categoryLabels, onNotify }: EvalViewProps) {
  const [runs, setRuns] = useState<EvalRunRecord[]>([]);
  const [providers, setProviders] = useState<ProviderCatalogItem[]>([]);
  const [provider, setProvider] = useState<string>("");
  const [model, setModel] = useState<string>("");
  const [running, setRunning] = useState<boolean>(false);
  const [inlineErr, setInlineErr] = useState<string>("");
  const [expandedRunId, setExpandedRunId] = useState<string | null>(null);
  const provId = useId();
  const modelId = useId();

  const loadRuns = useCallback(async () => {
    const [res, provRes] = await Promise.all([
      apiFetch<{ runs?: EvalRunRecord[] }>(
        `/api/v1/eval/runs?pipeline=${encodeURIComponent(activePipeline)}`
      ),
      apiFetch<{ providers?: ProviderCatalogItem[] }>("/api/v1/providers"),
    ]);
    if (provRes.ok && Array.isArray(provRes.data?.providers)) {
      setProviders(provRes.data.providers);
    }
    if (res.ok && res.data) {
      setRuns(res.data.runs || []);
      setInlineErr("");
    } else {
      setInlineErr(`${t.loadErrPrefix} ${res.errorMessage}`);
    }
  }, [activePipeline, t.loadErrPrefix]);

  useEffect(() => {
    void loadRuns();
  }, [loadRuns]);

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
          <button type="submit" className="btn btn-neon" disabled={running}>
            <Play size={14} aria-hidden="true" />
            {running ? t.running : t.runBtn}
          </button>
        </form>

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
