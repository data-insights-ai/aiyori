-- A workflow the upgrade to 0.5.0 copied from an integration, an event
-- rule or a recurring task (docs/adr/0037-workflows.md, "Rollback widens
-- nothing"), whose source follows it: copied. Deleting such a copy keeps
-- its id in copy_tombstones until its source is deleted too, so a copy
-- that stops halfway is finished by the next round and the copy never
-- comes back. The release before neither reads nor writes either.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows ADD COLUMN copied boolean NOT NULL DEFAULT false;
CREATE TABLE workflows.copy_tombstones (
    workflow_id uuid PRIMARY KEY,
    deleted_at  timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE ON workflows.copy_tombstones TO aiyori_app;
