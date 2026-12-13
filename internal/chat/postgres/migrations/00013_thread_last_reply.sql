-- A thread's newest reply on its first message, so listing the threads a
-- person follows by newest reply reads one row per thread instead of
-- searching each thread's replies (ThreadsOfUser). It lives on the first
-- message, not on each follower's row, so a reply updates one row however
-- many follow the thread; without an index on it, that update can stay a
-- heap-only one. Triggers keep it, on every path that inserts or removes
-- a reply (posting, answers, imports, retention, an erased visitor), the
-- release before's too, which neither reads nor writes it. Deleted
-- replies count, as before: deleting marks the row, it does not remove it.
-- 00014 fills it for the threads there are, apart from this one, so the
-- table lock that adding the column takes lasts milliseconds. The lock
-- waits at most a few seconds behind a running query: queued behind it,
-- it would hold up every request of the release still serving; on a
-- timeout the migration changes nothing and fails, and the deploy stops
-- before the new release starts; running it again retries it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages ADD COLUMN last_reply_id uuid;

-- +goose StatementBegin
CREATE FUNCTION chat.thread_replied() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    -- An import brings replies in any order, so only a newer one moves it.
    UPDATE chat.messages SET last_reply_id = NEW.id
    WHERE id = NEW.thread_root_id AND (last_reply_id IS NULL OR last_reply_id < NEW.id);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.thread_replied() FROM PUBLIC;

CREATE TRIGGER messages_thread_replied
    AFTER INSERT ON chat.messages
    FOR EACH ROW WHEN (NEW.thread_root_id IS NOT NULL)
    EXECUTE FUNCTION chat.thread_replied();

-- +goose StatementBegin
-- Once per statement: retention removes whole threads, where the first
-- message goes too, and an erased visitor's replies leave the threads of
-- others, whose newest remaining reply then takes over.
CREATE FUNCTION chat.thread_replies_removed() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    UPDATE chat.messages m SET last_reply_id = (
        SELECT r.id FROM chat.messages r WHERE r.thread_root_id = m.id ORDER BY r.id DESC LIMIT 1)
    WHERE m.id IN (SELECT g.thread_root_id FROM gone g WHERE g.thread_root_id IS NOT NULL)
        AND m.last_reply_id IN (SELECT g.id FROM gone g);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.thread_replies_removed() FROM PUBLIC;

CREATE TRIGGER messages_thread_replies_removed
    AFTER DELETE ON chat.messages
    REFERENCING OLD TABLE AS gone
    FOR EACH STATEMENT EXECUTE FUNCTION chat.thread_replies_removed();
