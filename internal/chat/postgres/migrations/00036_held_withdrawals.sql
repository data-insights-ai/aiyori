-- What a legal hold keeps of a message besides its text
-- (docs/adr/0023-legal-hold-and-ediscovery.md): the reactions and
-- acknowledgements taken back from it (withdrawn_at), and the reactions,
-- acknowledgements and answers to its buttons and form when it is deleted
-- (withdrawn_at null). Gone from the chat, they stay here for the hold's
-- export until no hold covers the message (ReleaseUnheld).

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE chat.held_reactions (
    message_id   uuid NOT NULL REFERENCES chat.messages (id) ON DELETE CASCADE,
    emoji        text NOT NULL,
    user_id      uuid NOT NULL,
    created_at   timestamptz NOT NULL,
    withdrawn_at timestamptz,
    PRIMARY KEY (message_id, emoji, user_id, created_at)
);
GRANT SELECT, INSERT, DELETE ON chat.held_reactions TO aiyori_app;

CREATE TABLE chat.held_acknowledgements (
    message_id   uuid NOT NULL REFERENCES chat.messages (id) ON DELETE CASCADE,
    user_id      uuid NOT NULL,
    created_at   timestamptz NOT NULL,
    withdrawn_at timestamptz,
    PRIMARY KEY (message_id, user_id, created_at)
);
GRANT SELECT, INSERT, DELETE ON chat.held_acknowledgements TO aiyori_app;

CREATE TABLE chat.held_answers (
    message_id  uuid NOT NULL REFERENCES chat.messages (id) ON DELETE CASCADE,
    user_id     uuid NOT NULL,
    action      text NOT NULL,
    "values"    jsonb NOT NULL,
    answered_at timestamptz NOT NULL,
    PRIMARY KEY (message_id, user_id)
);
GRANT SELECT, INSERT, DELETE ON chat.held_answers TO aiyori_app;
