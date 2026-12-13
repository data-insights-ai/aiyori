-- The work role hands its audit entries to the api through an outbox of
-- their own (ADR 0011): it inserts them in the transaction of their
-- change, and the api's audit relay claims, marks and cleans them up.
-- inbox_entries stays unused.

-- +goose Up
GRANT SELECT, INSERT, UPDATE, DELETE ON audit_handover.outbox_entries TO aiyori_app;
GRANT USAGE ON SCHEMA audit_handover TO aiyori_work;
GRANT INSERT ON audit_handover.outbox_entries TO aiyori_work;
