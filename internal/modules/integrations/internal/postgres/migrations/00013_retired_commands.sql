-- A slash command the upgrade to 0.5.0 copied into a workflow
-- (docs/adr/0037-workflows.md, "A rollback widens nothing") becomes its
-- workflow's endpoint once the workflow stops: the release before runs
-- every command row whatever its pause, so only a row that is no command
-- stays unrun after a rollback. The api writes its kind and workflow.

-- +goose Up
GRANT UPDATE (kind, workflow_id) ON integrations.integrations TO aiyori_app;
