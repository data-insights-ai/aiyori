-- contract: v0.4.3 the DROP INDEX removes only invites_mail_sending, which this file builds right after: a build that failed leaves it invalid, and no release before v0.4.3 knows it
-- The invitations whose mail is still to go, oldest first, for the lease
-- (LeaseInviteMail) and the sweeps that fail them, which run every minute:
-- few rows, so the index stays small while the table grows. Built
-- concurrently, without blocking the release still serving, so the file
-- runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that a
-- CREATE ... IF NOT EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS identity.invites_mail_sending;
CREATE INDEX CONCURRENTLY invites_mail_sending ON identity.invites (created_at) WHERE mail_state = 'sending';
RESET lock_timeout;
