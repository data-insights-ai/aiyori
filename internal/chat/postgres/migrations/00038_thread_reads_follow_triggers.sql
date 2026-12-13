-- Reading a thread one does not follow keeps a row too (00037,
-- MarkThreadRead), so a thread has a row per reader, not a few per
-- thread as 00030 counted on. Only followed rows are listed by their
-- newest reply (thread_reads_followed, ThreadsOfUser), so the triggers
-- keep last_reply_id on those alone: a reply updates its followers' rows,
-- not every reader's, and a row only reading made locks no first
-- message. A row that starts following takes the first message's newest
-- reply then, read FOR SHARE as a new row does (00030), on every path,
-- the release before's too.

-- +goose Up
SET LOCAL lock_timeout = '5s';

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION chat.thread_replied() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    -- An import brings replies in any order, so only a newer one moves it.
    UPDATE chat.messages SET last_reply_id = NEW.id
    WHERE id = NEW.thread_root_id AND (last_reply_id IS NULL OR last_reply_id < NEW.id);
    UPDATE chat.thread_reads SET last_reply_id = NEW.id
    WHERE root_id = NEW.thread_root_id AND following AND (last_reply_id IS NULL OR last_reply_id < NEW.id);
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
    WHERE m.id = t.root_id AND t.following
        AND t.root_id IN (SELECT g.thread_root_id FROM gone g WHERE g.thread_root_id IS NOT NULL)
        AND t.last_reply_id IS DISTINCT FROM m.last_reply_id;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION chat.thread_read_added() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    IF NEW.following THEN
        NEW.last_reply_id := (SELECT m.last_reply_id FROM chat.messages m WHERE m.id = NEW.root_id FOR SHARE);
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION chat.thread_read_followed() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    NEW.last_reply_id := (SELECT m.last_reply_id FROM chat.messages m WHERE m.id = NEW.root_id FOR SHARE);
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.thread_read_followed() FROM PUBLIC;

CREATE TRIGGER thread_reads_followed
    BEFORE UPDATE OF following ON chat.thread_reads
    FOR EACH ROW WHEN (NEW.following AND NOT OLD.following)
    EXECUTE FUNCTION chat.thread_read_followed();
