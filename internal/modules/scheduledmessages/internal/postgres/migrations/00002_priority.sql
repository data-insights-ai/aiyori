-- Message priority (WEB-6): a scheduled thread's first message keeps the
-- priority it is posted with (chat.messages.priority, request_ack); a
-- reply has none. The release before writes none and posts as standard.

-- +goose Up
ALTER TABLE scheduledmessages.messages ADD COLUMN priority text CHECK (priority IN ('important', 'urgent'));
ALTER TABLE scheduledmessages.messages ADD COLUMN request_ack boolean NOT NULL DEFAULT false;
ALTER TABLE scheduledmessages.messages ADD CONSTRAINT messages_priority_root
    CHECK (thread_root_id IS NULL OR (priority IS NULL AND NOT request_ack));
