import type { ReactNode } from "react";
import { Search, ShieldAlert } from "lucide-react";
import type { DocumentRecord } from "../types";
import type { UIStrings } from "../i18n";

interface DocumentQueuePanelProps {
  visibleDocs: DocumentRecord[];
  selectedId: string | null;
  freshDocIds: Record<string, boolean>;
  queueSort: "newest" | "name";
  queueQuery: string;
  statusFilter: string;
  t: UIStrings["queue"];
  a11y: UIStrings["a11y"];
  statusLabels: UIStrings["statuses"];
  queueTone: (status: string) => string;
  renderStatusBadge: (status: string, labels: UIStrings["statuses"]) => ReactNode;
  onToggleSort: () => void;
  onQueryChange: (val: string) => void;
  onFilterChange: (filter: string) => void;
  onSelectDoc: (id: string) => void;
}

export function DocumentQueuePanel({
  visibleDocs,
  selectedId,
  freshDocIds,
  queueSort,
  queueQuery,
  statusFilter,
  t,
  a11y,
  statusLabels,
  queueTone,
  renderStatusBadge,
  onToggleSort,
  onQueryChange,
  onFilterChange,
  onSelectDoc,
}: DocumentQueuePanelProps) {
  return (
    <section className="queue-column" aria-label={a11y.documentQueue}>
      <div className="queue-controls">
        <div className="queue-controls-title">
          <h2 className="queue-heading-inline">
            <span>{t.title}</span>
            <span className="badge badge-neutral mono">{visibleDocs.length}</span>
          </h2>
          <button type="button" className="btn btn-sm" title={a11y.toggleSort} onClick={onToggleSort}>
            {queueSort === "newest" ? t.sortNewest : t.sortFilename}
          </button>
        </div>
        <div className="queue-search-row">
          <div className="queue-search-wrap">
            <Search size={13} className="queue-search-icon" aria-hidden="true" />
            <input
              type="search"
              dir="auto"
              className="queue-search-input"
              aria-label={a11y.searchDocuments}
              placeholder={t.searchPlaceholder}
              value={queueQuery}
              onChange={(e) => onQueryChange(e.target.value)}
            />
          </div>
        </div>
        <div className="segmented-bar" role="group" aria-label={a11y.filterStatus}>
          {[
            { key: "NEEDS_REVIEW", label: t.review },
            { key: "DELIVERED", label: t.synced },
            { key: "DELIVERY_FAILED", label: t.failed },
            { key: "REJECTED", label: t.rejected },
            { key: "", label: t.all },
          ].map((tab) => (
            <button
              key={tab.key || "all"}
              type="button"
              className={`seg-btn ${statusFilter === tab.key ? "active" : ""}`}
              aria-pressed={statusFilter === tab.key}
              onClick={() => onFilterChange(tab.key)}
            >
              {tab.label}
            </button>
          ))}
        </div>
      </div>

      <ul className="queue-list" role="list">
        {visibleDocs.map((doc) => {
          const secFlags = doc.final_data?._security_flags;
          const isQuarantined = Array.isArray(secFlags) && secFlags.length > 0;
          return (
          <li key={doc.id}>
            <button
              type="button"
              aria-current={selectedId === doc.id ? "true" : undefined}
              className={`queue-card ${queueTone(doc.status)} ${
                selectedId === doc.id ? "selected" : ""
              } ${freshDocIds[doc.id] ? "sse-fresh" : ""}`}
              onClick={() => onSelectDoc(doc.id)}
            >
              <span className="queue-card-title" dir="auto">{doc.filename}</span>
              <span className="meta-row">
                <span dir="auto">{doc.vendor_key || t.unclassified}</span>
                <span style={{ display: "inline-flex", alignItems: "center", gap: "0.3rem" }}>
                  {isQuarantined && (
                    <span className="badge badge-danger" title={t.quarantinedBadge}>
                      <ShieldAlert size={11} aria-hidden="true" />
                      {t.quarantinedBadge}
                    </span>
                  )}
                  {renderStatusBadge(doc.status, statusLabels)}
                </span>
              </span>
            </button>
          </li>
          );
        })}
        {visibleDocs.length === 0 && (
          <li className="panel-card" style={{ padding: "1rem", fontSize: "0.84rem", color: "var(--ink-muted)" }}>
            {queueQuery.trim() ? (
              <div style={{ display: "flex", flexDirection: "column", gap: "0.55rem", alignItems: "flex-start" }}>
                <span>{a11y.noSearchMatch}</span>
                <button type="button" className="btn btn-sm" onClick={() => onQueryChange("")}>
                  {a11y.clearSearchBtn}
                </button>
              </div>
            ) : (
              t.empty
            )}
          </li>
        )}
      </ul>
    </section>
  );
}
