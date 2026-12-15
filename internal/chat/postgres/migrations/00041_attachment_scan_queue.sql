-- The scan queue: the files waiting for the malware scanner, by when they
-- are due. It holds only those few, built without blocking the release
-- still serving, so the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index behind, so
-- the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS chat.attachments_scan_due;
CREATE INDEX CONCURRENTLY attachments_scan_due ON chat.attachments (scan_due_at)
    WHERE scan = 'pending' AND deleted_at IS NULL;
RESET lock_timeout;
