-- A person's push level apart from the level that alerts on the desktop
-- (NULL follows it), the sound of desktop alerts, and per conversation a
-- push level of its own and whether mentions of everyone (@channel,
-- @here, @all) alert there: Mattermost's and Slack's per-person and
-- per-channel notification settings.

-- +goose Up
ALTER TABLE notify.settings
    ADD COLUMN push_level text CHECK (push_level IN ('all', 'mentions', 'nothing')),
    ADD COLUMN sound boolean NOT NULL DEFAULT true;
GRANT UPDATE (push_level, sound) ON notify.settings TO aiyori_app;

ALTER TABLE notify.channel_settings
    ADD COLUMN push_level text CHECK (push_level IN ('all', 'mentions', 'nothing')),
    ADD COLUMN ignore_broadcasts boolean NOT NULL DEFAULT false;
GRANT UPDATE (push_level, ignore_broadcasts) ON notify.channel_settings TO aiyori_app;
