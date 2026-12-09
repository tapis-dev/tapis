-- 005_engine_scale_and_ledger.sql: O(log N) cross-document 3-way lookup index and unified non-document VLM usage ledger.

CREATE TABLE IF NOT EXISTS document_lookup_index (
    document_id   TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    pipeline_name TEXT NOT NULL,
    field_name    TEXT NOT NULL,
    norm_value    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    PRIMARY KEY (document_id, field_name)
);

CREATE INDEX IF NOT EXISTS idx_doc_lookup_key
    ON document_lookup_index(pipeline_name, field_name, norm_value, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_doc_lookup_doc_id
    ON document_lookup_index(document_id);

CREATE TABLE IF NOT EXISTS usage_ledger (
    id             TEXT PRIMARY KEY,
    source         TEXT NOT NULL,
    pipeline_name  TEXT NOT NULL DEFAULT '',
    model          TEXT NOT NULL DEFAULT '',
    token_cost_usd REAL NOT NULL DEFAULT 0,
    created_at     TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_usage_ledger_created_at
    ON usage_ledger(created_at);
