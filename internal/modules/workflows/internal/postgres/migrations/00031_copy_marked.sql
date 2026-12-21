-- A copy whose source was marked copied (docs/adr/0037-workflows.md,
-- "Copied once, as read"): the round drops only a held copy whose source
-- was never marked and went, never one whose source the copy itself
-- retired (a recurring task's goes). The copies taken before, on test
-- hosts only, count as marked unless still held to run. The release
-- before neither reads nor writes the column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows ADD COLUMN copy_marked boolean NOT NULL DEFAULT false;
UPDATE workflows.workflows SET copy_marked = true WHERE copy_limits AND paused_reason IS DISTINCT FROM 'copying';
GRANT UPDATE (copy_marked) ON workflows.workflows TO aiyori_app;
