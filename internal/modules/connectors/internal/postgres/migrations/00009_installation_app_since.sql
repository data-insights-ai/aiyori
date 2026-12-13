-- When a built-in connector first had an installation app, set by every
-- set-up, replacement and removal of it in the same transaction: a
-- client another module kept before (meetings.apps' Google row) is moved
-- here only while it is null, so a client an admin removed or replaced
-- never comes back at a start. The release before reads no column of
-- connectors.servers it does not know.

-- +goose Up
ALTER TABLE connectors.servers ADD COLUMN installation_app_since timestamptz;
GRANT UPDATE (installation_app_since) ON connectors.servers TO aiyori_app;
