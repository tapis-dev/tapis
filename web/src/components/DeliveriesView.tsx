import { useCallback, useEffect, useState, type ReactNode } from "react";
import { Database, Download, RefreshCw, ShieldAlert, ShieldCheck } from "lucide-react";
import { apiFetch } from "../lib/api";
import type { AuditChainReport, AuditEvent, DeliveryRecord } from "../types";
import type { UIStrings } from "../i18n";

interface DeliveriesViewProps {
  deliveries: DeliveryRecord[];
  activePipeline?: string;
  canViewAudit?: boolean;
  canOperate?: boolean;
  busy: boolean;
  t: UIStrings["deliveries"];
  statusLabels: UIStrings["statuses"];
  renderStatusBadge: (status: string, labels: UIStrings["statuses"]) => ReactNode;
  onExportDownload: (format: "jsonl" | "csv_flat") => void;
  onSelectDocument: (docID: string) => void;
  onRetryDelivery: (docID: string) => void;
}

export function DeliveriesView({
  deliveries,
  activePipeline = "",
  canViewAudit = true,
  canOperate = true,
  busy,
  t,
  statusLabels,
  renderStatusBadge,
  onExportDownload,
  onSelectDocument,
  onRetryDelivery,
}: DeliveriesViewProps) {
  const [auditReport, setAuditReport] = useState<AuditChainReport | null>(null);
  const [auditEvents, setAuditEvents] = useState<AuditEvent[]>([]);
  const [verifying, setVerifying] = useState(false);

  const loadAudit = useCallback(async () => {
    if (!canViewAudit) return;
    setVerifying(true);
    try {
      const qs = activePipeline ? `?pipeline=${encodeURIComponent(activePipeline)}&limit=30` : "?limit=30";
      const [repRes, evRes] = await Promise.allSettled([
        fetch("/api/v1/audit/verify", { credentials: "same-origin" }).then(async (r) => {
          if (r.status === 200 || r.status === 409) {
            return (await r.json()) as AuditChainReport;
          }
          return null;
        }),
        apiFetch<{ events: AuditEvent[] }>(`/api/v1/audit/events${qs}`),
      ]);
      if (repRes.status === "fulfilled" && repRes.value) {
        setAuditReport(repRes.value);
      }
      if (evRes.status === "fulfilled" && evRes.value.ok && evRes.value.data) {
        setAuditEvents(evRes.value.data.events ?? []);
      }
    } catch {
      // Ignore if audit endpoints are restricted for non-admin roles
    } finally {
      setVerifying(false);
    }
  }, [activePipeline, canViewAudit]);

  useEffect(() => {
    void loadAudit();
  }, [loadAudit]);

  return (
    <main key="deliveries" id="main-workspace" tabIndex={-1} className="page-main view-enter">
      <div className="panel-card">
        <div className="panel-heading">
          <h2>
            <Database size={16} aria-hidden="true" />
            {t.title} ({deliveries.length})
          </h2>
          <div className="toolbar-group">
            <button type="button" className="btn btn-sm" onClick={() => onExportDownload("jsonl")}>
              <Download size={14} aria-hidden="true" />
              {t.exportJsonl}
            </button>
            <button
              type="button"
              className={`btn btn-sm ${deliveries.length > 0 ? "btn-neon" : ""}`}
              onClick={() => onExportDownload("csv_flat")}
            >
              <Download size={14} aria-hidden="true" />
              {t.exportCsv}
            </button>
          </div>
        </div>
        <div className="table-wrapper">
          <table>
            <caption className="visually-hidden">{t.title}</caption>
            <thead>
              <tr>
                <th scope="col">{t.colDoc}</th>
                <th scope="col">{t.colKey}</th>
                <th scope="col">{t.colDest}</th>
                <th scope="col">{t.colStatus}</th>
                <th scope="col">{t.colAttempts}</th>
                <th scope="col">{t.colDetail}</th>
                <th scope="col">{t.colAction}</th>
              </tr>
            </thead>
            <tbody>
              {deliveries.map((d) => (
                <tr key={d.id}>
                  <td className="mono">
                    <button
                      type="button"
                      className="doc-id-link mono"
                      onClick={() => onSelectDocument(d.document_id)}
                    >
                      {d.document_id}
                    </button>
                  </td>
                  <td>
                    <span className="hash-chip key-chip" title={d.idempotency_key}>
                      <bdi dir="auto">{d.idempotency_key}</bdi>
                    </span>
                  </td>
                  <td>
                    <span className="badge badge-neutral mono">{d.sink_type}</span>
                  </td>
                  <td>{renderStatusBadge(d.status, statusLabels)}</td>
                  <td className="mono">{d.attempts}</td>
                  <td className="detail-cell" dir="auto">
                    {d.last_error || d.detail || (d.status_code > 0 ? `HTTP ${d.status_code}` : "-")}
                  </td>
                  <td>
                    <button
                      type="button"
                      className="btn btn-sm"
                      disabled={!canOperate || busy}
                      onClick={() => onRetryDelivery(d.document_id)}
                    >
                      <RefreshCw size={12} aria-hidden="true" />
                      {d.status === "DELIVERED" ? t.replayBtn : t.retryBtn}
                    </button>
                  </td>
                </tr>
              ))}
              {deliveries.length === 0 && (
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

      {canViewAudit && (
        <div className="panel-card">
          <div className="panel-heading">
            <h2>
              {auditReport && !auditReport.valid ? (
                <ShieldAlert size={16} aria-hidden="true" />
              ) : (
                <ShieldCheck size={16} aria-hidden="true" />
              )}
              {t.auditTitle}
              {auditReport && (
                <span
                  className={`badge ${auditReport.valid ? "badge-neon" : "badge-danger"}`}
                  style={{ marginLeft: "0.45rem" }}
                >
                  {auditReport.valid
                    ? `${t.auditIntact} (${auditReport.total_events} ${t.auditEventsLabel})`
                    : `${t.auditTampered} (#${auditReport.first_tampered_seq ?? "?"})`}
                </span>
              )}
            </h2>
            <div className="toolbar-group">
              {auditReport?.head_hash && (
                <span className="hash-chip mono" title={auditReport.head_hash}>
                  {auditReport.head_hash.slice(0, 14)}...
                </span>
              )}
              <button
                type="button"
                className="btn btn-sm"
                disabled={verifying}
                onClick={() => void loadAudit()}
              >
                <RefreshCw size={12} aria-hidden="true" />
                {verifying ? t.auditVerifying : t.auditVerifyBtn}
              </button>
            </div>
          </div>
          {auditReport && !auditReport.valid && auditReport.failure_reason && (
            <div role="alert" className="validation-banner" style={{ margin: "0 0 0.75rem" }}>
              <strong>{auditReport.failure_reason}</strong>
            </div>
          )}
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">{t.auditTitle}</caption>
              <thead>
                <tr>
                  <th scope="col">{t.auditColSeq}</th>
                  <th scope="col">{t.auditColAction}</th>
                  <th scope="col">{t.colDoc}</th>
                  <th scope="col">{t.auditColActor}</th>
                  <th scope="col">{t.auditColTime}</th>
                  <th scope="col">{t.auditColHash}</th>
                </tr>
              </thead>
              <tbody>
                {auditEvents.map((ev) => (
                  <tr key={ev.id}>
                    <td className="mono">{ev.seq}</td>
                    <td>
                      <span
                        className={`badge mono ${
                          ev.action.includes("quarantined") || ev.action.includes("failed")
                            ? "badge-danger"
                            : ev.action.includes("self_correction")
                              ? "badge-warn"
                              : "badge-neutral"
                        }`}
                      >
                        {ev.action}
                      </span>
                    </td>
                    <td className="mono">
                      {ev.document_id ? (
                        <button
                          type="button"
                          className="doc-id-link mono"
                          onClick={() => onSelectDocument(ev.document_id!)}
                        >
                          {ev.document_id}
                        </button>
                      ) : (
                        "-"
                      )}
                    </td>
                    <td className="mono">
                      {ev.actor} <span style={{ color: "var(--ink-muted)" }}>({ev.actor_type})</span>
                    </td>
                    <td className="mono">{ev.created_at.replace("T", " ").slice(0, 19)}</td>
                    <td>
                      <span className="hash-chip mono" title={ev.entry_hash}>
                        {ev.entry_hash.slice(0, 12)}...
                      </span>
                    </td>
                  </tr>
                ))}
                {auditEvents.length === 0 && (
                  <tr>
                    <td colSpan={6} style={{ color: "var(--ink-muted)", padding: "1.2rem" }}>
                      {t.auditEmpty}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </main>
  );
}
