-- The workspace's poll settings (docs/adr/0038-channel-document-and-polls.md),
-- which chat enforces: poll_options, the most options a poll offers (2
-- to 20, the form's catalog), and poll_creation, who posts polls where
-- they post. Their defaults are what a workspace without them had: 20
-- options, everyone. The release before reads neither.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.workspace ADD COLUMN poll_options integer NOT NULL DEFAULT 20;
ALTER TABLE identity.workspace ADD CONSTRAINT workspace_poll_options_check
    CHECK (poll_options BETWEEN 2 AND 20) NOT VALID;
ALTER TABLE identity.workspace ADD COLUMN poll_creation text NOT NULL DEFAULT 'everyone';
ALTER TABLE identity.workspace ADD CONSTRAINT workspace_poll_creation_check
    CHECK (poll_creation IN ('everyone', 'admins')) NOT VALID;
