-- Following a thread by choice (WEB-6). A row of thread_reads with
-- following false says the person unfollowed the thread: a later reply
-- by someone else does not follow them again, as the thread's first
-- author; replying, being mentioned or following it again does. The row
-- keeps their read position for that.

-- +goose Up
ALTER TABLE chat.thread_reads ADD COLUMN following boolean NOT NULL DEFAULT true;
GRANT UPDATE (following) ON chat.thread_reads TO aiyori_app;
