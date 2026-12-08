import type { ReactNode } from "react";
import { Database, Download, RefreshCw } from "lucide-react";
import type { DeliveryRecord } from "../types";
import type { UIStrings } from "../i18n";

interface DeliveriesViewProps {
  deliveries: DeliveryRecord[];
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
  busy,
  t,
  statusLabels,
  renderStatusBadge,
  onExportDownload,
  onSelectDocument,
  onRetryDelivery,
}: DeliveriesViewProps) {
  return (
    <main key="deliveries" id="main-workspace" tabIndex={-1} className="page-main view-enter">
      <div className="panel-card">
        <div className="panel-heading">
          <h2>
            <Database size={17} aria-hidden="true" />
            {t.title} ({deliveries.length})
          </h2>
          <div className="toolbar-group">
            <button type="button" className="btn btn-sm" onClick={() => onExportDownload("jsonl")}>
              <Download size={13} aria-hidden="true" />
              {t.exportJsonl}
            </button>
            <button type="button" className="btn btn-sm btn-neon" onClick={() => onExportDownload("csv_flat")}>
              <Download size={13} aria-hidden="true" />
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
                  <td dir="auto">
                    {d.last_error || d.detail || (d.status_code > 0 ? `HTTP ${d.status_code}` : "-")}
                  </td>
                  <td>
                    <button
                      type="button"
                      className="btn btn-sm"
                      disabled={busy}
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
    </main>
  );
}
