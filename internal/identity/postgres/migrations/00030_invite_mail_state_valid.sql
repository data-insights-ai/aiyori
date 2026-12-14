-- The check of 00029 holds for every invitation: earlier ones have no
-- mail_state.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.invites VALIDATE CONSTRAINT invites_mail_state_check;
