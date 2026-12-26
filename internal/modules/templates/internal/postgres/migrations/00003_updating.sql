-- Updating an applied template writes its new version and the values it was
-- rendered with, and erasing an account takes the person's id out of every
-- row's values (docs/explanation/templates.md, "Applied templates"). parts
-- gains fields the release before ignores.

-- +goose Up
SET LOCAL lock_timeout = '5s';
GRANT UPDATE (version, parameter_values) ON templates.applied TO aiyori_app;
