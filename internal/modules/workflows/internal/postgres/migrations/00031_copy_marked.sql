-- A copy whose source was marked copied (docs/adr/0037-workflows.md,
-- "Copied once, as read"). The round drops a held copy whose source went,
-- but a recurring task the copy itself retired (deleted) once it was
-- marked is no source gone. The next round sets the column for each copy
-- taken before whose source it finds marked. The release before neither
-- reads nor writes it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows ADD COLUMN copy_marked boolean NOT NULL DEFAULT false;
GRANT UPDATE (copy_marked) ON workflows.workflows TO aiyori_app;
