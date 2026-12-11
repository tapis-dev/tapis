import { useCallback, useEffect, useId, useMemo, useState } from "react";
import { Bell, CheckCircle2, Copy, Lock, PlugZap, RefreshCw, Save, ShieldCheck, SlidersHorizontal, Trash2 } from "lucide-react";
import type { UIStrings } from "../i18n";
import { apiFetch } from "../lib/api";
import type { LiveModelItem, ProviderCatalogItem, RuntimeSettingsView } from "../types";
import { ModalDialog } from "./ModalDialog";
import { PasswordInput } from "./PasswordInput";
import { ProviderLogo } from "./ProviderLogos";

interface SettingsViewProps {
  activePipeline: string;
  t: UIStrings["settings"];
  a11y: UIStrings["a11y"];
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

function isValidOptionalHTTPURL(val: string): boolean {
  const trimmed = val.trim();
  if (!trimmed) return true;
  try {
    const u = new URL(trimmed);
    return u.protocol === "http:" || u.protocol === "https:";
  } catch {
    return false;
  }
}

export function SettingsView({ activePipeline, t, a11y, onNotify }: SettingsViewProps) {
  const [settings, setSettings] = useState<RuntimeSettingsView | null>(null);
  const [providers, setProviders] = useState<ProviderCatalogItem[]>([]);
  const [liveModels, setLiveModels] = useState<LiveModelItem[]>([]);
  const [fetchingModels, setFetchingModels] = useState<boolean>(false);
  const [defaultProvider, setDefaultProvider] = useState<string>("auto");
  const [apiBase, setApiBase] = useState<string>("");
  const [apiModel, setApiModel] = useState<string>("");
  const [fallbackModel, setFallbackModel] = useState<string>("");
  const [reasoningEffort, setReasoningEffort] = useState<string>("");
  const [fallbackReasoningEffort, setFallbackReasoningEffort] = useState<string>("");
  const [apiKey, setApiKey] = useState<string>("");
  const [geminiKey, setGeminiKey] = useState<string>("");
  const [anthropicKey, setAnthropicKey] = useState<string>("");
  const [monthlyCap, setMonthlyCap] = useState<string>("0");
  const [alertWebhookURL, setAlertWebhookURL] = useState<string>("");
  const [publicBaseURL, setPublicBaseURL] = useState<string>("");
  const [busy, setBusy] = useState<boolean>(false);
  const [loadError, setLoadError] = useState<string>("");
  const [validationErr, setValidationErr] = useState<string>("");
  const [probeOk, setProbeOk] = useState<boolean | null>(null);
  const [probeResult, setProbeResult] = useState<string>("");
  const [purgeModalOpen, setPurgeModalOpen] = useState<boolean>(false);

  const ids = {
    prov: useId(),
    base: useId(),
    model: useId(),
    fallbackModel: useId(),
    effort: useId(),
    fallbackEffort: useId(),
    key: useId(),
    gem: useId(),
    ant: useId(),
    cap: useId(),
    alertUrl: useId(),
    publicUrl: useId(),
  };

  const load = useCallback(async () => {
    const [res, provRes] = await Promise.all([
      apiFetch<RuntimeSettingsView>("/api/v1/settings"),
      apiFetch<{ providers?: ProviderCatalogItem[] }>("/api/v1/providers"),
    ]);
    if (provRes.ok && Array.isArray(provRes.data?.providers)) {
      setProviders(provRes.data.providers);
    }
    if (res.ok && res.data) {
      const s = res.data;
      setSettings(s);
      setDefaultProvider(s.default_provider || "auto");
      setApiBase(s.api_base || "");
      setApiModel(s.api_model || "");
      setFallbackModel(s.fallback_model || "");
      setReasoningEffort(s.reasoning_effort || "");
      setFallbackReasoningEffort(s.fallback_reasoning_effort || "");
      setMonthlyCap(String(s.monthly_cap_usd || 0));
      setAlertWebhookURL(s.alert_webhook_url || "");
      setPublicBaseURL(s.public_base_url || "");
      setLoadError("");
    } else if (res.status === 403) {
      setLoadError(t.accessDeniedNotice);
    } else {
      setLoadError(res.errorMessage);
    }
  }, [t.accessDeniedNotice]);

  useEffect(() => {
    void load();
  }, [load]);

  const activeProviderSpec = useMemo(
    () => providers.find((p) => p.id === defaultProvider) ?? null,
    [providers, defaultProvider],
  );

  const handleSelectProvider = (nextId: string) => {
    setDefaultProvider(nextId);
    setLiveModels([]);
    const spec = providers.find((p) => p.id === nextId);
    if (!spec) return;
    if (spec.protocol === "openai_compat" && spec.default_base_url) {
      setApiBase(spec.default_base_url);
    }
    if (spec.default_model) {
      setApiModel(spec.default_model);
    }
  };

  const handleFetchLiveModels = async () => {
    setFetchingModels(true);
    setValidationErr("");
    try {
      const spec = activeProviderSpec;
      const keyForProbe =
        spec?.protocol === "gemini"
          ? geminiKey
          : spec?.protocol === "anthropic"
            ? anthropicKey
            : apiKey;
      const res = await apiFetch<{ ok?: boolean; models?: LiveModelItem[]; error?: string }>("/api/v1/settings/models", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          provider: defaultProvider,
          api_base: apiBase.trim(),
          api_key: keyForProbe,
        }),
      });
      if (res.ok && res.data?.ok && Array.isArray(res.data.models)) {
        setLiveModels(res.data.models);
        onNotify(`${t.modelsLoadedPrefix} ${res.data.models.length} ${t.modelsLoadedSuffix}`);
      } else {
        onNotify(`${t.modelsFailedPrefix} ${res.data?.error || res.errorMessage}`, "error");
      }
    } finally {
      setFetchingModels(false);
    }
  };

  const hasUnsavedCredentials = useMemo(() => {
    if (!settings) return false;
    return (
      apiKey.trim().length > 0 ||
      geminiKey.trim().length > 0 ||
      anthropicKey.trim().length > 0 ||
      apiBase.trim() !== (settings.api_base || "").trim()
    );
  }, [settings, apiKey, geminiKey, anthropicKey, apiBase]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setValidationErr("");

    const parsedCap = Number(monthlyCap.trim() === "" ? "0" : monthlyCap.trim());
    if (!Number.isFinite(parsedCap) || parsedCap < 0) {
      setValidationErr(t.invalidCapErr);
      return;
    }
    if (
      !isValidOptionalHTTPURL(apiBase) ||
      !isValidOptionalHTTPURL(alertWebhookURL) ||
      !isValidOptionalHTTPURL(publicBaseURL)
    ) {
      setValidationErr(t.invalidUrlErr);
      return;
    }

    setBusy(true);
    try {
      const res = await apiFetch("/api/v1/settings", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          default_provider: defaultProvider,
          api_base: apiBase.trim(),
          api_model: apiModel.trim(),
          fallback_model: fallbackModel.trim(),
          reasoning_effort: reasoningEffort,
          fallback_reasoning_effort: fallbackReasoningEffort,
          api_key: apiKey,
          gemini_key: geminiKey,
          anthropic_key: anthropicKey,
          monthly_cap_usd: parsedCap,
          alert_webhook_url: alertWebhookURL.trim(),
          public_base_url: publicBaseURL.trim(),
        }),
      });
      if (res.ok) {
        setApiKey("");
        setGeminiKey("");
        setAnthropicKey("");
        onNotify(t.savedToast);
        await load();
      } else {
        onNotify(`${t.saveFailedPrefix} ${res.errorMessage}`, "error");
      }
    } finally {
      setBusy(false);
    }
  };

  const handleTest = async () => {
    if (hasUnsavedCredentials) {
      setValidationErr(t.unsavedTestWarning);
      return;
    }
    setValidationErr("");
    setBusy(true);
    setProbeResult("");
    setProbeOk(null);
    try {
      const res = await apiFetch<{ ok?: boolean; provider?: string; model?: string; latency_ms?: number; error?: string }>(
        "/api/v1/settings/test",
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            provider: defaultProvider,
            model: apiModel,
            reasoning_effort: reasoningEffort,
          }),
        }
      );
      if (res.ok && res.data?.ok) {
        setProbeOk(true);
        const msg = `${t.connectedPrefix} ${res.data.provider} / ${res.data.model} (${res.data.latency_ms}ms)`;
        setProbeResult(msg);
        onNotify(msg);
      } else {
        setProbeOk(false);
        const detail = res.data?.error || res.errorMessage;
        const msg = `${t.failedPrefix} ${detail}`;
        setProbeResult(msg);
        onNotify(msg, "error");
      }
    } finally {
      setBusy(false);
    }
  };

  const handleTestAlert = async () => {
    if (!isValidOptionalHTTPURL(alertWebhookURL) || !alertWebhookURL.trim()) {
      setValidationErr(t.invalidUrlErr);
      return;
    }
    setValidationErr("");
    setBusy(true);
    try {
      const res = await apiFetch<{ ok?: boolean; error?: string }>("/api/v1/settings/test-alert", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url: alertWebhookURL.trim() }),
      });
      if (res.ok && res.data?.ok) {
        onNotify(t.alertSentToast);
      } else {
        onNotify(`${t.alertFailedPrefix} ${res.data?.error || res.errorMessage}`, "error");
      }
    } finally {
      setBusy(false);
    }
  };

  const handleConfirmDeleteExpired = async () => {
    setBusy(true);
    try {
      const res = await apiFetch<{ purged_blobs?: number }>("/api/v1/compliance/purge-expired", {
        method: "POST",
      });
      if (res.ok) {
        setPurgeModalOpen(false);
        onNotify(`${t.purgedPrefix} ${res.data?.purged_blobs ?? 0} ${t.purgedSuffix}`);
      } else {
        onNotify(`${t.purgeFailedPrefix} ${res.errorMessage}`, "error");
      }
    } finally {
      setBusy(false);
    }
  };

  const origin = typeof window !== "undefined" ? window.location.origin : "http://localhost:8080";
  const displayBase = (settings?.public_base_url || publicBaseURL || origin).replace(/\/+$/, "");

  return (
    <main id="main-workspace" tabIndex={-1} className="page-main view-enter">
      <div className="panel-card">
        <div className="panel-heading">
          <h2>
            <SlidersHorizontal size={16} aria-hidden="true" />
            {t.title}
          </h2>
          <div className="toolbar-group">
            {settings?.keys_encrypted_at_rest && (
              <span className="badge badge-neon">
                <Lock size={12} aria-hidden="true" />
                {t.encryptedBadge}
              </span>
            )}
            {settings && (
              <span className="badge badge-neutral mono">
                {t.monthSpend} ${settings.monthly_spend_usd.toFixed(4)}
                {settings.monthly_cap_usd > 0 ? ` / $${settings.monthly_cap_usd.toFixed(2)}` : ` ${t.uncapped}`}
              </span>
            )}
            <button
              type="button"
              className="btn btn-sm btn-danger-outline"
              disabled={busy || Boolean(loadError)}
              onClick={() => setPurgeModalOpen(true)}
            >
              <Trash2 size={14} aria-hidden="true" />
              {t.deleteExpired}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ink"
              disabled={busy || Boolean(loadError)}
              onClick={() => void handleTest()}
            >
              <PlugZap size={14} aria-hidden="true" />
              {t.testAI}
            </button>
          </div>
        </div>

        {loadError && (
          <div role="alert" className="validation-banner" style={{ marginBottom: "0.9rem" }}>
            {loadError}
          </div>
        )}

        {validationErr && (
          <div id={`${ids.cap}-err`} role="alert" className="validation-banner" style={{ marginBottom: "0.9rem" }}>
            {validationErr}
          </div>
        )}

        {probeResult && (
          <div className={`policy-strip ${probeOk ? "matched" : "mismatch"}`} style={{ marginBottom: "0.9rem" }}>
            <span>{probeResult}</span>
          </div>
        )}

        {!loadError && (
          <form className="inspector-form" onSubmit={(e) => void handleSave(e)}>
            <div className="field-grid settings-grid">
              <div className="field-card">
                <label htmlFor={ids.prov} style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
                  <ProviderLogo provider={activeProviderSpec?.id ?? defaultProvider} size={16} />
                  {t.defaultModelLabel}
                </label>
                <select
                  id={ids.prov}
                  className="pipeline-select"
                  value={defaultProvider}
                  onChange={(e) => handleSelectProvider(e.target.value)}
                >
                  <option value="auto">{t.optAuto}</option>
                  {providers.length > 0 ? (
                    <>
                      {(["cloud", "gateway", "local", "builtin"] as const).map((cat) => {
                        const group = providers.filter((p) => p.category === cat);
                        if (group.length === 0) return null;
                        const label =
                          cat === "cloud"
                            ? t.catCloud
                            : cat === "gateway"
                              ? t.catGateway
                              : cat === "local"
                                ? t.catLocal
                                : t.catBuiltin;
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
                      <option value="demo">{t.optDemo}</option>
                      <option value="gemini">{t.optGemini}</option>
                      <option value="anthropic">{t.optAnthropic}</option>
                      <option value="openai_compat">{t.optOpenAI}</option>
                    </>
                  )}
                </select>
                {activeProviderSpec && (
                  <div style={{ display: "flex", flexWrap: "wrap", gap: "0.35rem", marginTop: "0.45rem", alignItems: "center" }}>
                    {activeProviderSpec.local_only_safe && (
                      <span className="badge badge-neon">{t.localPrivateBadge}</span>
                    )}
                    {activeProviderSpec.native_pdf && (
                      <span className="badge badge-neutral">{t.nativePdfBadge}</span>
                    )}
                    {activeProviderSpec.env_key && (
                      <span className="badge badge-neutral mono">{activeProviderSpec.env_key}</span>
                    )}
                  </div>
                )}
              </div>

              <div className="field-card">
                <div className="field-head">
                  <label htmlFor={ids.model}>{t.modelOverrideLabel}</label>
                  {defaultProvider !== "demo" && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      style={{ whiteSpace: "nowrap", flexShrink: 0 }}
                      disabled={fetchingModels || busy}
                      onClick={() => void handleFetchLiveModels()}
                    >
                      <RefreshCw size={12} aria-hidden="true" />
                      {fetchingModels ? t.fetchingModels : t.fetchModelsBtn}
                    </button>
                  )}
                </div>
                <input
                  id={ids.model}
                  type="text"
                  list={`${ids.model}-list`}
                  placeholder={activeProviderSpec?.default_model || "e.g. gemini-3.8-flash"}
                  value={apiModel}
                  onChange={(e) => setApiModel(e.target.value)}
                />
                <datalist id={`${ids.model}-list`}>
                  {(activeProviderSpec?.models ?? []).map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.label}
                    </option>
                  ))}
                  {liveModels.map((m) => (
                    <option key={`live-${m.id}`} value={m.id}>
                      {m.display_name || m.id}
                    </option>
                  ))}
                </datalist>
              </div>

              <div className="field-card">
                <div className="field-head">
                  <label htmlFor={ids.fallbackModel}>{t.fallbackModelLabel}</label>
                  <button
                    type="button"
                    className={`btn btn-sm ${fallbackModel.trim().toLowerCase() === "none" ? "btn-ink" : "btn-ghost"}`}
                    style={{ whiteSpace: "nowrap", flexShrink: 0 }}
                    onClick={() => setFallbackModel(fallbackModel.trim().toLowerCase() === "none" ? "" : "none")}
                  >
                    {t.disableFallbackBtn}
                  </button>
                </div>
                <input
                  id={ids.fallbackModel}
                  type="text"
                  list={`${ids.model}-list`}
                  placeholder={t.fallbackModelPlaceholder}
                  value={fallbackModel}
                  onChange={(e) => setFallbackModel(e.target.value)}
                />
              </div>

              <div className="field-card">
                <label htmlFor={ids.effort}>{t.reasoningEffortLabel}</label>
                <select
                  id={ids.effort}
                  className="pipeline-select"
                  value={reasoningEffort}
                  onChange={(e) => setReasoningEffort(e.target.value)}
                >
                  <option value="">{t.effortAuto}</option>
                  <option value="none">{t.effortNone}</option>
                  <option value="minimal">{t.effortMinimal}</option>
                  <option value="low">{t.effortLow}</option>
                  <option value="medium">{t.effortMedium}</option>
                  <option value="high">{t.effortHigh}</option>
                  <option value="xhigh">{t.effortXHigh}</option>
                </select>
              </div>

              <div className="field-card">
                <label htmlFor={ids.fallbackEffort}>{t.fallbackEffortLabel}</label>
                <select
                  id={ids.fallbackEffort}
                  className="pipeline-select"
                  value={fallbackReasoningEffort}
                  onChange={(e) => setFallbackReasoningEffort(e.target.value)}
                >
                  <option value="">{t.effortSameAsPrimary}</option>
                  <option value="none">{t.effortNone}</option>
                  <option value="minimal">{t.effortMinimal}</option>
                  <option value="low">{t.effortLow}</option>
                  <option value="medium">{t.effortMedium}</option>
                  <option value="high">{t.effortHigh}</option>
                  <option value="xhigh">{t.effortXHigh}</option>
                </select>
              </div>

              <div className="field-card">
                <label htmlFor={ids.cap}>{t.spendCapLabel}</label>
                <input
                  id={ids.cap}
                  type="text"
                  inputMode="decimal"
                  aria-invalid={validationErr === t.invalidCapErr || undefined}
                  aria-describedby={validationErr === t.invalidCapErr ? `${ids.cap}-err` : undefined}
                  value={monthlyCap}
                  onChange={(e) => setMonthlyCap(e.target.value)}
                />
              </div>
            </div>

            {activeProviderSpec && activeProviderSpec.models.length > 0 && (
              <div className="field-card" style={{ marginBottom: "0.85rem" }}>
                <div style={{ display: "flex", alignItems: "center", gap: "0.45rem", marginBottom: "0.35rem", fontWeight: 700, fontSize: "0.82rem" }}>
                  <ProviderLogo provider={activeProviderSpec.id} size={16} />
                  <span>{activeProviderSpec.name}</span>
                </div>
                <div className="muted" style={{ fontSize: "0.78rem", marginBottom: "0.45rem" }}>
                  {activeProviderSpec.description}
                </div>
                <div style={{ fontSize: "0.75rem", fontWeight: 600, marginBottom: "0.35rem" }}>
                  {t.recommendedModelsLabel}
                </div>
                <div style={{ display: "flex", flexWrap: "wrap", gap: "0.4rem" }}>
                  {activeProviderSpec.models.map((m) => {
                    const selected = apiModel.trim() === m.id;
                    const priceLabel =
                      m.input_per_1m_usd === 0 && m.output_per_1m_usd === 0
                        ? "$0"
                        : `$${m.input_per_1m_usd}/$${m.output_per_1m_usd}`;
                    return (
                      <button
                        key={m.id}
                        type="button"
                        className={`btn btn-sm ${selected ? "btn-ink" : "btn-ghost"}`}
                        title={m.notes || m.label}
                        onClick={() => setApiModel(m.id)}
                      >
                        <span className="mono">{m.id}</span>
                        <span className="muted" style={{ fontSize: "0.7rem" }}>
                          ({priceLabel})
                        </span>
                      </button>
                    );
                  })}
                </div>
                {liveModels.length > 0 && (
                  <div style={{ marginTop: "0.65rem" }}>
                    <div style={{ fontSize: "0.75rem", fontWeight: 600, marginBottom: "0.35rem" }}>
                      {t.liveModelsLabel} ({liveModels.length})
                    </div>
                    <div style={{ display: "flex", flexWrap: "wrap", gap: "0.35rem", maxHeight: "120px", overflowY: "auto" }}>
                      {liveModels.slice(0, 60).map((m) => (
                        <button
                          key={m.id}
                          type="button"
                          className={`btn btn-sm ${apiModel.trim() === m.id ? "btn-ink" : "btn-ghost"}`}
                          onClick={() => setApiModel(m.id)}
                        >
                          <span className="mono">{m.id}</span>
                        </button>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            )}

            <div className="field-grid settings-grid">
              <div className="field-card">
                <div className="field-head">
                  <label htmlFor={ids.gem} style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
                    <ProviderLogo provider="gemini" size={14} />
                    {t.geminiKeyLabel}
                  </label>
                  {settings?.has_gemini_key && <span className="badge badge-neon"><CheckCircle2 size={12} aria-hidden="true" /> {t.keySetBadge}</span>}
                </div>
                <PasswordInput
                  id={ids.gem}
                  autoComplete="off"
                  placeholder={t.keyPlaceholder}
                  showLabel={a11y.showSecret}
                  hideLabel={a11y.hideSecret}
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
                  {settings?.has_anthropic_key && <span className="badge badge-neon"><CheckCircle2 size={12} aria-hidden="true" /> {t.keySetBadge}</span>}
                </div>
                <PasswordInput
                  id={ids.ant}
                  autoComplete="off"
                  placeholder={t.keyPlaceholder}
                  showLabel={a11y.showSecret}
                  hideLabel={a11y.hideSecret}
                  value={anthropicKey}
                  onValueChange={setAnthropicKey}
                />
              </div>

              <div className="field-card">
                <div className="field-head">
                  <label htmlFor={ids.key} style={{ display: "inline-flex", alignItems: "center", gap: "0.35rem" }}>
                    <ProviderLogo
                      provider={
                        activeProviderSpec && activeProviderSpec.protocol === "openai_compat"
                          ? activeProviderSpec.id
                          : "openai"
                      }
                      size={14}
                    />
                    {t.openaiKeyLabel}
                  </label>
                  {settings?.has_api_key && <span className="badge badge-neon"><CheckCircle2 size={12} aria-hidden="true" /> {t.keySetBadge}</span>}
                </div>
                <PasswordInput
                  id={ids.key}
                  autoComplete="off"
                  placeholder={t.keyPlaceholder}
                  showLabel={a11y.showSecret}
                  hideLabel={a11y.hideSecret}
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
                  placeholder="http://127.0.0.1:11434/v1"
                  aria-invalid={validationErr === t.invalidUrlErr && !isValidOptionalHTTPURL(apiBase) ? true : undefined}
                  aria-describedby={validationErr ? `${ids.cap}-err` : undefined}
                  value={apiBase}
                  onChange={(e) => setApiBase(e.target.value)}
                />
              </div>
            </div>

            <div className="field-grid settings-grid">
              <div className="field-card">
                <div className="field-head">
                  <label htmlFor={ids.alertUrl}>{t.alertUrlLabel}</label>
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={busy || !alertWebhookURL.trim()}
                    onClick={() => void handleTestAlert()}
                  >
                    <Bell size={12} aria-hidden="true" />
                    {t.sendTestAlert}
                  </button>
                </div>
                <input
                  id={ids.alertUrl}
                  type="url"
                  placeholder="https://hooks.slack.com/services/..."
                  aria-invalid={validationErr === t.invalidUrlErr && !isValidOptionalHTTPURL(alertWebhookURL) ? true : undefined}
                  aria-describedby={validationErr ? `${ids.cap}-err` : undefined}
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
                  aria-invalid={validationErr === t.invalidUrlErr && !isValidOptionalHTTPURL(publicBaseURL) ? true : undefined}
                  aria-describedby={validationErr ? `${ids.cap}-err` : undefined}
                  value={publicBaseURL}
                  onChange={(e) => setPublicBaseURL(e.target.value)}
                />
              </div>
            </div>

            <div className="action-footer">
              <span className="privacy-caption">
                <ShieldCheck size={14} aria-hidden="true" /> {t.privacyHint}
              </span>
              <button type="submit" className="btn btn-neon" disabled={busy}>
                <Save size={14} aria-hidden="true" />
                {t.saveBtn}
              </button>
            </div>
          </form>
        )}
      </div>

      <div className="panel-card">
        <div className="panel-heading">
          <h2>{t.integrationsTitle}</h2>
        </div>
        <div style={{ display: "flex", flexDirection: "column", gap: "0.75rem" }}>
          {[
            { label: t.autoDetectEndpoint, cmd: `POST ${displayBase}/api/v1/route/ingest?split=true` },
            { label: `${t.messagingEndpoints} (Telegram)`, cmd: `POST ${displayBase}/api/v1/route/inbound-telegram` },
            { label: `${t.messagingEndpoints} (WhatsApp)`, cmd: `POST ${displayBase}/api/v1/route/inbound-whatsapp` },
            { label: `${t.messagingEndpoints} (Email)`, cmd: `POST ${displayBase}/api/v1/pipelines/${activePipeline}/inbound-email` },
            { label: t.csvExportEndpoint, cmd: `GET ${displayBase}/api/v1/pipelines/${activePipeline}/export?format=csv_flat&status=DELIVERED` },
            { label: t.cliReference, cmd: `tapis ingest --auto --split --dir ./inbox --concurrency 4 && tapis test --fixture templates/fixtures/my-myinvois-full.json` },
          ].map((item) => (
            <div className="field-card" key={item.label}>
              <div className="field-head">
                <span style={{ fontSize: "0.8rem", fontWeight: 700 }}>{item.label}</span>
                <button
                  type="button"
                  className="btn btn-sm"
                  aria-label={`${a11y.copyBtn} ${item.label}`}
                  onClick={() => {
                    if (navigator.clipboard?.writeText) {
                      void navigator.clipboard.writeText(item.cmd).then(() => onNotify(a11y.copiedToast));
                    }
                  }}
                >
                  <Copy size={12} aria-hidden="true" />
                  {a11y.copyBtn}
                </button>
              </div>
              <code className="hash-chip endpoint-chip">{item.cmd}</code>
            </div>
          ))}
        </div>
      </div>

      <ModalDialog
        open={purgeModalOpen}
        title={t.purgeConfirmTitle}
        busy={busy}
        onClose={() => setPurgeModalOpen(false)}
      >
        <p>{t.purgeConfirmDesc}</p>
        <div className="modal-actions">
          <button
            type="button"
            className="btn btn-sm"
            autoFocus
            disabled={busy}
            onClick={() => setPurgeModalOpen(false)}
          >
            {t.cancelBtn}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-danger-outline"
            disabled={busy}
            onClick={() => void handleConfirmDeleteExpired()}
          >
            <Trash2 size={14} aria-hidden="true" />
            {t.confirmPurgeBtn}
          </button>
        </div>
      </ModalDialog>
    </main>
  );
}
