-- The holds module (V2-4, docs/explanation/legal-holds.md):
-- legal holds, the custodians and channels each covers, the
-- organization's setting for encrypted channels under a hold, and the
-- exports of holds. Chat keeps what a hold covers (chat.held); this schema
-- says what that is.

-- +goose Up
CREATE SCHEMA holds;
GRANT USAGE ON SCHEMA holds TO aiyori_app, aiyori_work;

CREATE TABLE holds.holds (
    id          uuid PRIMARY KEY,
    matter      text NOT NULL CHECK (length(matter) BETWEEN 1 AND 200),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 4000),
    -- The range of the messages it keeps, [from_at, to_at); NULL is open.
    from_at     timestamptz,
    to_at       timestamptz,
    CHECK (from_at IS NULL OR to_at IS NULL OR from_at < to_at),
    -- The compliance account that created or released it; NULL once erased.
    created_by  uuid,
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    released_by uuid,
    released_at timestamptz,
    version     integer NOT NULL DEFAULT 1
);
CREATE INDEX holds_active ON holds.holds (id) WHERE released_at IS NULL;

-- A custodian with the name and address the hold recorded of them, which
-- stays while the hold is active, whatever happens to the account; erased
-- (empty) once the person is erased and the hold released.
CREATE TABLE holds.custodians (
    hold_id   uuid NOT NULL REFERENCES holds.holds (id) ON DELETE CASCADE,
    person_id uuid NOT NULL,
    name      text NOT NULL,
    email     text NOT NULL,
    PRIMARY KEY (hold_id, person_id)
);
CREATE INDEX custodians_person ON holds.custodians (person_id);

CREATE TABLE holds.channels (
    hold_id    uuid NOT NULL REFERENCES holds.holds (id) ON DELETE CASCADE,
    channel_id uuid NOT NULL,
    PRIMARY KEY (hold_id, channel_id)
);

-- The organization's one row of settings.
CREATE TABLE holds.settings (
    id                          boolean PRIMARY KEY DEFAULT true CHECK (id),
    encrypted_channels_forbidden boolean NOT NULL DEFAULT false,
    updated_by                  uuid,
    updated_at                  timestamptz NOT NULL
);

-- An export of a hold: written by a job into the blob store in parts
-- (holds/exports/<id>/<n>), downloaded once, then its parts go.
CREATE TABLE holds.exports (
    id            uuid PRIMARY KEY,
    hold_id       uuid NOT NULL REFERENCES holds.holds (id),
    state         text NOT NULL CHECK (state IN ('queued', 'running', 'ready', 'failed', 'downloaded', 'expired')),
    failure       text NOT NULL DEFAULT '',
    requested_by  uuid,
    requested_at  timestamptz NOT NULL,
    finished_at   timestamptz,
    size          bigint NOT NULL DEFAULT 0 CHECK (size >= 0),
    parts         integer NOT NULL DEFAULT 0 CHECK (parts >= 0),
    sha256        text NOT NULL DEFAULT '',
    key_id        text NOT NULL DEFAULT '',
    messages      integer NOT NULL DEFAULT 0,
    files         integer NOT NULL DEFAULT 0,
    conversations integer NOT NULL DEFAULT 0,
    downloaded_by uuid,
    downloaded_at timestamptz
);
CREATE INDEX exports_hold ON holds.exports (hold_id, id DESC);
CREATE INDEX exports_stale ON holds.exports (id) WHERE state IN ('queued', 'running', 'ready') OR parts > 0;

-- The membership changes of the conversations the holds in force cover,
-- copied from the audit log before its retention prunes them (docs/explanation/legal-holds.md);
-- audit_id is the audit entry's, so a copy runs again without doubling.
CREATE TABLE holds.member_changes (
    audit_id   text PRIMARY KEY,
    channel_id uuid NOT NULL,
    user_id    uuid NOT NULL,
    added      boolean NOT NULL,
    at         timestamptz NOT NULL,
    by_id      uuid
);
CREATE INDEX member_changes_channel ON holds.member_changes (channel_id, at, audit_id);

GRANT SELECT, INSERT, DELETE ON holds.holds, holds.custodians, holds.channels TO aiyori_app;
GRANT UPDATE (matter, description, from_at, to_at, created_by, updated_at, released_by, released_at, version) ON holds.holds TO aiyori_app;
GRANT UPDATE (name, email) ON holds.custodians TO aiyori_app;
GRANT SELECT, INSERT ON holds.settings TO aiyori_app;
GRANT UPDATE (encrypted_channels_forbidden, updated_by, updated_at) ON holds.settings TO aiyori_app;
GRANT SELECT, INSERT ON holds.exports TO aiyori_app;
GRANT SELECT, INSERT, DELETE ON holds.member_changes TO aiyori_app;
GRANT UPDATE (state, failure, requested_by, finished_at, size, parts, sha256, key_id, messages, files, conversations, downloaded_by, downloaded_at) ON holds.exports TO aiyori_app;
-- The work role removes messages too (an assistant's), so it reads the
-- holds in force.
GRANT SELECT ON holds.holds, holds.custodians, holds.channels TO aiyori_work;
