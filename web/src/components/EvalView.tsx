import { useCallback, useEffect, useId, useState } from "react";
import { CheckCircle2, FlaskConical, Play, XCircle } from "lucide-react";
import type { UIStrings } from "../i18n";
import { apiFetch } from "../lib/api";
import type { EvalRunRecord } from "../types";

interface EvalViewProps {
  activePipeline: string;
  t: UIStrings["evals"];
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

export function EvalView({ activePipeline, t, onNotify }: EvalViewProps) {
  const [runs, setRuns] = useState<EvalRunRecord[]>([]);
  const [provider, setProvider] = useState<string>("");
  const [model, setModel] = useState<string>("");
  const [running, setRunning] = useState<boolean>(false);
  const provId = useId();
  const modelId = useId();

  const loadRuns = useCallback(async () => {
    const res = await apiFetch<{ runs?: EvalRunRecord[] }>(
      `/api/v1/eval/runs?pipeline=${encodeURIComponent(activePipeline)}`
    );
    if (res.ok && res.data) {
      setRuns(res.data.runs || []);
    }
  }, [activePipeline]);

  useEffect(() => {
    void loadRuns();
  }, [loadRuns]);

  const handleRun = async (e: React.FormEvent) => {
    e.preventDefault();
    setRunning(true);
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
        onNotify(`Accuracy test failed: ${res.errorMessage}`, "error");
        return;
      }
      onNotify(
        `Accuracy test complete: ${(res.data.field_accuracy * 100).toFixed(1)}% field accuracy across ${res.data.sample_count} approved doc(s).`
      );
      await loadRuns();
    } finally {
      setRunning(false);
    }
  };

  return (
    <main id="main-workspace" tabIndex={-1} className="page-main">
      <div className="panel-card">
        <div className="panel-heading">
          <h2>
            <FlaskConical size={17} aria-hidden="true" />
            {t.title} ({activePipeline})
          </h2>
          <span className="badge badge-ink">{t.badge}</span>
        </div>

        <form onSubmit={(e) => void handleRun(e)} style={{ display: "flex", gap: "0.75rem", flexWrap: "wrap", alignItems: "flex-end", marginBottom: "1rem" }}>
          <div className="field-card" style={{ minWidth: "180px" }}>
            <label htmlFor={provId}>{t.providerLabel}</label>
            <select
              id={provId}
              className="pipeline-select"
              value={provider}
              onChange={(e) => setProvider(e.target.value)}
            >
              <option value="">{t.defaultProvider}</option>
              <option value="demo">Built-in Demo</option>
              <option value="gemini">Google Gemini</option>
              <option value="anthropic">Anthropic Claude</option>
              <option value="openai_compat">OpenAI-Compatible / Ollama</option>
            </select>
          </div>
          <div className="field-card" style={{ minWidth: "220px" }}>
            <label htmlFor={modelId}>{t.modelLabel}</label>
            <input
              id={modelId}
              type="text"
              placeholder={t.modelPlaceholder}
              value={model}
              onChange={(e) => setModel(e.target.value)}
            />
          </div>
          <button type="submit" className="btn btn-neon" disabled={running}>
            <Play size={14} aria-hidden="true" />
            {running ? t.running : t.runBtn}
          </button>
        </form>

        <div className="table-wrapper">
          <table>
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
              </tr>
            </thead>
            <tbody>
              {runs.map((r) => (
                <tr key={r.id}>
                  <td className="mono">{r.id}</td>
                  <td>
                    <span className="hash-chip">
                      {r.provider} / {r.model}
                    </span>
                  </td>
                  <td className="mono">{r.sample_count}</td>
                  <td>
                    <span className={`badge ${r.field_accuracy >= 0.95 ? "badge-neon" : "badge-warn"}`}>
                      {r.field_accuracy >= 0.95 ? <CheckCircle2 size={11} /> : <XCircle size={11} />}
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
                </tr>
              ))}
              {runs.length === 0 && (
                <tr>
                  <td colSpan={7} style={{ color: "var(--ink-muted)", padding: "1.2rem" }}>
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
