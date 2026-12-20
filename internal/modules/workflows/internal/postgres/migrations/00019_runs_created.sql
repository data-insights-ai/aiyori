-- The workflows that started the most runs in the last hour
-- (getWorkflowRunUse, the Limits page): runs_created finds the runs of an
-- hour without reading every run. The index is built without blocking the
-- release still serving, so the file runs without a transaction.

-- squawk-disable-assume-in-transaction
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS workflows.runs_created;
CREATE INDEX CONCURRENTLY runs_created ON workflows.runs (created_at);
RESET lock_timeout;
