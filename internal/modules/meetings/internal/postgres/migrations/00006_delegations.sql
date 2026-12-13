-- The organization's own connection at a tool (V2-6): Google's
-- domain-wide delegation, a service account of the organization that its
-- Google Workspace admin authorized, which acts as any person of the
-- domain. The private key is sealed under SECRETS_KEK, bound to the tool
-- and the account; access names what Aiyori uses it for. It goes with
-- the tool's app.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE meetings.delegations (
    tool         text PRIMARY KEY REFERENCES meetings.apps (tool) ON DELETE CASCADE,
    client_email text NOT NULL,
    client_id    text NOT NULL,
    key_id       text NOT NULL,
    sealed       bytea NOT NULL,
    access       text[] NOT NULL,
    admin_email  text CHECK (length(admin_email) BETWEEN 3 AND 254),
    updated_by   uuid NOT NULL,
    updated_at   timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE ON meetings.delegations TO aiyori_app;
GRANT UPDATE (client_email, client_id, key_id, sealed, access, admin_email, updated_by, updated_at) ON meetings.delegations TO aiyori_app;
