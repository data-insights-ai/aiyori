-- Channel labels (docs/explanation/workflows.md, "A label as a place"). Admins keep the set of
-- labels; a channel's owners put them on their channel, and a workspace
-- workflow that names a label reaches every channel with it. A label's
-- name is unique ignoring case. Deleting a label or a channel takes its
-- rows in channel_labels with it. Both tables are new: the release
-- before reads neither.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE chat.labels (
    id         uuid PRIMARY KEY,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    created_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX labels_name ON chat.labels (lower(name));
GRANT SELECT, INSERT, DELETE, UPDATE (name) ON chat.labels TO aiyori_app;

CREATE TABLE chat.channel_labels (
    channel_id uuid NOT NULL REFERENCES chat.channels (id) ON DELETE CASCADE,
    label_id   uuid NOT NULL REFERENCES chat.labels (id) ON DELETE CASCADE,
    added_at   timestamptz NOT NULL,
    PRIMARY KEY (channel_id, label_id)
);
CREATE INDEX channel_labels_label ON chat.channel_labels (label_id);
GRANT SELECT, INSERT, DELETE ON chat.channel_labels TO aiyori_app;
