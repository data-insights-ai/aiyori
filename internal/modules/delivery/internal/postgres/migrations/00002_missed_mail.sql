-- A mail of the mentions and direct messages a person left unread for a
-- while, every 15 or 60 minutes (Mattermost's email notifications,
-- Slack's emails while away): part of the digest, to its confirmed
-- address. missed_sent_at is the end of the last window it covered.

-- +goose Up
ALTER TABLE delivery.choices
    ADD COLUMN missed_minutes smallint CHECK (missed_minutes IN (15, 60)),
    ADD COLUMN missed_sent_at timestamptz;
GRANT UPDATE (missed_minutes, missed_sent_at) ON delivery.choices TO aiyori_app;
