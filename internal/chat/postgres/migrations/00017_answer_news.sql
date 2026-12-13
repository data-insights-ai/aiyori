-- When each member last marked the conversation read, and each follower
-- the thread: an assistant's answer is posted empty when it opens, so the
-- read position of who watches passes it before it says anything; it is
-- news when it closed after that mark (chat.Store.ReadStates, the unread
-- counts). Nullable: a row the release before wrote has none, and the
-- rule waits for its next mark. The partial indexes find the few closed
-- answers of a conversation or thread for the unread counts.
-- Not CONCURRENTLY: each migration runs in a transaction, which forbids it.
-- The lock waits at most a few seconds behind a running query, as in 00013.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.members ADD COLUMN read_at timestamptz;
ALTER TABLE chat.thread_reads ADD COLUMN read_at timestamptz;
GRANT UPDATE (read_at) ON chat.members TO aiyori_app;
GRANT UPDATE (read_at) ON chat.thread_reads TO aiyori_app;
CREATE INDEX messages_closed_answers_by_channel ON chat.messages (channel_id, answer_closed_at)
    WHERE answer_closed_at IS NOT NULL;
CREATE INDEX messages_closed_answers_by_thread ON chat.messages (thread_root_id, answer_closed_at)
    WHERE answer_closed_at IS NOT NULL AND thread_root_id IS NOT NULL;
