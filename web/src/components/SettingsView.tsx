import { useCallback, useEffect, useId, useState } from "react";
import { Bell, CheckCircle2, Lock, PlugZap, Save, ShieldCheck, SlidersHorizontal, Trash2 } from "lucide-react";
import type { UIStrings } from "../i18n";
import { apiFetch } from "../lib/api";
import type { RuntimeSettingsView } from "../types";
import { PasswordInput } from "./PasswordInput";
import { ProviderLogo } from "./ProviderLogos";

interface SettingsViewProps {
  activePipeline: string;
  t: UIStrings["settings"];
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

export function SettingsView({ activePipeline, t, onNotify }: SettingsViewProps) {
  const [settings, setSettings] = useState<RuntimeSettingsView | null>(null);
  const [defaultProvider, setDefaultProvider] = useState<string>("auto");
  const [apiBase, setApiBase] = useState<string>("");
  const [apiModel, setApiModel] = useState<string>("");
  const [apiKey, setApiKey] = useState<string>("");
  const [geminiKey, setGeminiKey] = useState<string>("");
  const [anthropicKey, setAnthropicKey] = useState<string>("");
  const [monthlyCap, setMonthlyCap] = useState<string>("0");
  const [alertWebhookURL, setAlertWebhookURL] = useState<string>("");
  const [publicBaseURL, setPublicBaseURL] = useState<string>("");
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
    alertUrl: useId(),
    publicUrl: useId(),
  };

  const load = useCallback(async () => {
    const res = await apiFetch<RuntimeSettingsView>("/api/v1/settings");
    if (res.ok && res.data) {
      const s = res.data;
      setSettings(s);
      setDefaultProvider(s.default_provider || "auto");
      setApiBase(s.api_base || "");
      setApiModel(s.api_model || "");
      setMonthlyCap(String(s.monthly_cap_usd || 0));
      setAlertWebhookURL(s.alert_webhook_url || "");
      setPublicBaseURL(s.public_base_url || "");
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const res = await apiFetch("/api/v1/settings", {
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
          alert_webhook_url: alertWebhookURL,
          public_base_url: publicBaseURL,
        }),
      });
      if (res.ok) {
        setApiKey("");
        setGeminiKey("");
        setAnthropicKey("");
        onNotify("AI model, spend limit, and alert settings saved.");
        await load();
      } else {
        onNotify(`Save failed: ${res.errorMessage}`, "error");
      }
    } finally {
      setBusy(false);
    }
  };

  const handleTest = async () => {
    setBusy(true);
    setProbeResult("");
    try {
      const res = await apiFetch<{ ok?: boolean; provider?: string; model?: string; latency_ms?: number; error?: string }>(
        "/api/v1/settings/test",
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ provider: defaultProvider, model: apiModel }),
        }
      );
      if (res.ok && res.data?.ok) {
        setProbeResult(`CONNECTED: ${res.data.provider} / ${res.data.model} (${res.data.latency_ms}ms)`);
        onNotify(`AI connection verified: ${res.data.provider} (${res.data.model})`);
      } else {
        const msg = res.data?.error || res.errorMessage;
        setProbeResult(`FAILED: ${msg}`);
        onNotify(`AI connection failed: ${msg}`, "error");
      }
    } finally {
      setBusy(false);
    }
  };

  const handleTestAlert = async () => {
    setBusy(true);
    try {
      const res = await apiFetch<{ ok?: boolean; error?: string }>("/api/v1/settings/test-alert", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url: alertWebhookURL }),
      });
      if (res.ok && res.data?.ok) {
        onNotify("Test alert sent to your configured webhook URL.");
      } else {
        onNotify(`Alert test failed: ${res.data?.error || res.errorMessage}`, "error");
      }
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteExpiredFiles = async () => {
    setBusy(true);
    try {
      const res = await apiFetch<{ purged_blobs?: number }>("/api/v1/compliance/purge-expired", {
        method: "POST",
      });
      if (res.ok) {
        onNotify(`Cleanup complete: ${res.data?.purged_blobs ?? 0} expired original file(s) removed.`);
      } else {
        onNotify(`Cleanup failed: ${res.errorMessage}`, "error");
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
            {t.title}
          </h2>
          <div className="toolbar-group">
            {settings?.keys_encrypted_at_rest && (
              <span className="badge badge-neon">
                <Lock size={11} aria-hidden="true" />
                {t.encryptedBadge}
              </span>
            )}
            {settings && (
              <span className="badge badge-neutral mono">
                {t.monthSpend} ${settings.monthly_spend_usd.toFixed(4)}
                {settings.monthly_cap_usd > 0 ? ` / $${settings.monthly_cap_usd.toFixed(2)}` : ` ${t.uncapped}`}
              </span>
            )}
            <button type="button" className="btn btn-sm" disabled={busy} onClick={() => void handleDeleteExpiredFiles()}>
              <Trash2 size={13} aria-hidden="true" />
              {t.deleteExpired}
            </button>
            <button type="button" className="btn btn-sm btn-ink" disabled={busy} onClick={() => void handleTest()}>
              <PlugZap size={13} aria-hidden="true" />
              {t.testAI}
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
              <label htmlFor={ids.prov}>{t.defaultModelLabel}</label>
              <select
                id={ids.prov}
                className="pipeline-select"
                value={defaultProvider}
                onChange={(e) => setDefaultProvider(e.target.value)}
              >
                <option value="auto">{t.optAuto}</option>
                <option value="demo">{t.optDemo}</option>
                <option value="gemini">{t.optGemini}</option>
                <option value="anthropic">{t.optAnthropic}</option>
                <option value="openai_compat">{t.optOpenAI}</option>
              </select>
            </div>

            <div className="field-card">
              <label htmlFor={ids.model}>{t.modelOverrideLabel}</label>
              <input
                id={ids.model}
                type="text"
                placeholder="gemini-2.5-flash / claude-sonnet-4-5 / gpt-4o-mini"
                value={apiModel}
                onChange={(e) => setApiModel(e.target.value)}
              />
            </div>

            <div className="field-card">
              <label htmlFor={ids.cap}>{t.spendCapLabel}</label>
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
                <label htmlFor={ids.gem} style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
                  <ProviderLogo provider="gemini" size={14} />
                  {t.geminiKeyLabel}
                </label>
                {settings?.has_gemini_key && <span className="badge badge-neon"><CheckCircle2 size={10} /> {t.keySetBadge}</span>}
              </div>
              <PasswordInput
                id={ids.gem}
                autoComplete="off"
                placeholder={t.keyPlaceholder}
                value={geminiKey}
                onValueChange={setGeminiKey}
              />
            </div>

            <div className="field-card">
              <div className="field-head">
                <label htmlFor={ids.ant} style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
                  <ProviderLogo provider="anthropic" size={14} />
                  {t.anthropicKeyLabel}
                </label>
                {settings?.has_anthropic_key && <span className="badge badge-neon"><CheckCircle2 size={10} /> {t.keySetBadge}</span>}
              </div>
              <PasswordInput
                id={ids.ant}
                autoComplete="off"
                placeholder={t.keyPlaceholder}
                value={anthropicKey}
                onValueChange={setAnthropicKey}
              />
            </div>

            <div className="field-card">
              <div className="field-head">
                <label htmlFor={ids.key} style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
                  <ProviderLogo provider="openai" size={14} />
                  {t.openaiKeyLabel}
                </label>
                {settings?.has_api_key && <span className="badge badge-neon"><CheckCircle2 size={10} /> {t.keySetBadge}</span>}
              </div>
              <PasswordInput
                id={ids.key}
                autoComplete="off"
                placeholder={t.keyPlaceholder}
                value={apiKey}
                onValueChange={setApiKey}
              />
            </div>

            <div className="field-card">
              <label htmlFor={ids.base} style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
                <ProviderLogo provider="ollama" size={14} />
                {t.openaiBaseLabel}
              </label>
              <input
                id={ids.base}
                type="url"
                placeholder="https://api.openai.com/v1 or http://localhost:11434/v1"
                value={apiBase}
                onChange={(e) => setApiBase(e.target.value)}
              />
            </div>
          </div>

          <div className="field-grid">
            <div className="field-card">
              <div className="field-head">
                <label htmlFor={ids.alertUrl}>{t.alertUrlLabel}</label>
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={busy || !alertWebhookURL}
                  onClick={() => void handleTestAlert()}
                >
                  <Bell size={12} aria-hidden="true" />
                  {t.sendTestAlert}
                </button>
              </div>
              <input
                id={ids.alertUrl}
                type="url"
                placeholder="https://hooks.slack.com/services/... or Teams webhook"
                value={alertWebhookURL}
                onChange={(e) => setAlertWebhookURL(e.target.value)}
              />
            </div>

            <div className="field-card">
              <label htmlFor={ids.publicUrl}>{t.publicUrlLabel}</label>
              <input
                id={ids.publicUrl}
                type="url"
                placeholder={origin}
                value={publicBaseURL}
                onChange={(e) => setPublicBaseURL(e.target.value)}
              />
            </div>
          </div>

          <div className="action-footer">
            <span className="conf-pill" style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
              <ShieldCheck size={14} /> {t.privacyHint}
            </span>
            <button type="submit" className="btn btn-neon" disabled={busy}>
              <Save size={14} aria-hidden="true" />
              {t.saveBtn}
            </button>
          </div>
        </form>
      </div>

      <div className="panel-card">
        <div className="panel-heading">
          <h3>{t.integrationsTitle}</h3>
        </div>
        <div style={{ display: "flex", flexDirection: "column", gap: "0.65rem" }}>
          <div>
            <div style={{ fontSize: "0.78rem", fontWeight: 700, marginBottom: "0.25rem" }}>
              {t.autoDetectEndpoint}
            </div>
            <span className="hash-chip">POST {origin}/api/v1/route/ingest?split=true</span>
          </div>
          <div>
            <div style={{ fontSize: "0.78rem", fontWeight: 700, marginBottom: "0.25rem" }}>
              {t.messagingEndpoints}
            </div>
            <div style={{ display: "flex", flexWrap: "wrap", gap: "0.4rem" }}>
              <span className="hash-chip">POST {origin}/api/v1/route/inbound-telegram</span>
              <span className="hash-chip">POST {origin}/api/v1/route/inbound-whatsapp</span>
              <span className="hash-chip">POST {origin}/api/v1/pipelines/{activePipeline}/inbound-email</span>
            </div>
          </div>
          <div>
            <div style={{ fontSize: "0.78rem", fontWeight: 700, marginBottom: "0.25rem" }}>
              {t.csvExportEndpoint}
            </div>
            <span className="hash-chip">
              GET {origin}/api/v1/pipelines/{activePipeline}/export?format=csv_flat&amp;status=DELIVERED
            </span>
          </div>
          <div>
            <div style={{ fontSize: "0.78rem", fontWeight: 700, marginBottom: "0.25rem" }}>
              {t.cliReference}
            </div>
            <div style={{ display: "flex", flexWrap: "wrap", gap: "0.4rem" }}>
              <span className="hash-chip">
                tapis ingest --auto --split --dir ./scans --concurrency 4 --server {origin}
              </span>
              <span className="hash-chip">
                tapis test --fixture templates/fixtures/eu-vat-invoice.json
              </span>
            </div>
          </div>
        </div>
      </div>
    </main>
  );
}
