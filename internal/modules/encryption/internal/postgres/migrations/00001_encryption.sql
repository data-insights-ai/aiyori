-- The encryption module (docs/adr/0006-end-to-end-encryption.md): the
-- MLS delivery and authentication service. Every key and message here is
-- opaque bytes the browser made; the server holds no private key and no
-- text. User and channel ids are identity's and chat's, without foreign
-- keys across schemas.

-- +goose Up
CREATE SCHEMA encryption;
GRANT USAGE ON SCHEMA encryption TO aiyori_app;

-- A person's identity key (Ed25519, public half), which certifies their
-- devices, and their backup key wrapped by their recovery code. A reset
-- replaces the row. generation counts the backup keys: renewing the code
-- or dropping a passkey makes a new one, under which the browser stores
-- the entries again. renewal is the renewal a browser session started:
-- only it writes entries of the next generation and switches to it.
CREATE TABLE encryption.keys (
    user_id             uuid PRIMARY KEY,
    identity_key        bytea NOT NULL CHECK (octet_length(identity_key) = 32),
    recovery            bytea NOT NULL CHECK (octet_length(recovery) BETWEEN 1 AND 512),
    generation          bigint NOT NULL CHECK (generation >= 1),
    updated_at          timestamptz NOT NULL,
    recovery_updated_at timestamptz NOT NULL,
    renewal             uuid
);
GRANT SELECT, INSERT, DELETE, UPDATE (identity_key, recovery, generation, updated_at, recovery_updated_at, renewal) ON encryption.keys TO aiyori_app;

-- The backup key wrapped by a key from a passkey's PRF output.
CREATE TABLE encryption.passkeys (
    user_id       uuid NOT NULL REFERENCES encryption.keys (user_id) ON DELETE CASCADE,
    credential_id bytea NOT NULL CHECK (octet_length(credential_id) BETWEEN 1 AND 1023),
    wrapped       bytea NOT NULL CHECK (octet_length(wrapped) BETWEEN 1 AND 512),
    name          text NOT NULL DEFAULT '' CHECK (char_length(name) <= 100),
    created_at    timestamptz NOT NULL,
    PRIMARY KEY (user_id, credential_id)
);
GRANT SELECT, INSERT, DELETE, UPDATE (wrapped, name, created_at) ON encryption.passkeys TO aiyori_app;

-- The backup's entries, encrypted with the backup key of their
-- generation; a UUIDv7 orders them. dedupe is a keyed hash the browser
-- makes of what an entry holds, so a second device does not store it again.
CREATE TABLE encryption.entries (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL,
    generation bigint NOT NULL CHECK (generation >= 1),
    dedupe     bytea NOT NULL CHECK (octet_length(dedupe) = 32),
    data       bytea NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 262144),
    created_at timestamptz NOT NULL,
    UNIQUE (user_id, generation, dedupe)
);
CREATE INDEX entries_user ON encryption.entries (user_id, id);
GRANT SELECT, INSERT, DELETE ON encryption.entries TO aiyori_app;

-- A person's devices, each with its MLS signature key certified by the
-- identity key. A revoked device stays, so a group's seat names it until
-- a commit removes it; revocation is the identity key's signature that
-- revoked it, which members' browsers check; an erased person's devices
-- lose their name.
CREATE TABLE encryption.devices (
    id            uuid PRIMARY KEY,
    user_id       uuid NOT NULL,
    name          text NOT NULL CHECK (char_length(name) <= 80),
    signature_key bytea NOT NULL UNIQUE CHECK (octet_length(signature_key) = 32),
    certificate   bytea NOT NULL CHECK (octet_length(certificate) = 64),
    created_at    timestamptz NOT NULL,
    revoked_at    timestamptz,
    revocation    bytea CHECK (octet_length(revocation) = 64)
);
CREATE INDEX devices_user ON encryption.devices (user_id) WHERE revoked_at IS NULL;
GRANT SELECT, INSERT, UPDATE (name, revoked_at, revocation) ON encryption.devices TO aiyori_app;

-- KeyPackages to add a device by, each handed out once; the device's
-- last-resort one (RFC 9420 section 16.8) only when none other is left,
-- and kept.
CREATE TABLE encryption.key_packages (
    id          uuid PRIMARY KEY,
    device_id   uuid NOT NULL REFERENCES encryption.devices (id),
    data        bytea NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 16384),
    last_resort boolean NOT NULL,
    created_at  timestamptz NOT NULL
);
CREATE INDEX key_packages_device ON encryption.key_packages (device_id, id);
CREATE UNIQUE INDEX key_packages_last_resort ON encryption.key_packages (device_id) WHERE last_resort;
GRANT SELECT, INSERT, DELETE ON encryption.key_packages TO aiyori_app;

-- A channel's group: its generation, current epoch and that epoch's
-- GroupInfo. A member's reset starts the next generation, a new MLS group
-- (started_by, started_at); initial_group_info is the GroupInfo the
-- generation started with, which a skip back to epoch 0 restores.
CREATE TABLE encryption.groups (
    channel_id         uuid PRIMARY KEY,
    generation         integer NOT NULL CHECK (generation >= 0),
    epoch              bigint NOT NULL CHECK (epoch >= 0),
    group_info         bytea NOT NULL CHECK (octet_length(group_info) BETWEEN 1 AND 1048576),
    initial_group_info bytea NOT NULL CHECK (octet_length(initial_group_info) BETWEEN 1 AND 1048576),
    started_by         uuid,
    started_at         timestamptz NOT NULL,
    updated_at         timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (generation, epoch, group_info, initial_group_info, started_by, started_at, updated_at) ON encryption.groups TO aiyori_app;

-- The devices in a group, as the committers named them.
CREATE TABLE encryption.seats (
    channel_id uuid NOT NULL REFERENCES encryption.groups (channel_id),
    device_id  uuid NOT NULL REFERENCES encryption.devices (id),
    PRIMARY KEY (channel_id, device_id)
);
CREATE INDEX seats_device ON encryption.seats (device_id);
GRANT SELECT, INSERT, DELETE ON encryption.seats TO aiyori_app;

-- The commits of the current generation and of the one a reset left (kept
-- for groups.KeptGeneration after the reset, until the next one), in their
-- order: one per epoch of a generation, made from it, by user_id's
-- device_id, with the GroupInfo of the epoch it leads to and the devices
-- it seated and unseated, which a skip reverses (added is empty for a
-- seated device's external rejoin).
CREATE TABLE encryption.commits (
    channel_id uuid NOT NULL REFERENCES encryption.groups (channel_id),
    generation integer NOT NULL CHECK (generation >= 0),
    epoch      bigint NOT NULL CHECK (epoch >= 0),
    user_id    uuid NOT NULL,
    device_id  uuid NOT NULL REFERENCES encryption.devices (id),
    data       bytea NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 1048576),
    group_info bytea NOT NULL CHECK (octet_length(group_info) BETWEEN 1 AND 1048576),
    added      uuid[] NOT NULL,
    removed    uuid[] NOT NULL,
    external   boolean NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (channel_id, generation, epoch)
);
GRANT SELECT, INSERT, DELETE ON encryption.commits TO aiyori_app;

-- Commits members' browsers could not apply and skipped: the commit's
-- poster (user_id, device_id) and the member whose report completed the
-- quorum. Kept across
-- generations, they bound how often a poster commits (groups.MaxSkips).
CREATE TABLE encryption.skipped (
    id                 uuid PRIMARY KEY,
    channel_id         uuid NOT NULL REFERENCES encryption.groups (channel_id),
    generation         integer NOT NULL CHECK (generation >= 0),
    epoch              bigint NOT NULL CHECK (epoch >= 0),
    user_id            uuid NOT NULL,
    device_id          uuid NOT NULL REFERENCES encryption.devices (id),
    reported_by        uuid NOT NULL,
    reported_by_device uuid NOT NULL REFERENCES encryption.devices (id),
    created_at         timestamptz NOT NULL
);
CREATE INDEX skipped_generation ON encryption.skipped (channel_id, generation, created_at DESC);
CREATE INDEX skipped_poster ON encryption.skipped (channel_id, user_id, created_at);
GRANT SELECT, INSERT ON encryption.skipped TO aiyori_app;

-- Members' reports of a commit of the current generation their browser
-- could not apply, one per reporting member: the commit is skipped once
-- enough members other than its poster (user_id) report it, and its
-- reports go with it.
CREATE TABLE encryption.reports (
    channel_id         uuid NOT NULL REFERENCES encryption.groups (channel_id),
    generation         integer NOT NULL CHECK (generation >= 0),
    epoch              bigint NOT NULL CHECK (epoch >= 0),
    user_id            uuid NOT NULL,
    device_id          uuid NOT NULL REFERENCES encryption.devices (id),
    reported_by        uuid NOT NULL,
    reported_by_device uuid NOT NULL REFERENCES encryption.devices (id),
    created_at         timestamptz NOT NULL,
    PRIMARY KEY (channel_id, generation, epoch, reported_by)
);
GRANT SELECT, INSERT, DELETE ON encryption.reports TO aiyori_app;

-- Welcomes waiting for a device, deleted once it processed them; epoch is
-- the one the welcoming commit leads to, so a skip deletes those of the
-- commits it takes out.
CREATE TABLE encryption.welcomes (
    id         uuid PRIMARY KEY,
    channel_id uuid NOT NULL REFERENCES encryption.groups (channel_id),
    device_id  uuid NOT NULL REFERENCES encryption.devices (id),
    epoch      bigint NOT NULL CHECK (epoch >= 1),
    data       bytea NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 1048576),
    created_at timestamptz NOT NULL
);
CREATE INDEX welcomes_device ON encryption.welcomes (device_id, id);
GRANT SELECT, INSERT, DELETE ON encryption.welcomes TO aiyori_app;
