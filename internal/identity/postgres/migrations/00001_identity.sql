-- The identity module: accounts (people, service accounts, assistants),
-- their passkeys, invitations, sessions and API keys, profiles and
-- preferences, the workspace and its rules, single sign-on and
-- provisioning. Only the module's postgres package uses these tables;
-- other modules ask the identity service.

-- +goose Up
CREATE SCHEMA identity;
GRANT USAGE ON SCHEMA identity TO aiyori_app;

-- People have an address; service accounts and assistants have none, nor
-- passkeys or sessions, and act through API keys
-- (docs/adr/0009-api-keys-and-scopes.md). An assistant
-- (docs/explanation/assistants.md#who-pays) is owned by the organization
-- (owner_id NULL) or by one person and has avatar initials of its own;
-- its model and instructions are the assistant module's. A guest (docs/explanation/guests.md) reads and writes only in the channels it was invited to.
-- Deleting a person's account (docs/adr/0016-retention-and-personal-data.md)
-- leaves a row without address or name (deleted_at), so the ids in
-- messages, runs and audit entries point to an account that resolves to
-- nothing. An admin disables an account to take every access away. The
-- app login changes only what admins, owners and the erasure change.
CREATE TABLE identity.users (
    id              uuid PRIMARY KEY,
    email           text CHECK (email = lower(email) AND email LIKE '%_@_%'),
    display_name    text NOT NULL CHECK (length(display_name) BETWEEN 1 AND 100),
    role            text NOT NULL CHECK (role IN ('admin', 'member', 'guest')),
    -- The random WebAuthn user handle: authenticators store it, so it must
    -- not reveal the email or the id.
    webauthn_handle bytea NOT NULL UNIQUE CHECK (length(webauthn_handle) = 32),
    created_at      timestamptz NOT NULL,
    disabled_at     timestamptz,
    kind            text NOT NULL DEFAULT 'person' CHECK (kind IN ('person', 'service', 'assistant')),
    created_by      uuid REFERENCES identity.users (id) ON DELETE SET NULL,
    owner_id        uuid REFERENCES identity.users (id),
    initials        text CHECK (length(initials) BETWEEN 1 AND 2),
    deleted_at      timestamptz,
    CONSTRAINT users_email_for_people CHECK ((kind = 'person' AND deleted_at IS NULL) = (email IS NOT NULL)),
    CONSTRAINT users_owner_for_assistants CHECK (owner_id IS NULL OR kind = 'assistant'),
    CONSTRAINT users_initials_for_assistants CHECK ((kind = 'assistant') = (initials IS NOT NULL))
);
CREATE UNIQUE INDEX users_email ON identity.users (email);
CREATE INDEX users_owner ON identity.users (owner_id) WHERE owner_id IS NOT NULL;
-- People search the directory by the start of a name or of a word of it
-- (and admins by the start of an address) among thousands of accounts;
-- trigram indexes serve these LIKE patterns. pg_trgm lives in the schema
-- extensions (internal/app/migrations/database), to which the app login
-- gets no USAGE: it only runs LIKE, whose index the planner uses without
-- calling the functions.
CREATE INDEX users_name_search ON identity.users USING gin (lower(display_name) extensions.gin_trgm_ops);
CREATE INDEX users_email_search ON identity.users USING gin (email extensions.gin_trgm_ops);
GRANT SELECT, INSERT, UPDATE (disabled_at, display_name, initials, role, email, deleted_at, owner_id)
    ON identity.users TO aiyori_app;

CREATE TABLE identity.passkeys (
    id            uuid PRIMARY KEY,
    user_id       uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    credential_id bytea NOT NULL UNIQUE,
    -- go-webauthn's Credential (public key, sign count, flags, transports).
    credential    jsonb NOT NULL,
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    created_at    timestamptz NOT NULL,
    last_used_at  timestamptz
);
CREATE INDEX passkeys_user ON identity.passkeys (user_id);
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.passkeys TO aiyori_app;

-- An address has one pending invitation: an admin's new one for it
-- replaces the pending one, and demoting or disabling a person revokes
-- those they issued. admin_only says that issuing it needed an admin, so
-- it works only while its issuer is one. A guest's invitation names the
-- channels the guest joins on accepting and when the access ends.
CREATE TABLE identity.invites (
    id          uuid PRIMARY KEY,
    email       text NOT NULL CHECK (email = lower(email) AND email LIKE '%_@_%'),
    role        text NOT NULL CHECK (role IN ('admin', 'member', 'guest')),
    -- SHA-256 of the token in the link; the token itself is never stored.
    token_hash  bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_by  uuid REFERENCES identity.users (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL,
    accepted_at timestamptz,
    accepted_by uuid REFERENCES identity.users (id) ON DELETE SET NULL,
    revoked_at  timestamptz,
    admin_only  boolean NOT NULL DEFAULT true,
    -- Empty and NULL for every invitation but a guest's.
    channel_ids uuid[] NOT NULL DEFAULT '{}',
    guest_until timestamptz,
    CONSTRAINT invites_guest CHECK (
        (role = 'guest') = (guest_until IS NOT NULL)
        AND (role = 'guest') = (cardinality(channel_ids) BETWEEN 1 AND 20))
);
CREATE UNIQUE INDEX invites_pending ON identity.invites (lower(email)) WHERE accepted_at IS NULL AND revoked_at IS NULL;
CREATE INDEX invites_created_by ON identity.invites (created_by) WHERE accepted_at IS NULL AND revoked_at IS NULL;
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.invites TO aiyori_app;

-- The guests' rows, written when a guest accepts; the sweep reads them to
-- disable the account once its time is up.
CREATE TABLE identity.guests (
    user_id    uuid PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    invited_by uuid REFERENCES identity.users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX guests_expiry ON identity.guests (expires_at);
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.guests TO aiyori_app;

-- Single sign-on (docs/explanation/sign-on.md). A provider has a kind: oidc (any OpenID
-- Connect provider), google (Google Workspace), entra (Microsoft Entra ID,
-- one tenant) or saml (SAML 2.0), and lists the e-mail domains whose
-- verified addresses get a member account at their first sign-in. A saml
-- provider names the identity provider's entity ID as its issuer (any
-- absolute URI, not only https) and the service provider's entity ID as
-- its client_id. It keeps the identity provider's SSO URL (HTTP-Redirect)
-- and signing certificates (DER), the metadata URL they are fetched from
-- daily, if given, and the service provider's own signing key, generated
-- per provider and envelope-encrypted with SECRETS_KEK, with its
-- certificate. It is made in two steps: first with its own key alone, an
-- empty issuer and no identity provider, so the identity provider can be
-- told Aiyori's entity ID; it signs nobody in until its metadata comes.
-- verifies_addresses is the admin's word that the identity provider
-- verifies the addresses it sends; without it none counts as verified.
CREATE TABLE identity.sign_on_providers (
    id                 uuid PRIMARY KEY,
    name               text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    issuer             text NOT NULL,
    client_id          text NOT NULL CHECK (length(client_id) BETWEEN 1 AND 512),
    -- The client secret, envelope-encrypted with SECRETS_KEK and bound to
    -- id; NULL for a public client.
    client_secret      bytea CHECK (length(client_secret) <= 4096),
    created_at         timestamptz NOT NULL,
    updated_at         timestamptz NOT NULL,
    kind               text NOT NULL DEFAULT 'oidc' CHECK (kind IN ('oidc', 'google', 'entra', 'saml')),
    -- Entra's tenant, whose ID tokens alone it accepts; NULL for the
    -- other kinds.
    tenant_id          uuid,
    sign_up_domains    text[] NOT NULL DEFAULT '{}' CHECK (cardinality(sign_up_domains) <= 50),
    saml_sso_url       text CHECK (saml_sso_url LIKE 'https://%' AND length(saml_sso_url) <= 2048),
    saml_certificates  bytea[] CHECK (cardinality(saml_certificates) BETWEEN 1 AND 4),
    saml_metadata_url  text CHECK (saml_metadata_url LIKE 'https://%' AND length(saml_metadata_url) <= 2048),
    sp_key             bytea CHECK (length(sp_key) <= 8192),
    sp_certificate     bytea CHECK (length(sp_certificate) <= 8192),
    verifies_addresses boolean NOT NULL DEFAULT false,
    UNIQUE (issuer, client_id),
    CONSTRAINT sign_on_providers_issuer_check CHECK (length(issuer) <= 2048
        AND (issuer LIKE 'https://%' OR kind = 'saml' AND (issuer = '' OR issuer ~ '^[A-Za-z][A-Za-z0-9+.-]*:\S+$'))),
    CONSTRAINT sign_on_providers_tenant CHECK ((kind = 'entra') = (tenant_id IS NOT NULL)),
    CONSTRAINT sign_on_providers_saml CHECK (CASE WHEN kind = 'saml'
        THEN sp_key IS NOT NULL AND sp_certificate IS NOT NULL
            AND (saml_sso_url IS NULL) = (saml_certificates IS NULL) AND (saml_sso_url IS NULL) = (issuer = '')
        ELSE saml_sso_url IS NULL AND saml_certificates IS NULL AND saml_metadata_url IS NULL AND sp_key IS NULL AND sp_certificate IS NULL END)
);
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.sign_on_providers TO aiyori_app;

-- A link names its provider: a person is found by the provider that
-- answered and its subject, so another provider at the same issuer (a
-- SAML entity ID that names an OpenID Connect issuer, say) cannot resolve
-- its links, and a removed provider's links go with it.
CREATE TABLE identity.sign_on_links (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES identity.users (id),
    subject      text NOT NULL CHECK (length(subject) BETWEEN 1 AND 255),
    created_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    provider_id  uuid NOT NULL REFERENCES identity.sign_on_providers (id) ON DELETE CASCADE
);
CREATE INDEX sign_on_links_user ON identity.sign_on_links (user_id);
CREATE UNIQUE INDEX sign_on_links_provider_subject ON identity.sign_on_links (provider_id, subject);
GRANT SELECT, INSERT, DELETE, UPDATE (last_used_at) ON identity.sign_on_links TO aiyori_app;

-- A session remembers what started it: the passkey, or the sign-on
-- provider, its link and the provider's session (sid, as its SHA-256 in
-- hex, so any length fits). Removing the passkey (a lost device), the
-- link or the provider ends the sessions it started and only those, and
-- the provider's back-channel logout ends its own (docs/explanation/sign-on.md). Each is
-- NULL for a session the other way started.
CREATE TABLE identity.sessions (
    id                  uuid PRIMARY KEY,
    -- SHA-256 of the cookie's token; the token itself is never stored.
    token_hash          bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    user_id             uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    user_agent          text NOT NULL,
    created_at          timestamptz NOT NULL,
    last_seen_at        timestamptz NOT NULL,
    expires_at          timestamptz NOT NULL,
    revoked_at          timestamptz,
    sign_on_provider_id uuid REFERENCES identity.sign_on_providers (id) ON DELETE SET NULL,
    sign_on_link_id     uuid REFERENCES identity.sign_on_links (id) ON DELETE SET NULL,
    sign_on_sid_hash    text CHECK (sign_on_sid_hash ~ '^[0-9a-f]{64}$'),
    passkey_id          uuid REFERENCES identity.passkeys (id) ON DELETE SET NULL
);
CREATE INDEX sessions_user ON identity.sessions (user_id);
CREATE INDEX sessions_sign_on_provider ON identity.sessions (sign_on_provider_id) WHERE sign_on_provider_id IS NOT NULL;
CREATE INDEX sessions_sign_on_link ON identity.sessions (sign_on_link_id) WHERE sign_on_link_id IS NOT NULL;
CREATE INDEX sessions_passkey ON identity.sessions (passkey_id) WHERE passkey_id IS NOT NULL;
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.sessions TO aiyori_app;

-- An API key can be limited to channels (ADR 0009): it then reaches only
-- those, beside its scopes; NULL reaches every channel its account
-- reaches. Scopes and channels never change: the app login may update
-- only when a key was last used and its revocation. A skill's script
-- reads Aiyori through a key made for its one run, with the person's yes
-- (docs/explanation/agent-tools.md): run_id names that run of assistant.sandbox_runs (no foreign
-- key across schemas). Such a key is deleted when its run ends, and the
-- api's sweep deletes those whose time ended, so a crashed run leaves
-- none.
CREATE TABLE identity.api_keys (
    -- The public part of the token (omk_<id>_<secret>), a UUIDv7.
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    -- SHA-256 of the secret part; the secret is shown once and not stored.
    secret_hash  bytea NOT NULL CHECK (length(secret_hash) = 32),
    scopes       text[] NOT NULL CHECK (cardinality(scopes) > 0),
    created_by   uuid REFERENCES identity.users (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    revoked_at   timestamptz,
    channel_ids  uuid[] CHECK (channel_ids IS NULL OR cardinality(channel_ids) BETWEEN 1 AND 50),
    run_id       uuid UNIQUE
);
CREATE INDEX api_keys_user ON identity.api_keys (user_id);
CREATE INDEX api_keys_run_expiry ON identity.api_keys (expires_at) WHERE run_id IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (last_used_at, revoked_at) ON identity.api_keys TO aiyori_app;

-- Every account has a profile beside its name: title, pronouns, time zone,
-- the contact details it chooses to show, and the version of its avatar,
-- whose images are in the blob store (internal/identity/avatar.go). A row
-- exists once the account changed something.
CREATE TABLE identity.profiles (
    user_id        uuid PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    title          text NOT NULL DEFAULT '' CHECK (length(title) <= 100),
    pronouns       text NOT NULL DEFAULT '' CHECK (length(pronouns) <= 40),
    -- An IANA name such as Europe/Vienna, or empty.
    time_zone      text NOT NULL DEFAULT '' CHECK (length(time_zone) <= 64),
    phone          text NOT NULL DEFAULT '' CHECK (length(phone) <= 40),
    email_visible  boolean NOT NULL DEFAULT false,
    -- Changes with every upload, so a URL naming it may be cached for good.
    avatar_version uuid,
    updated_at     timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.profiles TO aiyori_app;

-- A person's preferences for the apps (theme, density, language, time
-- format, the composer's send key), one row once they change one; until
-- then the service returns the defaults.
CREATE TABLE identity.preferences (
    user_id     uuid PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    theme       text NOT NULL CHECK (theme IN ('auto', 'light', 'dark')),
    density     text NOT NULL CHECK (density IN ('comfortable', 'compact')),
    language    text NOT NULL CHECK (language IN ('auto', 'en', 'de', 'es')),
    time_format text NOT NULL CHECK (time_format IN ('auto', 'h12', 'h24')),
    send_key    text NOT NULL CHECK (send_key IN ('enter', 'modEnter')),
    updated_at  timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.preferences TO aiyori_app;

-- The workspace: its name, logo, default language and time zone, and the
-- rules the modules enforce (who creates channels, groups, emoji and
-- invitations, who may notify a whole channel, the edit and delete
-- windows, upload limits, single sign-on only, link previews
-- (docs/explanation/shared-channels.md)). One row; admins
-- change it through the API.
CREATE TABLE identity.workspace (
    -- Always true: the table has one row.
    id                    boolean PRIMARY KEY DEFAULT true CHECK (id),
    name                  text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    default_language      text NOT NULL CHECK (default_language IN ('en', 'de', 'es')),
    time_zone             text NOT NULL CHECK (length(time_zone) BETWEEN 1 AND 64),
    channel_creation      text NOT NULL CHECK (channel_creation IN ('everyone', 'admins')),
    invitations           text NOT NULL CHECK (invitations IN ('everyone', 'admins')),
    -- The largest channel whose members may notify all of it; owners and
    -- admins may in any channel. 0: owners and admins only.
    notify_all_members    integer NOT NULL DEFAULT 20 CHECK (notify_all_members BETWEEN 0 AND 100000),
    -- 0: no limit.
    edit_window_minutes   integer NOT NULL CHECK (edit_window_minutes BETWEEN 0 AND 525600),
    delete_window_minutes integer NOT NULL CHECK (delete_window_minutes BETWEEN 0 AND 525600),
    -- 0: the server's bound. The service never stores more than it.
    max_upload_size       bigint NOT NULL DEFAULT 0 CHECK (max_upload_size >= 0),
    max_attachments       integer NOT NULL DEFAULT 0 CHECK (max_attachments >= 0),
    -- A PNG of at most 256 × 256 pixels, re-encoded by the service.
    logo                  bytea CHECK (length(logo) <= 1048576),
    logo_updated_at       timestamptz CHECK ((logo IS NULL) = (logo_updated_at IS NULL)),
    updated_at            timestamptz NOT NULL,
    -- Only admins sign in or register with a passkey.
    sso_only              boolean NOT NULL DEFAULT false,
    group_creation        text NOT NULL DEFAULT 'admins' CHECK (group_creation IN ('everyone', 'admins')),
    emoji_creation        text NOT NULL DEFAULT 'everyone' CHECK (emoji_creation IN ('everyone', 'admins')),
    link_previews         boolean NOT NULL DEFAULT true
);
INSERT INTO identity.workspace (name, default_language, time_zone, channel_creation, invitations,
                                edit_window_minutes, delete_window_minutes, updated_at)
VALUES ('Aiyori', 'en', 'UTC', 'everyone', 'admins', 0, 0, now());
GRANT SELECT, UPDATE ON identity.workspace TO aiyori_app;

-- The work role reads accounts, as the assistant it answers for: who is
-- enabled, their kind, their names and profiles for the conversation it
-- sends. It reads them through identity.accounts, which leaves out the
-- address, the WebAuthn handle and erased accounts, and no session, API
-- key, passkey, invitation or sign-on provider.
CREATE VIEW identity.accounts AS
SELECT id, kind, display_name, initials, role, owner_id, created_by, created_at, disabled_at FROM identity.users
WHERE deleted_at IS NULL;
GRANT USAGE ON SCHEMA identity TO aiyori_work;
GRANT SELECT ON identity.accounts, identity.profiles TO aiyori_work;

-- The accounts of a demo instance (DEMO_MODE, deploy/OPERATIONS.md): the
-- fixed personas who author the seed, which nothing public signs in as,
-- and the one-time visitor accounts, one per visit. The api refuses to
-- start outside demo mode while any row exists, so a demo database never
-- runs as a workspace. The app login lists and adds rows; a visitor's
-- account goes through forget_demo_visitor once its erasure has run.
CREATE TABLE identity.demo_accounts (
    user_id    uuid PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('persona', 'visitor')),
    created_at timestamptz NOT NULL
);
CREATE INDEX demo_accounts_visitors ON identity.demo_accounts (created_at) WHERE kind = 'visitor';
GRANT SELECT, INSERT ON identity.demo_accounts TO aiyori_app;

-- forget_demo_visitor removes an erased visitor's account and what still
-- points at it: its sign-on links and the assistants it owned. It runs as
-- the schema owner, because the app login may not delete accounts, and it
-- removes nothing but an erased (deleted_at) visitor, so the app login
-- gains no way to delete a workspace's account.
-- +goose StatementBegin
CREATE FUNCTION identity.forget_demo_visitor(visitor uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM identity.demo_accounts d JOIN identity.users u ON u.id = d.user_id
        WHERE d.user_id = visitor AND d.kind = 'visitor' AND u.deleted_at IS NOT NULL
    ) THEN
        RETURN;
    END IF;
    DELETE FROM identity.sign_on_links WHERE user_id = visitor;
    UPDATE identity.users SET owner_id = NULL WHERE owner_id = visitor;
    DELETE FROM identity.users WHERE id = visitor;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION identity.forget_demo_visitor(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.forget_demo_visitor(uuid) TO aiyori_app;

-- Emergency accounts (docs/explanation/sign-on.md): the one or two admins who keep their
-- passkeys under "SSO only", so a broken provider locks nobody out. A
-- demoted or erased admin leaves the list; a disabled one stays on it but
-- does not count until enabled.
CREATE TABLE identity.emergency_accounts (
    user_id    uuid PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE ON identity.emergency_accounts TO aiyori_app;

-- Provisioning (docs/explanation/provisioning.md): an identity provider creates, changes and
-- deactivates accounts over SCIM. provisioning_accounts binds the service
-- account whose key the provider calls with to its sign-on provider, one
-- each; managed_accounts marks the people a provider manages, by its id
-- for them (SCIM's externalId, the subject of their link). Both go with
-- their provider.
CREATE TABLE identity.provisioning_accounts (
    account_id  uuid PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    provider_id uuid NOT NULL UNIQUE REFERENCES identity.sign_on_providers (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL,
    -- The last request the provider made, and the last one refused: when,
    -- and its status and detail (no personal data: names of fields only),
    -- which the admins see as the connection's state.
    last_sync_at   timestamptz,
    last_error_at  timestamptz,
    last_error     text CHECK (length(last_error) <= 500)
);
GRANT SELECT, INSERT, DELETE, UPDATE (last_sync_at, last_error_at, last_error) ON identity.provisioning_accounts TO aiyori_app;

CREATE TABLE identity.managed_accounts (
    user_id     uuid PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    provider_id uuid NOT NULL REFERENCES identity.sign_on_providers (id) ON DELETE CASCADE,
    external_id text NOT NULL CHECK (length(external_id) BETWEEN 1 AND 255),
    -- disabled_by_provider: the provider disabled the account, so it may
    -- enable it again; an admin's disabling it may not undo.
    disabled_by_provider boolean NOT NULL DEFAULT false,
    -- removed_at: the provider deleted it; the account is disabled and no
    -- longer one of the provider's resources.
    removed_at  timestamptz,
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    UNIQUE (provider_id, external_id)
);
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.managed_accounts TO aiyori_app;
