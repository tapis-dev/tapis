import { ArrowRight, Brain, Trash2 } from "lucide-react";
import type { CorrectionRecord } from "../types";
import type { UIStrings } from "../i18n";
import { formatDiffValue, humanizeField } from "../lib/workbenchUtils";

interface CorrectionsViewProps {
  corrections: CorrectionRecord[];
  deleting: boolean;
  t: UIStrings["memory"];
  onRequestDelete: (c: CorrectionRecord) => void;
}

export function CorrectionsView({ corrections, deleting, t, onRequestDelete }: CorrectionsViewProps) {
  const fmt = (v: unknown) =>
    v === undefined || v === null || v === "" ? t.emptyVal : formatDiffValue(v);

  return (
    <main key="memory" id="main-workspace" tabIndex={-1} className="page-main view-enter">
      <div className="panel-card">
        <div className="panel-heading">
          <h2>
            <Brain size={17} aria-hidden="true" />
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
                  <span className="hash-chip">{c.vendor_key}</span>
                  <button
                    type="button"
                    className="btn btn-sm btn-danger-outline"
                    disabled={deleting}
                    onClick={() => onRequestDelete(c)}
                  >
                    <Trash2 size={13} aria-hidden="true" />
                    {t.deleteBtn}
                  </button>
                </div>
                {c.diff_fields.map((f) => (
                  <div className="diff-chip" key={f}>
                    <strong>{humanizeField(f)}:</strong>
                    <span className="diff-old">{fmt(c.before_data?.[f])}</span>
                    <ArrowRight size={12} aria-hidden="true" />
                    <span className="diff-new">{fmt(c.after_data?.[f])}</span>
                  </div>
                ))}
                {c.note && (
                  <p style={{ margin: 0, fontSize: "0.82rem", color: "var(--ink-secondary)" }}>
                    {t.notePrefix} {c.note}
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
