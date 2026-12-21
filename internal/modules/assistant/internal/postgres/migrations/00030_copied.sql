-- An event rule or a recurring task the upgrade to 0.5.0 copied into a
-- workflow of the same id (docs/adr/0037-workflows.md, "Integrations,
-- event rules and recurring tasks become workflows"): copied_at says
-- when. From this release on only the workflow fires it; pausing or
-- deleting the workflow pauses or deletes this row (workflows' 00026), so
-- the release before, which reads its rows through an explicit column
-- list and ignores the column, fires after a rollback nothing the
-- workflow no longer does.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.event_rules ADD COLUMN copied_at timestamptz;
ALTER TABLE assistant.tasks ADD COLUMN copied_at timestamptz;
GRANT UPDATE (copied_at) ON assistant.event_rules, assistant.tasks TO aiyori_app;
