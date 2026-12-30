-- The commands a person typed that stand on others' messages, by the
-- person: their data export and a demo visitor's erasure read them. Built without blocking the release
-- still serving, so the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index behind, so
-- the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS chat.messages_command_user;
CREATE INDEX CONCURRENTLY messages_command_user ON chat.messages ((command->>'userId'), id) WHERE command IS NOT NULL;
RESET lock_timeout;
