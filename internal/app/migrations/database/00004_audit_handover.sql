-- The outbox in which the work role hands its audit entries to the api
-- (ADR 0011) lives in a schema of its own: rho-kit's outbox migrations
-- create its tables in it (migrations.Sets), and its grants follow in
-- internal/app/migrations/audit.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE SCHEMA audit_handover;
GRANT USAGE ON SCHEMA audit_handover TO aiyori_app;
