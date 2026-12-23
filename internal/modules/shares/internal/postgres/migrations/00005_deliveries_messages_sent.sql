-- The messages the other side of a share has (ShareMessageSent, asked for
-- each change of a message from before the share), built without blocking
-- the release still serving, so the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index behind, so
-- the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS shares.deliveries_messages_sent;
CREATE INDEX CONCURRENTLY deliveries_messages_sent ON shares.deliveries (share_id, subject_id)
    WHERE kind = 'message' AND status = 'delivered';
RESET lock_timeout;
