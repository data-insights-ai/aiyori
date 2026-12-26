-- Updating an applied template writes its new version and the values it was
-- rendered with, and erasing an account takes the person's id out of every
-- row's values (docs/explanation/templates.md, "Applied templates").
-- claimed_at is when the update that runs now claimed the row, so that no
-- other one writes its parts meanwhile; NULL for none. parts gains fields
-- the release before ignores.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE templates.applied ADD COLUMN claimed_at timestamptz;
GRANT UPDATE (version, parameter_values, claimed_at) ON templates.applied TO aiyori_app;
