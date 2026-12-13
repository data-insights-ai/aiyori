-- A thread's position (ADR 0032): the conversation's position that the
-- newest news in the thread took (a reply, an answer in it that closed),
-- with the transaction that set it. syncChanges lists a person's
-- followed threads whose position a transaction at or after the cursor
-- set, so a browser refetches those threads alone.
-- - Its own table, not a column of the first message: the change takes
--   the conversation's head first and the thread's row after it, on every
--   path, so a reply (which locks its first message before the head) and
--   an answer that closes (which holds the head) never wait on each other
--   in turn; and the work role, which closes answers, writes no message
--   that is not an answer (00020).
-- - No foreign key: a reference would lock the first message after the
--   head. A statement trigger removes the rows of first messages that
--   are removed (retention, an erased visitor), as 00013 keeps their
--   newest reply: SECURITY DEFINER, so no login deletes from the table
--   itself. Deleting a message only marks it and keeps its thread.
-- Creating the trigger locks chat.messages; the lock waits at most a few
-- seconds behind a running query, and otherwise the migration fails
-- without a change and the deploy stops before the new release starts.
-- A person's followed threads are found from their rows of thread_reads
-- and each row's key here. The release before neither reads nor writes
-- the table; a thread it advances keeps its position until the next news
-- this release takes.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE chat.thread_heads (
    root_id    uuid PRIMARY KEY,
    channel_id uuid NOT NULL,
    seq        bigint NOT NULL,
    xid        xid8 NOT NULL DEFAULT pg_current_xact_id()
);
GRANT SELECT, INSERT, UPDATE (seq, xid) ON chat.thread_heads TO aiyori_app;
GRANT SELECT, INSERT, UPDATE (seq, xid) ON chat.thread_heads TO aiyori_work;

-- +goose StatementBegin
CREATE FUNCTION chat.thread_heads_removed() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    DELETE FROM chat.thread_heads h
    WHERE h.root_id IN (SELECT g.id FROM gone g WHERE g.thread_root_id IS NULL);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.thread_heads_removed() FROM PUBLIC;

CREATE TRIGGER messages_thread_heads_removed
    AFTER DELETE ON chat.messages
    REFERENCING OLD TABLE AS gone
    FOR EACH STATEMENT EXECUTE FUNCTION chat.thread_heads_removed();
