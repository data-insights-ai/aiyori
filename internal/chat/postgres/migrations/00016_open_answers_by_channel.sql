-- The open answers of an author in a channel (AnswersIn), which a read of
-- a direct conversation by an account that is no member of it asks: an
-- assistant answering there without being a member (docs/explanation/assistants.md#who-pays). Partial,
-- so it holds only the few answers open at a time.
-- Not CONCURRENTLY: each migration runs in a transaction, which forbids it.
-- The lock waits at most a few seconds behind a running query, as in 00013.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE INDEX messages_open_answers_by_channel ON chat.messages (channel_id, author_id)
    WHERE answer_state IN ('queued', 'writing', 'waiting');
