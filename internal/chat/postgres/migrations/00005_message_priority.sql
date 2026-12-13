-- Message priority and acknowledgements (WEB-6), as in Mattermost: a
-- thread's first message is standard (NULL), important or urgent, and may
-- ask its readers to acknowledge it; a reply has neither. Who
-- acknowledged and when is one row each; it goes with the message
-- (retention) and with a demo visitor, and is the person's data in their
-- export. The release before writes no priority and reads past it.

-- +goose Up
ALTER TABLE chat.messages ADD COLUMN priority text CHECK (priority IN ('important', 'urgent'));
ALTER TABLE chat.messages ADD COLUMN request_ack boolean NOT NULL DEFAULT false;
ALTER TABLE chat.messages ADD CONSTRAINT messages_priority_root
    CHECK (thread_root_id IS NULL OR (priority IS NULL AND NOT request_ack));

CREATE TABLE chat.acknowledgements (
    message_id uuid NOT NULL REFERENCES chat.messages (id),
    user_id    uuid NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (message_id, user_id)
);
CREATE INDEX acknowledgements_user ON chat.acknowledgements (user_id);
GRANT SELECT, INSERT, DELETE ON chat.acknowledgements TO aiyori_app;
GRANT SELECT ON chat.acknowledgements TO aiyori_work;
