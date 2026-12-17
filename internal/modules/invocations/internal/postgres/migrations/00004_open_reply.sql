-- Closing an answer closes its open invocation by its reply
-- (CloseInvocationOfReply). The index is built without blocking the
-- release still serving, so the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS invocations.invocations_open_reply;
CREATE INDEX CONCURRENTLY invocations_open_reply ON invocations.invocations (reply_id) WHERE closed_at IS NULL;
RESET lock_timeout;
