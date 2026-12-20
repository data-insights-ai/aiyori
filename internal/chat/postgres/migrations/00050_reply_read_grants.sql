-- The grant of the call that wrote a reply where its agent is no member
-- (docs/explanation/agents.md, "The context grant"): what it could read, which every reader
-- sees beside the reply ("read: …"). Set when the reply is stored, an
-- assistant's as its answer opens, an outside agent's as it answers, and
-- never changed; NULL on every other message. The release before writes
-- NULL and reads nothing of it. The check is validated by 00051.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages ADD COLUMN read_grant text;
ALTER TABLE chat.messages ADD COLUMN read_grant_documents boolean;
ALTER TABLE chat.messages ADD CONSTRAINT messages_read_grant
    CHECK ((read_grant IS NULL AND read_grant_documents IS NULL)
        OR (read_grant IN ('ids', 'message', 'thread', 'conversation') AND read_grant_documents IS NOT NULL)) NOT VALID;
