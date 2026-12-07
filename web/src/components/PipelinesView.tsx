import { useEffect, useId, useState } from "react";
import { CheckCircle2, FileCode2, Plus, Trash2 } from "lucide-react";
import type { PipelineConfig } from "../types";

const STARTER_YAML = `pipeline: custom_claims
version: 1
description: "Extract expense claims and verify totals deterministically"

source:
  type: upload

extractor:
  provider: auto
  model: gemini-2.5-flash
  use_vendor_memory: true

schema:
  vendor_name: { type: string, required: true }
  claim_no: { type: string, required: true }
  claim_date: { type: date, required: true }
  subtotal: { type: number, required: true }
  tax: { type: number, default: 0 }
  total: { type: number, required: true }

validators:
  - name: total_math
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.01
    message: "Subtotal + tax must equal total"

routing:
  min_confidence: 0.90
  on_duplicate: review_queue

sink:
  type: jsonl
  path: ./data/custom_claims.jsonl
  idempotency_key: "{{vendor_name}}:{{claim_no}}"
`;

interface PipelinesViewProps {
  pipelines: PipelineConfig[];
  activePipeline: string;
  onChanged: (selectedName?: string) => Promise<void>;
  onNotify: (msg: string, tone?: "success" | "error") => void;
}

export function PipelinesView({ pipelines, activePipeline, onChanged, onNotify }: PipelinesViewProps) {
  const [selectedName, setSelectedName] = useState<string>(activePipeline);
  const [yamlText, setYamlText] = useState<string>("");
  const [saving, setSaving] = useState<boolean>(false);
  const [yamlErr, setYamlErr] = useState<string>("");
  const editorId = useId();

  useEffect(() => {
    if (selectedName === "__new__") return;
    const found = pipelines.find((p) => p.pipeline === selectedName) ?? pipelines[0];
    if (found) {
      setSelectedName(found.pipeline);
      setYamlText(found.raw_yaml || "");
      setYamlErr("");
    }
  }, [pipelines, selectedName]);

  const handleSave = async () => {
    setSaving(true);
    setYamlErr("");
    try {
      const res = await fetch("/api/v1/pipelines", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ yaml: yamlText }),
      });
      const json = await res.json();
      if (!res.ok) {
        setYamlErr(json.error || res.statusText);
        return;
      }
      const savedName = json.pipeline?.pipeline as string | undefined;
      onNotify(`Pipeline "${savedName}" validated and hot-reloaded cleanly.`);
      await onChanged(savedName);
      if (savedName) setSelectedName(savedName);
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (name: string) => {
    const res = await fetch(`/api/v1/pipelines/${encodeURIComponent(name)}`, { method: "DELETE" });
    if (res.ok) {
      onNotify(`Deleted pipeline "${name}".`);
      await onChanged();
    } else {
      const j = await res.json();
      onNotify(`Delete failed: ${j.error || res.statusText}`, "error");
    }
  };

  return (
    <main id="main-workspace" tabIndex={-1} className="split-workspace">
      <section className="queue-column" aria-label="Registered pipelines">
        <div className="queue-controls">
          <div className="queue-controls-title">
            <span>Pipelines ({pipelines.length})</span>
            <button
              type="button"
              className="btn btn-sm btn-neon"
              onClick={() => {
                setSelectedName("__new__");
                setYamlText(STARTER_YAML);
                setYamlErr("");
              }}
            >
              <Plus size={13} aria-hidden="true" />
              New YAML
            </button>
          </div>
        </div>

        <ul className="queue-list" role="list">
          {pipelines.map((p) => (
            <li key={p.pipeline}>
              <button
                type="button"
                className={`queue-card tone-approved ${selectedName === p.pipeline ? "selected" : ""}`}
                onClick={() => {
                  setSelectedName(p.pipeline);
                  setYamlText(p.raw_yaml || "");
                  setYamlErr("");
                }}
              >
                <span className="queue-card-title">{p.pipeline}</span>
                <span className="meta-row">
                  <span>source: {p.source?.type ?? "upload"}</span>
                  <span className="badge badge-neutral mono">sink: {p.sink?.type ?? "jsonl"}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      </section>

      <section className="panel-card" aria-label="YAML pipeline editor">
        <div className="panel-heading">
          <h2>
            <FileCode2 size={17} aria-hidden="true" />
            Declarative YAML Pipeline Studio
          </h2>
          <div className="toolbar-group">
            {selectedName !== "__new__" && pipelines.length > 1 && (
              <button
                type="button"
                className="btn btn-sm btn-danger-outline"
                onClick={() => void handleDelete(selectedName)}
              >
                <Trash2 size={13} aria-hidden="true" />
                Delete
              </button>
            )}
            <button
              type="button"
              className="btn btn-sm btn-neon"
              disabled={saving}
              onClick={() => void handleSave()}
            >
              <CheckCircle2 size={14} aria-hidden="true" />
              Validate &amp; Hot-Reload
            </button>
          </div>
        </div>

        {yamlErr && (
          <div role="alert" className="validation-banner" style={{ marginBottom: "0.75rem" }}>
            <strong>YAML Validation Error:</strong> {yamlErr}
          </div>
        )}

        <div className="field-card">
          <label htmlFor={editorId}>Pipeline YAML Definition (persisted to SQLite and hot-reloaded live)</label>
          <textarea
            id={editorId}
            className="mono"
            rows={26}
            spellCheck={false}
            style={{
              width: "100%",
              fontFamily: "var(--font-mono)",
              fontSize: "0.82rem",
              lineHeight: 1.5,
              background: "var(--surface-ink)",
              color: "#e6f5ea",
              borderRadius: "var(--radius-md)",
              padding: "1rem",
              border: "1.5px solid var(--border-strong)",
            }}
            value={yamlText}
            onChange={(e) => setYamlText(e.target.value)}
          />
        </div>
      </section>
    </main>
  );
}
