-- 00058 added the check of a workflow's mark NOT VALID, so its lock was
-- short; validating it reads the rows without stopping a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages VALIDATE CONSTRAINT messages_automation;
