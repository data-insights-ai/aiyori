-- A workflow the upgrade to 0.5.0 copied from an integration keeps the
-- limits its source had in 0.4.9 (docs/adr/0037-workflows.md, nothing
-- outside notices) instead of the policy's runs per hour, runs at once,
-- pause after failures and data per run, until a version of it is
-- written: then the policy applies. The release before neither reads nor
-- writes the column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows ADD COLUMN copy_limits boolean NOT NULL DEFAULT false;
GRANT UPDATE (copy_limits) ON workflows.workflows TO aiyori_app;
