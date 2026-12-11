import { ArrowRight, Brain, Trash2 } from "lucide-react";
import type { CorrectionRecord } from "../types";
import type { UIStrings } from "../i18n";
import { formatDiffValue, humanizeField } from "../lib/workbenchUtils";

interface CorrectionsViewProps {
  corrections: CorrectionRecord[];
  deleting: boolean;
  canOperate?: boolean;
  t: UIStrings["memory"];
  onRequestDelete: (c: CorrectionRecord) => void;
}

export function CorrectionsView({ corrections, deleting, canOperate = true, t, onRequestDelete }: CorrectionsViewProps) {
  const fmt = (v: unknown) =>
    v === undefined || v === null || v === "" ? t.emptyVal : formatDiffValue(v);

  return (
    <main key="memory" id="main-workspace" tabIndex={-1} className="page-main view-enter">
      <div className="panel-card">
        <div className="panel-heading">
          <h2>
            <Brain size={16} aria-hidden="true" />
            {t.title} ({corrections.length})
          </h2>
          <span className="badge badge-ink">{t.badge}</span>
        </div>
        {corrections.length === 0 ? (
          <p style={{ color: "var(--ink-muted)", margin: 0 }}>{t.empty}</p>
        ) : (
          <div className="surface-grid">
            {corrections.map((c) => (
              <article className="memory-card" key={c.id}>
                <div className="field-head">
                  <span className="hash-chip"><bdi dir="auto">{c.vendor_key}</bdi></span>
                  <button
                    type="button"
                    className="btn btn-sm btn-danger-outline"
                    disabled={!canOperate || deleting}
                    onClick={() => onRequestDelete(c)}
                  >
                    <Trash2 size={14} aria-hidden="true" />
                    {t.deleteBtn}
                  </button>
                </div>
                {c.diff_fields.map((f) => (
                  <div className="diff-chip" key={f}>
                    <strong>{humanizeField(f)}:</strong>
                    <span className="diff-old"><bdi dir="auto">{fmt(c.before_data?.[f])}</bdi></span>
                    <ArrowRight size={12} aria-hidden="true" />
                    <span className="diff-new"><bdi dir="auto">{fmt(c.after_data?.[f])}</bdi></span>
                  </div>
                ))}
                {c.note && (
                  <p dir="auto" style={{ margin: 0, fontSize: "0.82rem", color: "var(--ink-secondary)" }}>
                    {t.notePrefix} <bdi dir="auto">{c.note}</bdi>
                  </p>
                )}
                <span className="conf-pill">
                  {c.document_id} | {t.byPrefix} {c.reviewer}
                </span>
              </article>
            ))}
          </div>
        )}
      </div>
    </main>
  );
}
