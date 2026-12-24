-- A channel has each built-in workflow once, whatever its name, also when
-- two people switch it on at once. The index is built without blocking the
-- release still serving, so the file runs without a transaction.

-- squawk-disable-assume-in-transaction
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS workflows.workflows_channel_builtin;
CREATE UNIQUE INDEX CONCURRENTLY workflows_channel_builtin ON workflows.workflows (channel_id, builtin)
    WHERE builtin <> '' AND deleted_at IS NULL;
RESET lock_timeout;
