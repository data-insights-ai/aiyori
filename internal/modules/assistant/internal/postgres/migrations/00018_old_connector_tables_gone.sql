-- contract: v0.1.23 the old connector tables go (docs/explanation/connectors.md, step 12): since that release connectors live in the connectors module, whose first migration copied these rows and froze the tables, so no release since reads or writes them; a rollback to a release before v0.1.23 restores the backup taken before its deploy, as since the freeze (deploy/OPERATIONS.md)
-- assistant.connector_servers, assistant.connectors and
-- assistant.connector_connections held the catalog, its bindings and the
-- connections until the connectors module took them over. Their freeze
-- triggers go with them; the function those ran goes in the connectors
-- module's migration 00007, which runs after this one (the module list
-- migrates this module first). A skill's foreign key to its source
-- connector went with the freeze on every host that had the tables then;
-- a new database still has it here, as the connectors module's first
-- migration drops it only after this set ran, so it goes first.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.skills DROP CONSTRAINT IF EXISTS skills_source_connector_id_fkey;
DROP TABLE assistant.connector_connections, assistant.connectors, assistant.connector_servers;
