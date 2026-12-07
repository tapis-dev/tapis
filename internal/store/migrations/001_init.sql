-- Tapis Core Schema (5 tables)
-- Designed for single-binary SQLite (WAL mode) with a clean path to PostgreSQL.

CREATE TABLE IF NOT EXISTS pipelines (
    name         TEXT PRIMARY KEY,
    version      INTEGER NOT NULL DEFAULT 1,
    description  TEXT NOT NULL DEFAULT '',
    config_yaml  TEXT NOT NULL,
    enabled      INTEGER NOT NULL DEFAULT 1,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS documents (
    id              TEXT PRIMARY KEY,
    pipeline_name   TEXT NOT NULL REFERENCES pipelines(name) ON DELETE CASCADE,
    sha256          TEXT NOT NULL,
    filename        TEXT NOT NULL,
    content_type    TEXT NOT NULL,
    blob_path       TEXT NOT NULL,
    source_meta     TEXT NOT NULL DEFAULT '{}',
    status          TEXT NOT NULL,
    vendor_key      TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT NOT NULL DEFAULT '',
    final_json      TEXT NOT NULL DEFAULT '{}',
    reject_reason   TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_documents_pipeline_sha256
    ON documents(pipeline_name, sha256);

CREATE INDEX IF NOT EXISTS idx_documents_status
    ON documents(pipeline_name, status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_documents_idempotency
    ON documents(pipeline_name, idempotency_key);

CREATE TABLE IF NOT EXISTS extractions (
    id                TEXT PRIMARY KEY,
    document_id       TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    attempt           INTEGER NOT NULL DEFAULT 1,
    model             TEXT NOT NULL,
    extracted_json    TEXT NOT NULL,
    confidence_json   TEXT NOT NULL DEFAULT '{}',
    bbox_json         TEXT NOT NULL DEFAULT '{}',
    validation_errors TEXT NOT NULL DEFAULT '[]',
    min_confidence    REAL NOT NULL DEFAULT 0,
    token_cost_usd    REAL NOT NULL DEFAULT 0,
    latency_ms        INTEGER NOT NULL DEFAULT 0,
    created_at        TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_extractions_doc
    ON extractions(document_id, attempt DESC);

CREATE TABLE IF NOT EXISTS corrections (
    id            TEXT PRIMARY KEY,
    pipeline_name TEXT NOT NULL REFERENCES pipelines(name) ON DELETE CASCADE,
    vendor_key    TEXT NOT NULL,
    document_id   TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    before_json   TEXT NOT NULL,
    after_json    TEXT NOT NULL,
    diff_fields   TEXT NOT NULL DEFAULT '[]',
    note          TEXT NOT NULL DEFAULT '',
    reviewer      TEXT NOT NULL DEFAULT 'human',
    created_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_corrections_vendor
    ON corrections(pipeline_name, vendor_key, created_at DESC);

CREATE TABLE IF NOT EXISTS deliveries (
    id              TEXT PRIMARY KEY,
    document_id     TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    idempotency_key TEXT NOT NULL,
    sink_type       TEXT NOT NULL,
    status          TEXT NOT NULL,
    attempts        INTEGER NOT NULL DEFAULT 1,
    status_code     INTEGER NOT NULL DEFAULT 0,
    detail          TEXT NOT NULL DEFAULT '',
    last_error      TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_deliveries_idem_sink
    ON deliveries(idempotency_key, sink_type);
