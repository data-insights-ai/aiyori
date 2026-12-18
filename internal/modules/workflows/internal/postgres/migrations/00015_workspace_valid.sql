-- 00014 added the checks of workspace workflows NOT VALID, so its lock was
-- short; validating them reads the rows without stopping a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows VALIDATE CONSTRAINT workflows_scope_check;
ALTER TABLE workflows.workflows VALIDATE CONSTRAINT workflows_workspace_label;
