-- A workflow run's history shows what its assistant steps cost
-- (getWorkflowRun): the runs of a workflow run are summed by its id. The
-- index is built without blocking the release still serving, so the file
-- runs without a transaction.

-- squawk-disable-assume-in-transaction
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS assistant.runs_workflow_run;
CREATE INDEX CONCURRENTLY runs_workflow_run ON assistant.runs (workflow_run_id) WHERE workflow_run_id IS NOT NULL;
