-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- The scan queue: the files waiting for the malware scanner, by when they
-- are due. It holds only those few, built without blocking the release
-- still serving, so the file runs without a transaction.

-- +goose Up
SET lock_timeout = '5s';
CREATE INDEX CONCURRENTLY IF NOT EXISTS attachments_scan_due ON chat.attachments (scan_due_at)
    WHERE scan = 'pending' AND deleted_at IS NULL;
RESET lock_timeout;
