-- 00026 widened the check of a run's trigger NOT VALID, so its lock was
-- short; validating it reads the runs without stopping a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.runs VALIDATE CONSTRAINT runs_trigger_check;
