-- Migration 002: Runtime BYOK provider settings, monthly spend guardrails, and Eval runs.

CREATE TABLE IF NOT EXISTS settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS eval_runs (
    id                TEXT PRIMARY KEY,
    pipeline_name     TEXT NOT NULL REFERENCES pipelines(name) ON DELETE CASCADE,
    provider          TEXT NOT NULL,
    model             TEXT NOT NULL,
    sample_count      INTEGER NOT NULL DEFAULT 0,
    field_accuracy    REAL NOT NULL DEFAULT 0,
    validator_pass    REAL NOT NULL DEFAULT 0,
    total_cost_usd    REAL NOT NULL DEFAULT 0,
    avg_latency_ms    INTEGER NOT NULL DEFAULT 0,
    results_json      TEXT NOT NULL DEFAULT '[]',
    created_at        TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_eval_runs_pipeline
    ON eval_runs(pipeline_name, created_at DESC);
