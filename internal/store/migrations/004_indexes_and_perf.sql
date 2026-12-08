CREATE INDEX IF NOT EXISTS idx_extractions_created_at ON extractions(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_eval_runs_created_at ON eval_runs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_deliveries_document_id ON deliveries(document_id);
CREATE INDEX IF NOT EXISTS idx_deliveries_updated_at ON deliveries(updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_documents_pipeline_status ON documents(pipeline_name, status, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_action ON audit_events(action, created_at DESC);
