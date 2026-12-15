-- The files stored without a malware scan (before scanning was on, while
-- it was off, by an import or by the release before after a rollback),
-- newest first, which the api checks after the new uploads
-- (files.Service.DrainScans). Built without blocking the release still
-- serving, so the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index behind, so
-- the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS chat.attachments_unscanned;
CREATE INDEX CONCURRENTLY attachments_unscanned ON chat.attachments (created_at DESC, id)
    WHERE state = 'ready' AND (scan IS NULL OR scan = 'unavailable') AND deleted_at IS NULL;
RESET lock_timeout;
