-- A person's own OAuth app at a built-in connector's provider (docs/explanation/connectors.md,
-- step 5): for an account the installation's app does not serve (a
-- Workspace of their own, a private Gmail). Its client secret is sealed
-- under SECRETS_KEK, bound to the app, its owner and client; the API never
-- answers it. A connection signed in with it has app 'own' and the app's
-- client_id, by which it finds the app again. own_apps is the admin's
-- switch whether people may use their own apps. The release before reads
-- neither; it refreshes an own app's connection with the installation's
-- client, which the provider refuses, so it fails closed.

-- +goose Up
CREATE TABLE connectors.apps (
    id uuid PRIMARY KEY,
    server_id uuid NOT NULL REFERENCES connectors.servers (id) ON DELETE CASCADE,
    owner_id uuid NOT NULL,
    client_id text NOT NULL CHECK (length(client_id) BETWEEN 1 AND 255),
    secret bytea NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    UNIQUE (owner_id, server_id, client_id)
);
GRANT SELECT, INSERT, DELETE ON connectors.apps TO aiyori_app;
GRANT UPDATE (secret, updated_at) ON connectors.apps TO aiyori_app;

ALTER TABLE connectors.servers ADD COLUMN own_apps boolean NOT NULL DEFAULT true;
GRANT UPDATE (own_apps) ON connectors.servers TO aiyori_app;
