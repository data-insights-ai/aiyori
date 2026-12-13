-- contract: v0.3.0 the DROP INDEX removes only integrations_account_webhook, which this migration builds right after: an earlier run that was interrupted leaves it invalid, and no release before v0.3.0 knows it. The release before stops first, so it never runs on an account webhook, and a rollback restores the backup taken before the deploy (deploy/OPERATIONS.md).
-- The checks 00006 widened hold for every row, and a service account has
-- one webhook at most. The index is built concurrently, as every index
-- of a table that may be large, so the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
ALTER TABLE integrations.integrations VALIDATE CONSTRAINT integrations_kind_check;
ALTER TABLE integrations.integrations VALIDATE CONSTRAINT integrations_check;
-- A build that failed (lock_timeout) leaves an invalid index behind, so
-- the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS integrations.integrations_account_webhook;
CREATE UNIQUE INDEX CONCURRENTLY integrations_account_webhook ON integrations.integrations (account_id) WHERE kind = 'account';
RESET lock_timeout;
