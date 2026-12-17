-- The read grant check 00050 added holds for every message.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages VALIDATE CONSTRAINT messages_read_grant;
