-- Retention (ADR 0016) is bounded by audit-prune's code alone, and its
-- login holds the key that seals the record of what it removed. So
-- audit-prune keeps every cut it applies here, in the transaction that
-- applies it: the cut audit-cut signed with a key audit-prune lacks.
-- audit-verify (the api) checks that the record's watermark is a kept
-- cut's and that the cut kept the minimum retention; a removal no cut
-- signed shows. audit-prune may only add a cut, the api only read them.
--
-- A record from before cuts were kept names none. Its watermark is
-- copied to audit_log_uncut here, which no login but the migration's
-- writes, and audit-verify passes a record without a cut only while it
-- still names that watermark: a later removal moves the watermark, and
-- the chain then starts after it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE audit.audit_log_cuts (
    applied_at timestamptz NOT NULL DEFAULT now(),
    cut        text        NOT NULL
);
CREATE INDEX audit_log_cuts_applied_at ON audit.audit_log_cuts (applied_at DESC);

CREATE TABLE audit.audit_log_uncut (watermark bytea PRIMARY KEY);
INSERT INTO audit.audit_log_uncut (watermark)
SELECT watermark FROM audit.audit_log_retention WHERE watermark IS NOT NULL AND length(watermark) > 0;

GRANT INSERT ON audit.audit_log_cuts TO aiyori_audit_retention;
GRANT SELECT ON audit.audit_log_cuts, audit.audit_log_uncut TO aiyori_app;
