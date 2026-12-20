-- contract: v0.5.0 the unique (channel_id, name) of every workflow becomes the partial unique indexes workflows_channel_name and workflows_person_name of the rows not deleted; v0.5.0-rc.1 refuses a taken name by the error code alone (no ON CONFLICT names the constraint), so it writes on this schema. A rollback to v0.5.0-rc.1 then: (1) lists a workflow deleted while a legal hold keeps its runs as a disabled one in its channel and in the admins' overview, counts it against its channel's (or the workspace's) workflows, and lets an owner or admin enable it, run it again or delete it with its held runs; this release ignores it again (deleted_at) and purges it once no hold keeps its runs; (2) shows the admins every person's own workflow in the overview (as a workflow of channel 00000000-0000-0000-0000-000000000001, which does not exist), where an admin may change or delete it, but never runs one (it has no owner_id) and never counts one against a channel or the workspace; (3) empties, by its retention, the data of a person's own run that a hold on a channel it acted in keeps (it reads neither runs.person_id nor the run's places), and its deletes and erasures do not ask workflows.run_held
-- 00020 added the checks of a person's workflows NOT VALID, so its lock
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
