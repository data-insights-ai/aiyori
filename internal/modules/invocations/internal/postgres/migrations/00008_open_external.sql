-- The open calls of external agents without membership, which close when
-- the agent's runtime becomes none (CloseOpenExternal) or their handle
-- ended or expired (CloseLapsed). The index is built without blocking the
-- release still serving, so the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS invocations.invocations_open_external;
CREATE INDEX CONCURRENTLY invocations_open_external ON invocations.invocations (agent_id)
    WHERE closed_at IS NULL AND runtime = 'external' AND NOT member;
RESET lock_timeout;
