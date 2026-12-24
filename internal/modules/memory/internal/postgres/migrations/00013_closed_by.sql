-- The assistant that closed an entry from what it read (a channel's
-- upkeep, docs/explanation/documents-and-polls.md, "Upkeep"); NULL when a
-- person did, and for every entry the release before closes.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE memory.entries ADD COLUMN closed_by uuid;
GRANT UPDATE (closed_by) ON memory.entries TO aiyori_app;
