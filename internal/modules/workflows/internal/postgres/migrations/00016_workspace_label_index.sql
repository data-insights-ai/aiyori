-- The workspace workflows of a label, for each event in a labeled
-- channel (docs/adr/0037-workflows.md, "A label as a place"). The index is
-- built without blocking the release still serving, so the file runs
-- without a transaction.

-- squawk-disable-assume-in-transaction
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS workflows.workflows_label;
CREATE INDEX CONCURRENTLY workflows_label ON workflows.workflows (label_id) WHERE label_id IS NOT NULL;
RESET lock_timeout;
