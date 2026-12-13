-- 00011 added the check of an app's tool NOT VALID, so its lock was
-- short; validating it reads the rows without stopping a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE meetings.apps VALIDATE CONSTRAINT apps_tool_check;
