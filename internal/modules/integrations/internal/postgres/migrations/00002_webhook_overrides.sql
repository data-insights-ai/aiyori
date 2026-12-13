-- An incoming webhook whose owner allows it posts under the display name
-- and emoji icon its message names (Mattermost's and Slack's username and
-- icon_emoji). Off for every webhook until its owner or an admin turns it
-- on.

-- +goose Up
ALTER TABLE integrations.integrations ADD COLUMN overrides boolean NOT NULL DEFAULT false;
GRANT UPDATE (overrides) ON integrations.integrations TO aiyori_app;
