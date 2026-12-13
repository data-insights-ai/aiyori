-- contract: v0.3.0 is the first release that writes a kept answer without a message (NULL message_id). On a rollback v0.2.x scans message_id only of rows with a channel_id (Kept.Expired), which always name a message, so it reads no NULL.
-- A POST takes an Idempotency-Key wherever its kept answer is safe to
-- keep (ADR 0033), not only one that posts a message. Beside each key the
-- api records who asked from the moment its lock is taken, so that
-- erasing the person deletes it at once; a key about no message records
-- none.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE idempotency.kept_messages ALTER COLUMN message_id DROP NOT NULL;
