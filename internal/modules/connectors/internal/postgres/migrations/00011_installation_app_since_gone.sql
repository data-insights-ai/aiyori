-- contract: v0.2.0 installation_app_since only kept the one-time move of Google's client from meetings.apps to once, and v0.2.0 neither reads nor writes it. v0.1.35 selects it with every catalog entry and sets it with every change of an installation app: on this schema its replicas fail every request that reads the connector catalog (the connectors page, sign-ins with a connector, the assistants' connector tools, Google Workspace) until they stop, so the api and work stop before the deploy (deploy/OPERATIONS.md). A rollback to v0.1.35 restores the backup taken before the deploy
-- The column's grant goes with it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE connectors.servers DROP COLUMN installation_app_since;
