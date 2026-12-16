-- When a workflow was last enabled (docs/adr/0037-workflows.md,
-- "Limits"): the failed runs in a row that pause it count only runs that
-- started since, so one enabled again does not pause on its first
-- failure. Empty until a workflow is enabled again: then every run counts.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE workflows.workflows ADD COLUMN enabled_at timestamptz;
GRANT UPDATE (enabled_at) ON workflows.workflows TO aiyori_app;
