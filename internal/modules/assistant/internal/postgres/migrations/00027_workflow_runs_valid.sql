-- 00026 added the runs' checks NOT VALID, so its lock was short;
-- validating them reads the rows without stopping a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.runs VALIDATE CONSTRAINT runs_trigger_check;
ALTER TABLE assistant.runs VALIDATE CONSTRAINT runs_message_check;
ALTER TABLE assistant.runs VALIDATE CONSTRAINT runs_workflow_check;
