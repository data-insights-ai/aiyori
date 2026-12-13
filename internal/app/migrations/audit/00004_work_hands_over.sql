-- contract: v0.3.0 the work role no longer writes or reads the audit log: it hands its entries to the api through an outbox, and only the api, which holds the chain key, seals them (ADR 0011). v0.2.1's work role appends its own entries and fails each job that records one on this schema, so the upgrade stops the api and the work role first (deploy/upgrade.env); a rollback to v0.2.1 restores the backup taken before the deploy
-- A taken-over work role held the chain key and could append an entry
-- under any actor. Without the key and these rights it can neither seal
-- nor insert one. The entries it wrote before end at the sequence kept in
-- work_wrote_until, which only this migration writes: audit-verify
-- accepts an entry of aiyori_work only up to it, so one that appears
-- later (its rights given back) shows.

-- +goose Up
SET LOCAL lock_timeout = '5s';
REVOKE ALL ON audit.audit_log_events FROM aiyori_work;
REVOKE ALL ON SEQUENCE audit.audit_log_events_seq_seq FROM aiyori_work;
REVOKE ALL ON SCHEMA audit FROM aiyori_work;

CREATE TABLE audit.work_wrote_until (seq bigint NOT NULL);
INSERT INTO audit.work_wrote_until
    SELECT coalesce(max(seq), 0) FROM audit.audit_log_events WHERE written_by = 'aiyori_work';
GRANT SELECT ON audit.work_wrote_until TO aiyori_app;
