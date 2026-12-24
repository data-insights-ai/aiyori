-- A built-in workflow (docs/explanation/workflows.md, "Templates and the
-- channel document"): its kind, '' for one people wrote. A channel has each
-- once. The release before reads it as an ordinary workflow, whose agent
-- answers its instruction in the channel.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows ADD COLUMN builtin text NOT NULL DEFAULT '';
