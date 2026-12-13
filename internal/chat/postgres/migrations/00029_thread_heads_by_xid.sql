-- The threads whose position a transaction at or after a sync's cursor
-- set (ThreadsSince), found by that transaction. Without the index the
-- planner, given a recent cursor, expects few such threads and reads
-- thread_heads whole for them: each sync then cost more the more threads
-- the workspace had, 4 ms at 43,000. An index only; the release before
-- reads past it.
-- Not CONCURRENTLY: each migration runs in a transaction, which forbids it.
-- The lock waits at most a few seconds behind a running query.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE INDEX thread_heads_xid ON chat.thread_heads (xid);
