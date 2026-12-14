-- The link of a mailed invitation goes by a job since v0.4.3, not in the
-- request that issued it: mail_state is where its mail stands (sending,
-- sent, failed after mail_attempts) for the admins who list the pending
-- invitations. NULL is an invitation of an earlier release, whose mail
-- went in the request or never (mailed false). A release before reads
-- neither column; an invitation still sending at a rollback to it stays
-- unsent, and its admin invites the address again.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.invites ADD COLUMN mail_state text;
ALTER TABLE identity.invites ADD COLUMN mail_attempts integer NOT NULL DEFAULT 0;
ALTER TABLE identity.invites ADD CONSTRAINT invites_mail_state_check
    CHECK (mail_state IN ('sending', 'sent', 'failed')) NOT VALID;
