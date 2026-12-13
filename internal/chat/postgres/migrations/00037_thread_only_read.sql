-- A row of thread_reads that only reading made (MarkThreadRead): it keeps
-- the reader's position, which web push asks before a reply that waited
-- goes, but is no unfollow. Following, a mention, marking unread or an
-- import treat it as no row; only_read is false once anything else
-- touched it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.thread_reads ADD COLUMN only_read boolean NOT NULL DEFAULT false;
GRANT UPDATE (only_read) ON chat.thread_reads TO aiyori_app;
GRANT UPDATE (only_read) ON chat.thread_reads TO aiyori_work;
