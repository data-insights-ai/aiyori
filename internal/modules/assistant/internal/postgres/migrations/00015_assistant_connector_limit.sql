-- The connectors an assistant may use (docs/explanation/connectors.md, step 11): NULL lets it
-- use every one its asker connected, a list only those catalog entries.
-- Its owner (an admin for the organization's) sets it; it only narrows
-- what the asker connected. The work role reads it with the settings
-- (SELECT on the table). Not counted in a version: evaluations run
-- without connectors. The release before neither reads nor writes it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.assistants ADD COLUMN connectors uuid[]
    CHECK (cardinality(connectors) <= 100 AND array_position(connectors, NULL) IS NULL);
GRANT UPDATE (connectors) ON assistant.assistants TO aiyori_app;
