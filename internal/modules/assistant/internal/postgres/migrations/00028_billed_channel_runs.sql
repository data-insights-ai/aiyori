-- The runs of a channel's hour count its workflows' assistant steps by
-- the channel that pays them (00026). The index is built without
-- blocking the release still serving, so the file runs without a
-- transaction.

-- squawk-disable-assume-in-transaction
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS assistant.runs_billed_channel;
CREATE INDEX CONCURRENTLY runs_billed_channel ON assistant.runs (billed_channel_id, started_at) WHERE billed_channel_id IS NOT NULL;
