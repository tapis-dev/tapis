-- Tamper-evident SHA-256 hash-chained audit ledger for enterprise compliance (SOC 2 / ISO 27001 / MAS / BNM / PDPA / GDPR).

CREATE TABLE IF NOT EXISTS audit_events (
    seq           INTEGER PRIMARY KEY AUTOINCREMENT,
    id            TEXT NOT NULL UNIQUE,
    pipeline_name TEXT NOT NULL DEFAULT '',
    document_id   TEXT NOT NULL DEFAULT '',
    action        TEXT NOT NULL,
    actor         TEXT NOT NULL DEFAULT 'system',
    actor_type    TEXT NOT NULL DEFAULT 'system',
    details_json  TEXT NOT NULL DEFAULT '{}',
    prev_hash     TEXT NOT NULL,
    entry_hash    TEXT NOT NULL,
    created_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_events_doc
    ON audit_events(document_id, seq ASC);

CREATE INDEX IF NOT EXISTS idx_audit_events_pipe
    ON audit_events(pipeline_name, seq DESC);
