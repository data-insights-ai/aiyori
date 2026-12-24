-- The datasets module: the data sets of a channel, their rows, the
-- workflows that fill them and the workspace's policy
-- (docs/explanation/data-sets.md). Channel, account, group and workflow ids
-- are other modules'; they are not foreign keys across schemas. An
-- end-to-end encrypted channel has no data set (the service refuses it).

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE SCHEMA datasets;
GRANT USAGE ON SCHEMA datasets TO aiyori_app;

-- A data set. columns is a JSON array of {name, type}; key_column names
-- the one whose value names a row. people and groups are the readers of
-- the audience chosen, source the tool of the audience own. minute and
-- writes count the writes of the current minute. What was written before
-- widened_at stays hidden in the runs of the workflows, too. created_by becomes NULL
-- when its account is erased.
CREATE TABLE datasets.data_sets (
    id         uuid PRIMARY KEY,
    channel_id uuid NOT NULL,
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    columns    jsonb NOT NULL,
    key_column text,
    audience   text NOT NULL CHECK (audience IN ('channel', 'chosen', 'own')),
    people     uuid[] NOT NULL DEFAULT '{}',
    groups     uuid[] NOT NULL DEFAULT '{}',
    source     jsonb,
    version    integer NOT NULL CHECK (version >= 1),
    written_at timestamptz,
    widened_at timestamptz,
    failed_at  timestamptz,
    failure    text,
    minute     timestamptz,
    writes     integer NOT NULL DEFAULT 0,
    created_by uuid,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK ((audience = 'own') = (source IS NOT NULL))
);
CREATE INDEX data_sets_channel ON datasets.data_sets (channel_id, id);
CREATE INDEX data_sets_created_by ON datasets.data_sets (created_by) WHERE created_by IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (name, columns, key_column, audience, people, groups, source, version, written_at, widened_at, failed_at, failure,
    minute, writes, created_by, updated_at) ON datasets.data_sets TO aiyori_app;

-- A row as it was last written: a write of the same key deletes it and
-- inserts the new one, so ids are in the order of writing. written_by is
-- whose rights wrote it, which decides what stays when more people may
-- read the data set; NULL once the account is erased.
CREATE TABLE datasets.rows (
    id          uuid PRIMARY KEY,
    data_set_id uuid NOT NULL REFERENCES datasets.data_sets (id) ON DELETE CASCADE,
    key         text,
    cells       jsonb NOT NULL,
    written_by  uuid,
    workflow_id uuid,
    written_at  timestamptz NOT NULL
);
CREATE INDEX rows_data_set ON datasets.rows (data_set_id, id);
CREATE UNIQUE INDEX rows_key ON datasets.rows (data_set_id, key) WHERE key IS NOT NULL;
CREATE INDEX rows_written_by ON datasets.rows (written_by, id) WHERE written_by IS NOT NULL;
CREATE INDEX rows_written_at ON datasets.rows (written_at);
GRANT SELECT, INSERT, DELETE, UPDATE (written_by) ON datasets.rows TO aiyori_app;

-- A workflow that fills a data set. agreed_by is the owner who agreed to
-- its readers: while it is another than the workflow's owner, or NULL, the
-- workflow is detached and its writes are refused. attached_at is since
-- when they agree without a break: what a run that began before it read
-- stays hidden. accepted is the
-- fingerprint of the columns a person accepted for a workflow that
-- proposes, accepted_id and accepted_digest the write they accepted and
-- the digest of its rows; pending_* is the first write that waits for
-- that, pending all its rows.
CREATE TABLE datasets.fillers (
    data_set_id     uuid NOT NULL REFERENCES datasets.data_sets (id) ON DELETE CASCADE,
    workflow_id     uuid NOT NULL,
    agreed_by       uuid,
    attached_at     timestamptz,
    accepted        text,
    accepted_id     uuid,
    accepted_digest text,
    pending_id      uuid,
    pending         jsonb,
    pending_digest  text,
    pending_as      text,
    pending_by      uuid,
    pending_at      timestamptz,
    rejected_id     uuid,
    PRIMARY KEY (data_set_id, workflow_id)
);
CREATE INDEX fillers_workflow ON datasets.fillers (workflow_id);
CREATE UNIQUE INDEX fillers_pending ON datasets.fillers (pending_id) WHERE pending_id IS NOT NULL;
CREATE INDEX fillers_agreed_by ON datasets.fillers (agreed_by) WHERE agreed_by IS NOT NULL;
CREATE INDEX fillers_pending_by ON datasets.fillers (pending_by) WHERE pending_by IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (agreed_by, attached_at, accepted, accepted_id, accepted_digest, pending_id, pending, pending_digest, pending_as, pending_by, pending_at, rejected_id)
    ON datasets.fillers TO aiyori_app;

-- A reader's agreement that a data set of the audience own calls its tool
-- with their connection, for exactly the source of the fingerprint.
CREATE TABLE datasets.agreements (
    data_set_id uuid NOT NULL REFERENCES datasets.data_sets (id) ON DELETE CASCADE,
    person      uuid NOT NULL,
    source      text NOT NULL,
    agreed_at   timestamptz NOT NULL,
    PRIMARY KEY (data_set_id, person)
);
CREATE INDEX agreements_person ON datasets.agreements (person);
GRANT SELECT, INSERT, DELETE, UPDATE (source, agreed_at) ON datasets.agreements TO aiyori_app;

-- A row a legal hold covered when a write, a widening or a deletion took
-- it away, as it was, with its data set's name; the sweep removes it once
-- no hold covers it.
CREATE TABLE datasets.kept_rows (
    id          uuid PRIMARY KEY,
    data_set_id uuid NOT NULL,
    channel_id  uuid NOT NULL,
    name        text NOT NULL,
    cells       jsonb NOT NULL,
    written_by  uuid,
    workflow_id uuid,
    written_at  timestamptz NOT NULL,
    removed_at  timestamptz NOT NULL
);
CREATE INDEX kept_rows_channel ON datasets.kept_rows (channel_id, id);
CREATE INDEX kept_rows_written_by ON datasets.kept_rows (written_by) WHERE written_by IS NOT NULL;
GRANT SELECT, INSERT, DELETE ON datasets.kept_rows TO aiyori_app;

-- The workspace's policy: no row while the defaults hold, one at most.
CREATE TABLE datasets.policy (
    id                boolean PRIMARY KEY DEFAULT true CHECK (id),
    version           integer NOT NULL CHECK (version >= 1),
    per_channel       integer NOT NULL,
    rows              integer NOT NULL,
    writes_per_minute integer NOT NULL,
    tools             text[] NOT NULL DEFAULT '{}',
    updated_by        uuid,
    updated_at        timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (version, per_channel, rows, writes_per_minute, tools, updated_by, updated_at)
    ON datasets.policy TO aiyori_app;
