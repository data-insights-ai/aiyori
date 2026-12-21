-- A copied slash command retired into its workflow's endpoint
-- (00013) keeps the visibility it was copied with, which the endpoint row
-- may not hold: enabling the workflow again, unchanged, makes it the same
-- command again (docs/adr/0037-workflows.md, "A rollback widens
-- nothing"). The release before neither reads nor writes the column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE integrations.integrations ADD COLUMN copied_visibility text;
GRANT UPDATE (copied_visibility) ON integrations.integrations TO aiyori_app;
