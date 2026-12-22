-- 00028 widened the check of a workspace workflow's label NOT VALID, so
-- its lock was short; validating it reads the workflows without stopping
-- a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows VALIDATE CONSTRAINT workflows_workspace_label;
