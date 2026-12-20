-- contract: v0.1.23 the kind and url checks of a server are replaced by wider ones that admit builtin, and a connection's unique key gains its account; nothing is removed, and the release before reads no table of the schema connectors, so a rollback does not touch them
-- A connection is an account at a connector (docs/explanation/connectors.md): account is the
-- address the provider confirms (Google's ID token), empty for a remote
-- server, which confirms none, so a side holds one connection to it; app
-- is the OAuth app it signed in with, the organization's or the person's
-- own; accesses are what the person granted at consent. A side may hold
-- several connections to a connector, one per account. A built-in
-- connector is a provider compiled into Aiyori (kind builtin), without a
-- URL; accesses are what the catalog offers of it.

-- +goose Up
ALTER TABLE connectors.servers
    DROP CONSTRAINT servers_kind_check,
    DROP CONSTRAINT servers_url_check,
    ADD CONSTRAINT servers_kind_check CHECK (kind IN ('mcp', 'a2a', 'builtin')),
    ADD CONSTRAINT servers_url_check CHECK (length(url) <= 2048 AND (kind = 'builtin' OR length(url) >= 1)),
    ADD COLUMN accesses text[] NOT NULL DEFAULT '{}';

ALTER TABLE connectors.connections
    ADD COLUMN account text NOT NULL DEFAULT '' CHECK (length(account) <= 320),
    ADD COLUMN app text NOT NULL DEFAULT 'organization' CHECK (app IN ('organization', 'own')),
    ADD COLUMN accesses text[] NOT NULL DEFAULT '{}',
    DROP CONSTRAINT connections_server_id_side_owner_id_key,
    ADD CONSTRAINT connections_account_key UNIQUE NULLS NOT DISTINCT (server_id, side, owner_id, account);

GRANT UPDATE (app, accesses) ON connectors.connections TO aiyori_app;
