-- widens: account_notices_kind_check admits oauth_consented, oauth_scopes_added, owner_access_requested, owner_access_standing, oauth_client_registered and oauth_client_changed, the mails a person gets when an MCP tool was connected to their service account or given more scopes, when it asks to read with their memberships or may do so until its grant ends, and an admin when a client was registered in advance or changed; every row an earlier release wrote passes it, and after a rollback the release before, which has no text for such a notice, mails one still pending without subject or text
--
-- OAuth sign-in of MCP clients (docs/explanation/mcp-oauth.md). Aiyori is the authorization
-- server of /api/v1/mcp; a grant is a row of identity.api_keys, so every
-- rule of a key holds for it.
--
-- oauth_clients: the clients, by source: registered in advance by an
-- admin, read from the Client ID Metadata Document its id names
-- (metadata, refetched when fetched_at is old), or registered by itself
-- (dynamic). One that is not registered in advance and nobody granted
-- (granted_at NULL) is deleted after 24 hours. secret_hash is the SHA-256
-- of a confidential client's secret. Deleting a client registered in
-- advance ends its grants and sets deleted_at; the row stays for them.
--
-- api_keys.client_id names the client of a grant; NULL for an API key. A
-- grant's secret_hash is random: no key token matches it, so the release
-- before lists it as a key and authenticates nothing with it. Consent
-- may add scopes to a grant (UPDATE scopes); nothing ever removes one.
-- owner_message_yes: the owner chose at consent that their own message
-- to the tool is their yes to reading for them.
--
-- oauth_requests: an authorization request on its way through consent,
-- then its code, for the person whose browser started it (user_id): a
-- link to it consents for nobody else. 10 minutes, and the code once.
--
-- oauth_tokens: access and refresh tokens as SHA-256 hashes. A refresh
-- token used (used_at) stays until it is over, so its second use is seen:
-- within a minute it gets successor, the answer sealed with a key only
-- that refresh token gives; later it ends the grant.
--
-- oauth_owner_access: a connected tool reading with its owner's
-- memberships through its handle (id, or message_id for a mention):
-- asked for by the tool (kind asked), or offered by the owner's message
-- to it (kind mention, state offered until the tool asks with it, ended
-- when the tool posts in channel_id).
--
-- workspace.mcp_oauth (off, on, hosts) with mcp_oauth_hosts, and
-- mcp_owner_reading. The release before reads none of it.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE identity.oauth_clients (
    id            text PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 512),
    source        text NOT NULL CHECK (source IN ('registered', 'metadata', 'dynamic')),
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    redirect_uris text[] NOT NULL CHECK (cardinality(redirect_uris) BETWEEN 1 AND 10),
    secret_hash   bytea CHECK (secret_hash IS NULL OR length(secret_hash) = 32),
    created_at    timestamptz NOT NULL,
    fetched_at    timestamptz NOT NULL,
    granted_at    timestamptz,
    deleted_at    timestamptz
);
CREATE INDEX oauth_clients_unclaimed ON identity.oauth_clients (created_at) WHERE source <> 'registered' AND granted_at IS NULL;
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.oauth_clients TO aiyori_app;

ALTER TABLE identity.api_keys ADD COLUMN client_id text;
ALTER TABLE identity.api_keys ADD CONSTRAINT api_keys_client_fkey
    FOREIGN KEY (client_id) REFERENCES identity.oauth_clients (id) NOT VALID;
ALTER TABLE identity.api_keys ADD COLUMN owner_message_yes boolean NOT NULL DEFAULT false;
GRANT UPDATE (scopes, owner_message_yes) ON identity.api_keys TO aiyori_app;

CREATE TABLE identity.oauth_requests (
    id             uuid PRIMARY KEY,
    client_id      text NOT NULL REFERENCES identity.oauth_clients (id) ON DELETE CASCADE,
    user_id        uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    redirect_uri   text NOT NULL,
    scopes         text[] NOT NULL,
    state          text,
    code_challenge text NOT NULL CHECK (length(code_challenge) BETWEEN 43 AND 128),
    created_at     timestamptz NOT NULL,
    expires_at     timestamptz NOT NULL,
    key_id         uuid REFERENCES identity.api_keys (id) ON DELETE CASCADE,
    code_hash      bytea UNIQUE CHECK (code_hash IS NULL OR length(code_hash) = 32),
    used_at        timestamptz
);
CREATE INDEX oauth_requests_expiry ON identity.oauth_requests (expires_at);
CREATE INDEX oauth_requests_key ON identity.oauth_requests (key_id) WHERE key_id IS NOT NULL;
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.oauth_requests TO aiyori_app;

CREATE TABLE identity.oauth_tokens (
    hash       bytea PRIMARY KEY CHECK (length(hash) = 32),
    key_id     uuid NOT NULL REFERENCES identity.api_keys (id) ON DELETE CASCADE,
    client_id  text NOT NULL,
    refresh    boolean NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    successor  bytea
);
CREATE INDEX oauth_tokens_key ON identity.oauth_tokens (key_id);
CREATE INDEX oauth_tokens_expiry ON identity.oauth_tokens (expires_at);
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.oauth_tokens TO aiyori_app;

CREATE TABLE identity.oauth_owner_access (
    id          uuid PRIMARY KEY,
    key_id      uuid NOT NULL REFERENCES identity.api_keys (id) ON DELETE CASCADE,
    owner_id    uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('asked', 'mention')),
    scopes      text[] NOT NULL CHECK (cardinality(scopes) > 0),
    channel_ids uuid[] CHECK (channel_ids IS NULL OR cardinality(channel_ids) BETWEEN 1 AND 50),
    reason      text CHECK (reason IS NULL OR length(reason) BETWEEN 1 AND 300),
    channel_id  uuid,
    message_id  uuid,
    state       text NOT NULL CHECK (state IN ('offered', 'waiting', 'granted', 'refused', 'ended')),
    created_at  timestamptz NOT NULL,
    decided_at  timestamptz,
    until       timestamptz
);
CREATE INDEX oauth_owner_access_key ON identity.oauth_owner_access (key_id, state);
CREATE INDEX oauth_owner_access_message ON identity.oauth_owner_access (key_id, message_id) WHERE message_id IS NOT NULL;
CREATE INDEX oauth_owner_access_owner ON identity.oauth_owner_access (owner_id, state);
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.oauth_owner_access TO aiyori_app;

ALTER TABLE identity.workspace ADD COLUMN mcp_oauth text NOT NULL DEFAULT 'on';
ALTER TABLE identity.workspace ADD CONSTRAINT workspace_mcp_oauth_check
    CHECK (mcp_oauth IN ('off', 'on', 'hosts')) NOT VALID;
ALTER TABLE identity.workspace ADD COLUMN mcp_oauth_hosts text[] NOT NULL DEFAULT '{}';
ALTER TABLE identity.workspace ADD COLUMN mcp_owner_reading boolean NOT NULL DEFAULT true;

ALTER TABLE identity.account_notices DROP CONSTRAINT account_notices_kind_check;
ALTER TABLE identity.account_notices ADD CONSTRAINT account_notices_kind_check
    CHECK (kind IN ('passkey_added', 'api_key_created', 'sign_on_linked', 'address_changed', 'sign_on_refused',
                    'oauth_consented', 'oauth_scopes_added', 'owner_access_requested',
                    'owner_access_standing', 'oauth_client_registered', 'oauth_client_changed')) NOT VALID;
