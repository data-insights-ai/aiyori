-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- The invitations whose mail is still to go, oldest first, for the lease
-- (LeaseInviteMail) and the sweeps that fail them, which run every minute:
-- few rows, so the index stays small while the table grows. Built without
-- blocking the release still serving.

-- +goose Up
SET lock_timeout = '5s';
CREATE INDEX CONCURRENTLY IF NOT EXISTS invites_mail_sending ON identity.invites (created_at) WHERE mail_state = 'sending';
RESET lock_timeout;
