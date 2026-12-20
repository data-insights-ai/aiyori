-- contract: v0.1.23 the assistant module's old connector tables are emptied of their sealed tokens and frozen once copied, so the release before, while it still runs during the deploy, reads its connectors but calls, connects, refreshes, revokes and deletes nothing; only then a skill's foreign key to its source connector in assistant.connectors goes, since no connector can be deleted under its skills any more; a rollback past this release restores the backup taken before its deploy (deploy/OPERATIONS.md)
-- The connectors module (docs/explanation/agent-tools.md, docs/explanation/connectors.md): remote MCP servers or
-- outside agents (A2A) an admin lists in the catalog, bound to the
-- organization, a channel, a person or an assistant, and the connections
-- that sign in to them: the organization's or a channel's (the channel
-- side's runs use them) or a person's own (their personal runs). A server
-- signs in with OAuth, with a credential its side's managers enter once
-- (token), or not at all. A connection's tokens are sealed under
-- AI_KEYS_KEK; the api seals them after a sign-in or when a credential is
-- entered, the work role opens them for a call and seals them again after
-- a refresh. A token connection has no issuer, refresh or revocation
-- endpoint. Whether a channel without a connection of its own may sign in
-- with the organization's connection is the admins' choice per server,
-- off by default, since whoever owns a channel binds servers to it and
-- would otherwise reach the organization's account. Channel, person,
-- assistant and user ids are chat's, identity's and the assistant
-- module's; they are not foreign keys across schemas.
--
-- The tables moved here from the assistant module's schema. This
-- migration copies the rows of the old connector_servers, connectors and
-- connector_connections, ids and sealed tokens unchanged, empties the old
-- copies of the sealed tokens and credentials and freezes the old
-- tables. Frozen, every write there fails (old_tables_are_frozen), so
-- a release before that still runs during the deploy reads its
-- connectors but can neither connect, refresh, revoke, bind nor change
-- the catalog: nothing it does is lost, and nothing it holds outlives a
-- change here. Nothing is mirrored either way (no backward
-- compatibility before the first customer, AGENTS.md). The old tables
-- and their triggers go in the contract step (docs/explanation/connectors.md, step 12).
-- Creating a trigger locks its table; it waits at most a few seconds
-- behind a running query and otherwise fails without a change. The
-- module list migrates the assistant module first, so a new database
-- freezes its empty old tables too.

-- +goose Up
CREATE SCHEMA connectors;
GRANT USAGE ON SCHEMA connectors TO aiyori_app, aiyori_work;

-- kind is how Aiyori speaks to a server: mcp or a2a.
CREATE TABLE connectors.servers (
    id                        uuid PRIMARY KEY,
    name                      text NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(name) <= 32),
    title                     text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    description               text NOT NULL CHECK (length(description) <= 1000),
    url                       text NOT NULL CHECK (length(url) BETWEEN 1 AND 2048),
    kind                      text NOT NULL CHECK (kind IN ('mcp', 'a2a')),
    auth                      text NOT NULL CHECK (auth IN ('oauth', 'token', 'none')),
    -- A client registered at the server's authorization server ahead of
    -- time; empty for the client ID metadata document.
    client_id                 text NOT NULL CHECK (length(client_id) <= 512),
    scopes                    text[] NOT NULL,
    channels_use_organization boolean NOT NULL DEFAULT false,
    created_by                uuid NOT NULL,
    created_at                timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE, UPDATE (channels_use_organization) ON connectors.servers TO aiyori_app;
GRANT SELECT ON connectors.servers TO aiyori_work;

-- The last import of the server's skills: queued, done or failed, with
-- how many it brought and the reason it failed. The assistant module
-- removes the skills a connector imported when it hears that the
-- connector went (connector.removed).
CREATE TABLE connectors.connectors (
    id             uuid PRIMARY KEY,
    server_id      uuid NOT NULL REFERENCES connectors.servers (id) ON DELETE CASCADE,
    scope          text NOT NULL CHECK (scope IN ('organization', 'channel', 'person', 'assistant')),
    -- The channel, person or assistant; NULL for the organization.
    owner_id       uuid CHECK ((scope = 'organization') = (owner_id IS NULL)),
    created_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL,
    import_state   text CHECK (import_state IN ('queued', 'done', 'failed')),
    import_count   integer NOT NULL DEFAULT 0 CHECK (import_count >= 0),
    import_problem text NOT NULL DEFAULT '' CHECK (length(import_problem) <= 64),
    imported_at    timestamptz,
    UNIQUE NULLS NOT DISTINCT (server_id, scope, owner_id)
);
CREATE INDEX connectors_owner ON connectors.connectors (scope, owner_id);
GRANT SELECT, INSERT, DELETE, UPDATE (import_state, import_count, import_problem, imported_at) ON connectors.connectors TO aiyori_app;
GRANT SELECT, UPDATE (import_state, import_count, import_problem, imported_at) ON connectors.connectors TO aiyori_work;

CREATE TABLE connectors.connections (
    id                  uuid PRIMARY KEY,
    server_id           uuid NOT NULL REFERENCES connectors.servers (id) ON DELETE CASCADE,
    side                text NOT NULL CHECK (side IN ('organization', 'channel', 'person')),
    -- The channel or person; NULL for the organization.
    owner_id            uuid CHECK ((side = 'organization') = (owner_id IS NULL)),
    -- Where the tokens came from and how to refresh them.
    issuer              text NOT NULL CHECK (length(issuer) <= 2048),
    token_endpoint      text NOT NULL CHECK (length(token_endpoint) <= 2048),
    -- Where the tokens are revoked when the connection goes (RFC 7009);
    -- empty when the authorization server names none.
    revocation_endpoint text NOT NULL CHECK (length(revocation_endpoint) <= 2048),
    client_id           text NOT NULL CHECK (length(client_id) <= 2048),
    resource            text NOT NULL CHECK (length(resource) <= 2048),
    scopes              text NOT NULL CHECK (length(scopes) <= 2048),
    tokens              bytea NOT NULL,
    expires_at          timestamptz,
    -- Counts the stored tokens up; a refresh holds the row locked, so a
    -- rotating refresh token is used once.
    version             integer NOT NULL,
    connected_by        uuid NOT NULL,
    connected_at        timestamptz NOT NULL,
    refreshed_at        timestamptz,
    UNIQUE NULLS NOT DISTINCT (server_id, side, owner_id)
);
CREATE INDEX connections_owner ON connectors.connections (side, owner_id);
GRANT SELECT, INSERT, DELETE, UPDATE (issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes, tokens, expires_at, version,
    connected_by, connected_at, refreshed_at) ON connectors.connections TO aiyori_app;
GRANT SELECT, UPDATE (tokens, expires_at, version, refreshed_at) ON connectors.connections TO aiyori_work;

-- The freeze of the old tables (see the top): every write there fails,
-- naming where connectors are now.
-- +goose StatementBegin
CREATE FUNCTION connectors.old_tables_are_frozen() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    RAISE EXCEPTION '%.% is frozen: connectors moved to the connectors module', TG_TABLE_SCHEMA, TG_TABLE_NAME
        USING ERRCODE = 'read_only_sql_transaction';
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION connectors.old_tables_are_frozen() FROM PUBLIC;

-- +goose StatementBegin
DO $$
BEGIN
    IF to_regclass('assistant.connector_servers') IS NULL THEN
        RETURN;
    END IF;
    -- Locked first: the lock waits for the writes under way and holds off
    -- new ones, so the copy reads every row the release before wrote.
    SET LOCAL lock_timeout = '5s';
    LOCK TABLE assistant.connector_servers, assistant.connectors, assistant.connector_connections IN SHARE ROW EXCLUSIVE MODE;
    INSERT INTO connectors.servers (id, name, title, description, url, kind, auth, client_id, scopes, channels_use_organization, created_by, created_at)
    SELECT id, name, title, description, url, protocol, auth, client_id, scopes, channels_use_organization, created_by, created_at
    FROM assistant.connector_servers;
    INSERT INTO connectors.connectors (id, server_id, scope, owner_id, created_by, created_at, import_state, import_count, import_problem, imported_at)
    SELECT id, server_id, scope, owner_id, created_by, created_at, import_state, import_count, import_problem, imported_at
    FROM assistant.connectors;
    INSERT INTO connectors.connections (id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes,
        tokens, expires_at, version, connected_by, connected_at, refreshed_at)
    SELECT id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes,
        tokens, expires_at, version, connected_by, connected_at, refreshed_at
    FROM assistant.connector_connections;
    -- The old copies of the tokens and credentials go: the release before
    -- opens nothing there, so a connection revoked here is usable nowhere.
    UPDATE assistant.connector_connections SET tokens = ''::bytea, expires_at = NULL;
    -- Then frozen.
    CREATE TRIGGER connector_servers_frozen BEFORE INSERT OR UPDATE OR DELETE OR TRUNCATE ON assistant.connector_servers
        FOR EACH STATEMENT EXECUTE FUNCTION connectors.old_tables_are_frozen();
    CREATE TRIGGER connectors_frozen BEFORE INSERT OR UPDATE OR DELETE OR TRUNCATE ON assistant.connectors
        FOR EACH STATEMENT EXECUTE FUNCTION connectors.old_tables_are_frozen();
    CREATE TRIGGER connector_connections_frozen BEFORE INSERT OR UPDATE OR DELETE OR TRUNCATE ON assistant.connector_connections
        FOR EACH STATEMENT EXECUTE FUNCTION connectors.old_tables_are_frozen();
END
$$;
-- +goose StatementEnd

-- A skill's source connector is a row of connectors.connectors now, so
-- its foreign key to assistant.connectors goes. It goes here, in the
-- transaction that froze that table, so the release before never deletes
-- a connector (and with the cascade its skills) while the key is gone; the
-- assistant module hears connector.removed instead. IF EXISTS: test
-- hosts dropped it in the assistant module's migration 00010 before.
ALTER TABLE assistant.skills DROP CONSTRAINT IF EXISTS skills_source_connector_id_fkey;
