ALTER TABLE audit_records ADD COLUMN correlation_id TEXT DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_audit_correlation ON audit_records(correlation_id);
