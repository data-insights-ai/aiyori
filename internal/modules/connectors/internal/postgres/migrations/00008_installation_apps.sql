-- The installation's OAuth app at a built-in connector's provider, which
-- an admin registers there and sets up here (docs/explanation/connectors.md): Google's client
-- of the organization, set up under Administration → Google Workspace.
-- A person signs in with it unless they use an app of their own
-- (connectors.apps). Its client secret is sealed under SECRETS_KEK,
-- bound to the server and the client; the API never answers it. The
-- meetings module kept Google's client in meetings.apps before; the api
-- moves it here at start (00009 keeps that to once). The release before
-- reads neither this table nor the row's absence.

-- +goose Up
CREATE TABLE connectors.installation_apps (
    server_id uuid PRIMARY KEY REFERENCES connectors.servers (id) ON DELETE CASCADE,
    client_id text NOT NULL CHECK (length(client_id) BETWEEN 1 AND 255),
    secret bytea NOT NULL,
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE ON connectors.installation_apps TO aiyori_app;
GRANT UPDATE (client_id, secret, updated_by, updated_at) ON connectors.installation_apps TO aiyori_app;
