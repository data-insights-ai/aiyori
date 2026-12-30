-- 00063 added the checks of a message's command NOT VALID, so their locks
-- were short; validating them reads the rows without stopping a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages VALIDATE CONSTRAINT messages_command;
ALTER TABLE chat.held_messages VALIDATE CONSTRAINT held_messages_command;
