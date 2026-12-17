-- The system kinds check 00044 widened holds for every message.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages VALIDATE CONSTRAINT messages_system;
