-- Fills chat.thread_reads.last_reply_id (00030) from the first messages,
-- in a transaction of its own, so it takes no table lock beyond the rows
-- it updates and the release still serving goes on reading and writing.
-- A reply posted meanwhile has set the column through the trigger
-- already; the condition keeps the update from moving it back.

-- +goose Up
UPDATE chat.thread_reads t SET last_reply_id = m.last_reply_id
FROM chat.messages m
WHERE m.id = t.root_id AND m.last_reply_id IS NOT NULL
    AND (t.last_reply_id IS NULL OR t.last_reply_id < m.last_reply_id);
