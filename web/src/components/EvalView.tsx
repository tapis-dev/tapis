import { useCallback, useEffect, useId, useState } from "react";
import { CheckCircle2, FlaskConical, Play, XCircle } from "lucide-react";
import type { EvalRunRecord } from "../types";

interface EvalViewProps {
  activePipeline: string;
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

export function EvalView({ activePipeline, onNotify }: EvalViewProps) {
  const [runs, setRuns] = useState<EvalRunRecord[]>([]);
  const [provider, setProvider] = useState<string>("");
  const [model, setModel] = useState<string>("");
  const [running, setRunning] = useState<boolean>(false);
  const provId = useId();
  const modelId = useId();

  const loadRuns = useCallback(async () => {
    const res = await fetch(`/api/v1/eval/runs?pipeline=${encodeURIComponent(activePipeline)}`);
    if (res.ok) {
      const j = await res.json();
      setRuns(j.runs || []);
    }
  }, [activePipeline]);

  useEffect(() => {
    void loadRuns();
  }, [loadRuns]);

  const handleRun = async (e: React.FormEvent) => {
    e.preventDefault();
    setRunning(true);
    try {
      const res = await fetch("/api/v1/eval/run", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          pipeline: activePipeline,
          provider,
          model,
          limit: 50,
        }),
      });
      const json = await res.json();
      if (!res.ok) {
        onNotify(`Eval failed: ${json.error || res.statusText}`, "error");
        return;
      }
      onNotify(
        `Golden Eval complete: ${(json.field_accuracy * 100).toFixed(1)}% field accuracy across ${json.sample_count} golden doc(s).`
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
            Golden Dataset Regression Eval ({activePipeline})
          </h2>
          <span className="badge badge-ink">BENCHMARK BEFORE MODEL SWAPS</span>
        </div>

        <form onSubmit={(e) => void handleRun(e)} style={{ display: "flex", gap: "0.75rem", flexWrap: "wrap", alignItems: "flex-end", marginBottom: "1rem" }}>
          <div className="field-card" style={{ minWidth: "180px" }}>
            <label htmlFor={provId}>Candidate Provider</label>
            <select
              id={provId}
              className="pipeline-select"
              value={provider}
              onChange={(e) => setProvider(e.target.value)}
            >
              <option value="">Pipeline Default (auto)</option>
              <option value="demo">Built-in Demo</option>
              <option value="gemini">Google Gemini</option>
              <option value="anthropic">Anthropic Claude</option>
              <option value="openai_compat">OpenAI-Compatible / Ollama</option>
            </select>
          </div>
          <div className="field-card" style={{ minWidth: "220px" }}>
            <label htmlFor={modelId}>Model Override (optional)</label>
            <input
              id={modelId}
              type="text"
              placeholder="e.g. gemini-2.5-flash, gpt-4o-mini"
              value={model}
              onChange={(e) => setModel(e.target.value)}
            />
          </div>
          <button type="submit" className="btn btn-neon" disabled={running}>
            <Play size={14} aria-hidden="true" />
            {running ? "Running Eval..." : "Run Golden Eval"}
          </button>
        </form>

        <div className="table-wrapper">
          <table>
            <caption className="visually-hidden">Golden dataset regression eval history</caption>
            <thead>
              <tr>
                <th scope="col">Run ID</th>
                <th scope="col">Provider / Model</th>
                <th scope="col">Samples</th>
                <th scope="col">Field Accuracy</th>
                <th scope="col">Deterministic Pass</th>
                <th scope="col">Total Cost</th>
                <th scope="col">Avg Latency</th>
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
                    No eval runs yet. Approve at least one document in Review Inbox, then click <strong>Run Golden Eval</strong> (or run <code>tapis eval --pipeline {activePipeline}</code> in CLI).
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
