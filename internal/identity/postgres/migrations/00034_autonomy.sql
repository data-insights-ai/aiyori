-- The channels' autonomy (docs/adr/0038-channel-document-and-polls.md,
-- "Autonomy"): default_autonomy is the autonomy of a channel whose owners
-- chose none, autonomy_held makes every channel propose. The release
-- before reads neither, and its automation only proposes.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.workspace ADD COLUMN default_autonomy text NOT NULL DEFAULT 'act';
ALTER TABLE identity.workspace ADD COLUMN autonomy_held boolean NOT NULL DEFAULT false;
ALTER TABLE identity.workspace ADD CONSTRAINT workspace_default_autonomy CHECK (default_autonomy IN ('act', 'propose')) NOT VALID;
