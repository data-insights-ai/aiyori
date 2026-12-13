-- A followed thread's newest reply on the follower's row too, so listing
-- the threads a person follows newest reply first reads a page of rows
-- along an index (thread_reads_followed) instead of every thread they
-- ever followed: at 150 followed threads a page cost 1,600 blocks, and it
-- grew with each thread followed (ThreadsOfUser). 00013 kept the newest
-- reply on the first message alone, so a reply updates one row however
-- many follow; now a reply also updates the rows of the thread's readers,
-- a few per thread, and a list reads a page however many there are.
-- Triggers keep it on every path the release before takes too, which
-- neither reads nor writes the column: a reply moves it on the readers'
-- rows as on the first message, a new row takes the first message's, and
-- removed replies set it to the one left. A new row reads the first
-- message FOR SHARE, which waits for a reply that is committing (it
-- updates that message first) or makes the reply wait until the row is
-- in, so a reply racing a follow is never lost from the row.
-- 00031 fills it for the rows there are. Adding the column and the
-- triggers locks the two tables; the lock waits at most a few seconds
-- behind a running query, and otherwise the migration fails without a
-- change and the deploy stops before the new release starts.
-- Not CONCURRENTLY: each migration runs in a transaction, which forbids it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.thread_reads ADD COLUMN last_reply_id uuid;
CREATE INDEX thread_reads_followed ON chat.thread_reads (user_id, last_reply_id DESC) WHERE following;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION chat.thread_replied() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    -- An import brings replies in any order, so only a newer one moves it.
    UPDATE chat.messages SET last_reply_id = NEW.id
    WHERE id = NEW.thread_root_id AND (last_reply_id IS NULL OR last_reply_id < NEW.id);
    UPDATE chat.thread_reads SET last_reply_id = NEW.id
    WHERE root_id = NEW.thread_root_id AND (last_reply_id IS NULL OR last_reply_id < NEW.id);
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION chat.thread_replies_removed() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    UPDATE chat.messages m SET last_reply_id = (
        SELECT r.id FROM chat.messages r WHERE r.thread_root_id = m.id ORDER BY r.id DESC LIMIT 1)
    WHERE m.id IN (SELECT g.thread_root_id FROM gone g WHERE g.thread_root_id IS NOT NULL)
        AND m.last_reply_id IN (SELECT g.id FROM gone g);
    UPDATE chat.thread_reads t SET last_reply_id = m.last_reply_id
    FROM chat.messages m
    WHERE m.id = t.root_id AND t.root_id IN (SELECT g.thread_root_id FROM gone g WHERE g.thread_root_id IS NOT NULL)
        AND t.last_reply_id IS DISTINCT FROM m.last_reply_id;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION chat.thread_read_added() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    NEW.last_reply_id := (SELECT m.last_reply_id FROM chat.messages m WHERE m.id = NEW.root_id FOR SHARE);
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.thread_read_added() FROM PUBLIC;

CREATE TRIGGER thread_reads_added
    BEFORE INSERT ON chat.thread_reads
    FOR EACH ROW EXECUTE FUNCTION chat.thread_read_added();
