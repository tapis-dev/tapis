import { useCallback, useEffect, useId, useState } from "react";
import { CheckCircle2, PlugZap, Save, ShieldCheck, SlidersHorizontal } from "lucide-react";
import type { RuntimeSettingsView } from "../types";

interface SettingsViewProps {
  activePipeline: string;
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

export function SettingsView({ activePipeline, onNotify }: SettingsViewProps) {
  const [settings, setSettings] = useState<RuntimeSettingsView | null>(null);
  const [defaultProvider, setDefaultProvider] = useState<string>("auto");
  const [apiBase, setApiBase] = useState<string>("");
  const [apiModel, setApiModel] = useState<string>("");
  const [apiKey, setApiKey] = useState<string>("");
  const [geminiKey, setGeminiKey] = useState<string>("");
  const [anthropicKey, setAnthropicKey] = useState<string>("");
  const [monthlyCap, setMonthlyCap] = useState<string>("0");
  const [busy, setBusy] = useState<boolean>(false);
  const [probeResult, setProbeResult] = useState<string>("");

  const ids = {
    prov: useId(),
    base: useId(),
    model: useId(),
    key: useId(),
    gem: useId(),
    ant: useId(),
    cap: useId(),
  };

  const load = useCallback(async () => {
    const res = await fetch("/api/v1/settings");
    if (res.ok) {
      const s: RuntimeSettingsView = await res.json();
      setSettings(s);
      setDefaultProvider(s.default_provider || "auto");
      setApiBase(s.api_base || "");
      setApiModel(s.api_model || "");
      setMonthlyCap(String(s.monthly_cap_usd || 0));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const res = await fetch("/api/v1/settings", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          default_provider: defaultProvider,
          api_base: apiBase,
          api_model: apiModel,
          api_key: apiKey,
          gemini_key: geminiKey,
          anthropic_key: anthropicKey,
          monthly_cap_usd: Number(monthlyCap) || 0,
        }),
      });
      if (res.ok) {
        setApiKey("");
        setGeminiKey("");
        setAnthropicKey("");
        onNotify("BYOK provider & spend guardrail settings saved.");
        await load();
      } else {
        const j = await res.json();
        onNotify(`Save failed: ${j.error || res.statusText}`, "error");
      }
    } finally {
      setBusy(false);
    }
  };

  const handleTest = async () => {
    setBusy(true);
    setProbeResult("");
    try {
      const res = await fetch("/api/v1/settings/test", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ provider: defaultProvider, model: apiModel }),
      });
      const j = await res.json();
      if (res.ok && j.ok) {
        setProbeResult(`CONNECTED: ${j.provider} / ${j.model} (${j.latency_ms}ms)`);
        onNotify(`Provider probe succeeded: ${j.provider} (${j.model})`);
      } else {
        setProbeResult(`FAILED: ${j.error || res.statusText}`);
        onNotify(`Provider probe failed: ${j.error || res.statusText}`, "error");
      }
    } finally {
      setBusy(false);
    }
  };

  const origin = typeof window !== "undefined" ? window.location.origin : "http://localhost:8080";

  return (
    <main id="main-workspace" tabIndex={-1} className="page-main">
      <div className="panel-card">
        <div className="panel-heading">
          <h2>
            <SlidersHorizontal size={17} aria-hidden="true" />
            BYOK Multimodal Providers &amp; Spend Guardrail
          </h2>
          <div className="toolbar-group">
            {settings && (
              <span className="badge badge-neutral mono">
                Month Spend: ${settings.monthly_spend_usd.toFixed(4)}
                {settings.monthly_cap_usd > 0 ? ` / $${settings.monthly_cap_usd.toFixed(2)}` : " (uncapped)"}
              </span>
            )}
            <button type="button" className="btn btn-sm btn-ink" disabled={busy} onClick={() => void handleTest()}>
              <PlugZap size={13} aria-hidden="true" />
              Test Connection
            </button>
          </div>
        </div>

        {probeResult && (
          <div className={`policy-strip ${probeResult.startsWith("CONNECTED") ? "matched" : "mismatch"}`} style={{ marginBottom: "0.9rem" }}>
            <span>{probeResult}</span>
          </div>
        )}

        <form className="inspector-form" onSubmit={(e) => void handleSave(e)}>
          <div className="field-grid">
            <div className="field-card">
              <label htmlFor={ids.prov}>Default Extractor Provider</label>
              <select
                id={ids.prov}
                className="pipeline-select"
                value={defaultProvider}
                onChange={(e) => setDefaultProvider(e.target.value)}
              >
                <option value="auto">Auto (detect configured BYOK key, else Demo)</option>
                <option value="demo">Built-in Demo (zero API key)</option>
                <option value="gemini">Google Gemini (native PDF + vision)</option>
                <option value="anthropic">Anthropic Claude (native PDF + vision)</option>
                <option value="openai_compat">OpenAI-Compatible (OpenAI / OpenRouter / Ollama)</option>
              </select>
            </div>

            <div className="field-card">
              <label htmlFor={ids.model}>Default Model Override</label>
              <input
                id={ids.model}
                type="text"
                placeholder="gemini-2.5-flash / claude-sonnet-4-5 / gpt-4o-mini"
                value={apiModel}
                onChange={(e) => setApiModel(e.target.value)}
              />
            </div>

            <div className="field-card">
              <label htmlFor={ids.cap}>Monthly Extraction Spend Cap ($USD, 0 = off)</label>
              <input
                id={ids.cap}
                type="text"
                inputMode="decimal"
                value={monthlyCap}
                onChange={(e) => setMonthlyCap(e.target.value)}
              />
            </div>
          </div>

          <div className="field-grid">
            <div className="field-card">
              <div className="field-head">
                <label htmlFor={ids.gem}>Google Gemini API Key</label>
                {settings?.has_gemini_key && <span className="badge badge-neon"><CheckCircle2 size={10} /> Set</span>}
              </div>
              <input
                id={ids.gem}
                type="password"
                autoComplete="off"
                placeholder="Leave blank to keep existing key"
                value={geminiKey}
                onChange={(e) => setGeminiKey(e.target.value)}
              />
            </div>

            <div className="field-card">
              <div className="field-head">
                <label htmlFor={ids.ant}>Anthropic API Key</label>
                {settings?.has_anthropic_key && <span className="badge badge-neon"><CheckCircle2 size={10} /> Set</span>}
              </div>
              <input
                id={ids.ant}
                type="password"
                autoComplete="off"
                placeholder="Leave blank to keep existing key"
                value={anthropicKey}
                onChange={(e) => setAnthropicKey(e.target.value)}
              />
            </div>

            <div className="field-card">
              <div className="field-head">
                <label htmlFor={ids.key}>OpenAI-Compat API Key</label>
                {settings?.has_api_key && <span className="badge badge-neon"><CheckCircle2 size={10} /> Set</span>}
              </div>
              <input
                id={ids.key}
                type="password"
                autoComplete="off"
                placeholder="Leave blank to keep existing key"
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
              />
            </div>

            <div className="field-card">
              <label htmlFor={ids.base}>OpenAI-Compat Base URL (OpenRouter / Ollama)</label>
              <input
                id={ids.base}
                type="url"
                placeholder="https://api.openai.com/v1 or http://localhost:11434/v1"
                value={apiBase}
                onChange={(e) => setApiBase(e.target.value)}
              />
            </div>
          </div>

          <div className="action-footer">
            <span className="conf-pill" style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
              <ShieldCheck size={14} /> Keys are stored locally in SQLite and never sent anywhere except your selected VLM provider.
            </span>
            <button type="submit" className="btn btn-neon" disabled={busy}>
              <Save size={14} aria-hidden="true" />
              Save Settings
            </button>
          </div>
        </form>
      </div>

      <div className="panel-card">
        <div className="panel-heading">
          <h3>Ingestion Endpoints &amp; CLI Quick Reference</h3>
        </div>
        <div style={{ display: "flex", flexDirection: "column", gap: "0.65rem" }}>
          <div>
            <div style={{ fontSize: "0.78rem", fontWeight: 700, marginBottom: "0.25rem" }}>
              Inbound Email Webhook (Postmark / Resend / Mailgun / JSON Base64 attachments)
            </div>
            <span className="hash-chip">POST {origin}/api/v1/pipelines/{activePipeline}/inbound-email</span>
          </div>
          <div>
            <div style={{ fontSize: "0.78rem", fontWeight: 700, marginBottom: "0.25rem" }}>
              Parallel Directory Batch Ingestion CLI
            </div>
            <span className="hash-chip">
              tapis ingest --pipeline {activePipeline} --dir ./invoices --concurrency 4 --server {origin}
            </span>
          </div>
          <div>
            <div style={{ fontSize: "0.78rem", fontWeight: 700, marginBottom: "0.25rem" }}>
              Golden Dataset Regression Eval CLI
            </div>
            <span className="hash-chip">tapis eval --pipeline {activePipeline}</span>
          </div>
        </div>
      </div>
    </main>
  );
}
