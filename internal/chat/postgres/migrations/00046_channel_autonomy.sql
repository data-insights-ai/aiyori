-- A channel's own autonomy (docs/adr/0038-channel-document-and-polls.md,
-- "Autonomy"): act or propose, NULL while it follows the workspace's
-- default. The release before reads none of it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.channels ADD COLUMN autonomy text;
ALTER TABLE chat.channels ADD CONSTRAINT channels_autonomy CHECK (autonomy IN ('act', 'propose')) NOT VALID;
GRANT UPDATE (autonomy) ON chat.channels TO aiyori_app;
