-- mail_next_at is when an invitation's mail is due: after a failed send
-- the next attempt, while one is under way the end of its lease, so each
-- invitation keeps its own schedule and a worker that died mid-send
-- leaves it to the next after the lease. NULL is due now. A release
-- before reads it not; its invitations never have one.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.invites ADD COLUMN mail_next_at timestamptz;
