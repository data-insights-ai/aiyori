-- contract: v0.2.0 the DELETEs remove only kept answers recorded without their channel, which only test hosts hold: no release before v0.2.0 has the idempotency schema, and a retry of such an answer runs again, as after its day.
-- Beside a kept answer the api records the channel of the message it is
-- about, so that retention removing a channel's messages checks only that
-- channel's kept answers (internal/app/idempotency, Kept.Expired).
-- The index is built without blocking the release still serving, so the
-- file runs without a transaction.

-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
ALTER TABLE idempotency.kept_messages ADD COLUMN IF NOT EXISTS channel_id uuid;
-- A kept answer recorded without its channel would escape Kept.Expired, so
-- it goes now: a retry of it runs again, as after a day.
DELETE FROM idempotency.idempotency_keys WHERE key IN (SELECT key FROM idempotency.kept_messages WHERE channel_id IS NULL);
DELETE FROM idempotency.kept_messages WHERE channel_id IS NULL;
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS idempotency.kept_messages_by_channel;
CREATE INDEX CONCURRENTLY kept_messages_by_channel ON idempotency.kept_messages (channel_id);
RESET lock_timeout;
