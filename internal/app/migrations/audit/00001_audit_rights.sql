-- The audit log is append-only (A.8.15). The api inserts entries and reads
-- them for admins; the work role adds entries (assistant.answered) and
-- reads the head it chains onto; neither may change nor remove one.
-- Retention removes the oldest entries (ADR 0016): audit-prune, as the
-- login aiyori_audit_retention that init.sql creates, applies a cut the
-- api signed through rho-kit's sealed cuts and keeps the record of what it
-- removed; it reads and deletes entries and may change none. The api only
-- reads that record, to verify the chain from its watermark.

-- +goose Up
GRANT SELECT, INSERT ON audit.audit_log_events TO aiyori_app;
GRANT USAGE ON SEQUENCE audit.audit_log_events_seq_seq TO aiyori_app;

GRANT USAGE ON SCHEMA audit TO aiyori_work;
GRANT SELECT, INSERT ON audit.audit_log_events TO aiyori_work;
GRANT USAGE ON SEQUENCE audit.audit_log_events_seq_seq TO aiyori_work;

GRANT USAGE ON SCHEMA audit TO aiyori_audit_retention;
GRANT SELECT, DELETE ON audit.audit_log_events TO aiyori_audit_retention;
GRANT SELECT, INSERT, UPDATE ON audit.audit_log_retention TO aiyori_audit_retention;
GRANT SELECT ON audit.audit_log_retention TO aiyori_app;
