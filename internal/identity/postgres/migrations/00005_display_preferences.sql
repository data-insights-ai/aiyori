-- What a person shows of the conversations (Mattermost's and Slack's
-- display settings): link previews under messages, unread conversations
-- in a section of their own, and the system messages of people joining
-- and leaving. A row the release before writes takes the defaults.

-- +goose Up
ALTER TABLE identity.preferences
    ADD COLUMN link_previews boolean NOT NULL DEFAULT true,
    ADD COLUMN unread_section boolean NOT NULL DEFAULT false,
    ADD COLUMN join_leave boolean NOT NULL DEFAULT true;
