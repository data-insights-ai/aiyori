-- contract: v0.5.0 the unique (channel_id, name) of every workflow becomes the partial unique index workflows_channel_name of the rows without a person that are not deleted, which are all the rows v0.5.0-rc.1 reads and writes; it refuses a taken name by the error code alone (no ON CONFLICT names it), so it runs on this schema. After a rollback it lists a workflow deleted under a legal hold as a disabled one, until the hold ends and a later release purges it
-- 00019 added the checks of a person's workflows NOT VALID, so its lock
-- was short; validating them reads the rows without stopping a writer.
-- The unique names, per channel (the workspace's in channel zero) and
-- per person, of the workflows not deleted, are built without blocking
-- the release still serving, so the file runs without a transaction;
-- the old unique constraint goes once they stand.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
ALTER TABLE workflows.workflows VALIDATE CONSTRAINT workflows_scope_check;
ALTER TABLE workflows.workflows VALIDATE CONSTRAINT workflows_workspace_label;
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS workflows.workflows_channel_name;
CREATE UNIQUE INDEX CONCURRENTLY workflows_channel_name ON workflows.workflows (channel_id, name)
    WHERE person_id IS NULL AND deleted_at IS NULL;
DROP INDEX CONCURRENTLY IF EXISTS workflows.workflows_person_name;
CREATE UNIQUE INDEX CONCURRENTLY workflows_person_name ON workflows.workflows (person_id, name)
    WHERE person_id IS NOT NULL AND deleted_at IS NULL;
ALTER TABLE workflows.workflows DROP CONSTRAINT IF EXISTS workflows_channel_id_name_key;
RESET lock_timeout;
