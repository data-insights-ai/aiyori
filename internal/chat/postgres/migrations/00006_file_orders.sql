-- A channel's files by name and by size (listChannelFiles?sort=): each
-- order walks its own index, as newest first walks attachments_channel,
-- so a page costs its rows, not the channel's files. Indexes only; the
-- release before reads past them.
-- Not CONCURRENTLY: each migration runs in a transaction, which forbids it.

-- +goose Up
CREATE INDEX attachments_channel_name ON chat.attachments (channel_id, name COLLATE "C", id)
    WHERE message_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX attachments_channel_size ON chat.attachments (channel_id, size DESC, id DESC)
    WHERE message_id IS NOT NULL AND deleted_at IS NULL;
