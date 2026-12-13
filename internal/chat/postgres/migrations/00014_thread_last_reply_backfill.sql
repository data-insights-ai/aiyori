-- Fills chat.messages.last_reply_id (00013) for the threads there are, in
-- a transaction of its own, so it takes no table lock beyond the rows it
-- updates and the release still serving goes on reading and writing. It
-- reads the replies once along their index (messages_thread) and updates
-- only the first messages that have replies. A reply posted meanwhile has
-- set the column through the trigger already; the condition keeps the
-- update from moving it back to an older reply. A reply removed after the
-- first statement read the replies leaves the delete trigger nothing to
-- fix while the column is still empty; the second statement, on a fresh
-- snapshot and holding the rows the first updated, sets those threads to
-- the reply that is left.

-- +goose Up
UPDATE chat.messages m SET last_reply_id = r.id
FROM (
    SELECT DISTINCT ON (thread_root_id) thread_root_id, id FROM chat.messages
    WHERE thread_root_id IS NOT NULL ORDER BY thread_root_id, id DESC
) r
WHERE m.id = r.thread_root_id AND (m.last_reply_id IS NULL OR m.last_reply_id < r.id);

UPDATE chat.messages m SET last_reply_id = (
    SELECT r.id FROM chat.messages r WHERE r.thread_root_id = m.id ORDER BY r.id DESC LIMIT 1
)
WHERE m.last_reply_id IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM chat.messages x WHERE x.id = m.last_reply_id);
