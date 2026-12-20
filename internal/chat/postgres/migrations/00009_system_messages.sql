-- System messages (docs/explanation/system-messages.md): a line in a channel
-- that records a change of its members, name, topic, description or
-- archive state. It has no text version; the row says what changed. The
-- release before reads such a row as a message without text.

-- +goose Up
ALTER TABLE chat.messages ADD COLUMN system jsonb
    CONSTRAINT messages_system CHECK (system IS NULL OR (jsonb_typeof(system) = 'object' AND system ? 'kind'
        AND system->>'kind' IN ('joined', 'left', 'added', 'removed', 'renamed', 'topic', 'description', 'archived', 'unarchived')
        AND octet_length(system::text) <= 4096 AND thread_root_id IS NULL));
