-- What an entry was before a person changed or removed it, kept while a
-- legal hold covers it (docs/explanation/legal-holds.md) and shown only by
-- the hold's export. A row is a whole former state: the columns of
-- memory.entries but the reminder's, with who replaced it and when;
-- replaced_by is NULL when the entry went with its message or an erasure.
-- The retention sweep removes the rows no hold covers any more. The
-- release before neither reads nor writes the table.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE memory.kept_entries (
    id            uuid PRIMARY KEY,
    entry_id      uuid NOT NULL,
    channel_id    uuid NOT NULL,
    kind          text NOT NULL,
    state         text NOT NULL,
    text          text NOT NULL,
    message_id    uuid,
    message_at    timestamptz NOT NULL,
    owner_id      uuid,
    due_at        timestamptz,
    proposed_by   uuid,
    requested_by  uuid,
    confirmed_by  uuid,
    confirmed_at  timestamptz,
    closed_at     timestamptz,
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL,
    by_kind       text,
    by_run        uuid,
    acting        boolean NOT NULL,
    foreign_input jsonb,
    replaced_at   timestamptz NOT NULL,
    replaced_by   uuid,
    removed       boolean NOT NULL
);
CREATE INDEX kept_entries_channel ON memory.kept_entries (channel_id, id);
GRANT SELECT, INSERT, DELETE ON memory.kept_entries TO aiyori_app;
