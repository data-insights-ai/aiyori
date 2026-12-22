-- Who saved a message, by the message: retention and deletion remove the
-- saves of the messages they remove, and the foreign key to chat.messages
-- looks for them on every message deleted, which without this index reads
-- the whole table. Built without blocking the release still serving, so
-- the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index behind, so
-- the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS chat.saved_messages_message;
CREATE INDEX CONCURRENTLY saved_messages_message ON chat.saved_messages (message_id);
RESET lock_timeout;
