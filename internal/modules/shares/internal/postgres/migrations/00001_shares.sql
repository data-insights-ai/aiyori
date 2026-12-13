-- The shares module (docs/adr/0018-feature-modules.md): shared channels
-- (docs/adr/0017-shared-channels-and-link-previews.md), a channel of this
-- workspace linked with one of another Aiyori workspace. The side that
-- invites keeps the code's hash until the other side connects, and a salt
-- its signing secret is derived from (INTEGRATION_KEY); the side that
-- connects keeps that secret sealed under SECRETS_KEK. Neither keeps a
-- secret in the clear. The other workspace's messages are posted by the
-- share's own service account. Channel and account ids belong to chat and
-- identity; they are not foreign keys across schemas.

-- +goose Up
CREATE SCHEMA shares;
GRANT USAGE ON SCHEMA shares TO aiyori_app;

CREATE TABLE shares.shares (
    id            uuid PRIMARY KEY,
    -- A channel is shared with one other workspace at most.
    channel_id    uuid NOT NULL UNIQUE,
    state         text NOT NULL CHECK (state IN ('invited', 'active')),
    -- The account the other workspace's messages are posted as; set when
    -- the share connects.
    account_id    uuid,
    -- The invitation code as SHA-256, and when it expires; while invited.
    code_hash     bytea CHECK (octet_length(code_hash) = 32),
    expires_at    timestamptz,
    -- The inviting side derives the signing secret from this salt; the
    -- connecting side keeps it sealed.
    secret_salt   bytea CHECK (octet_length(secret_salt) = 16),
    sealed_secret bytea CHECK (octet_length(sealed_secret) <= 256),
    -- The other side: its address, its share's id and its workspace's name.
    peer_url      text CHECK (char_length(peer_url) <= 2048),
    peer_share_id uuid,
    peer_name     text CHECK (char_length(peer_name) <= 80),
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL,
    connected_at  timestamptz,
    CHECK ((state = 'invited') = (code_hash IS NOT NULL)),
    CHECK ((state = 'active') = (account_id IS NOT NULL AND peer_url IS NOT NULL AND peer_share_id IS NOT NULL)),
    CHECK ((secret_salt IS NULL) <> (sealed_secret IS NULL))
);
CREATE INDEX shares_account ON shares.shares (account_id) WHERE account_id IS NOT NULL;
GRANT SELECT, INSERT, DELETE,
    UPDATE (state, account_id, code_hash, expires_at, peer_url, peer_share_id, peer_name, connected_at)
    ON shares.shares TO aiyori_app;

-- What is to be sent to the other side, and the log of what was: a
-- message to relay (its current state is read when it is sent), or an
-- author removed here. A change while one is pending makes it due again
-- and ends its lease, so the newest state goes out. No content.
CREATE TABLE shares.deliveries (
    id              uuid PRIMARY KEY,
    share_id        uuid NOT NULL REFERENCES shares.shares (id) ON DELETE CASCADE,
    kind            text NOT NULL CHECK (kind IN ('message', 'author')),
    subject_id      uuid NOT NULL,
    status          text NOT NULL CHECK (status IN ('pending', 'delivered', 'failed', 'skipped')),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    status_code     integer,
    error           text CHECK (char_length(error) <= 200),
    next_attempt_at timestamptz,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    CHECK ((status = 'pending') = (next_attempt_at IS NOT NULL))
);
CREATE UNIQUE INDEX deliveries_pending ON shares.deliveries (share_id, kind, subject_id) WHERE status = 'pending';
CREATE INDEX deliveries_due ON shares.deliveries (next_attempt_at) WHERE status = 'pending';
CREATE INDEX deliveries_age ON shares.deliveries (created_at);
GRANT SELECT, INSERT, DELETE, UPDATE (status, attempts, status_code, error, next_attempt_at, updated_at)
    ON shares.deliveries TO aiyori_app;

-- The ids of the events the other side sent, each taken once, so a
-- replayed request within the signature's window does nothing. Kept
-- twice that window; ids only.
CREATE TABLE shares.receipts (
    share_id    uuid NOT NULL REFERENCES shares.shares (id) ON DELETE CASCADE,
    event_id    uuid NOT NULL,
    received_at timestamptz NOT NULL,
    PRIMARY KEY (share_id, event_id)
);
CREATE INDEX receipts_age ON shares.receipts (received_at);
GRANT SELECT, INSERT, DELETE ON shares.receipts TO aiyori_app;
