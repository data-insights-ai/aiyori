-- Why the engine paused a workflow (docs/adr/0037-workflows.md, "Audit
-- and observability"): its managers see the cause beside its state until
-- they enable it again. Empty for a workflow a person disabled and for
-- those the release before paused; that release does not write it, so a
-- pause it makes leaves the column empty.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows ADD COLUMN paused_reason text;
GRANT UPDATE (paused_reason) ON workflows.workflows TO aiyori_app;
