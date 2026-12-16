-- The retention of run data (docs/adr/0037-workflows.md, "Retention"):
-- the compliance sweep empties the data of runs that ended before their
-- channel's retention, oldest first; runs_expiring finds those not
-- emptied yet. States, times and steps stay. The index is built without
-- blocking the release still serving, so the file runs without a
-- transaction.

-- squawk-disable-assume-in-transaction
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS workflows.runs_expiring;
CREATE INDEX CONCURRENTLY runs_expiring ON workflows.runs (ended_at) WHERE ended_at IS NOT NULL AND data <> '{}'::jsonb;
RESET lock_timeout;
