-- The documents of end-to-end encrypted conversations: what the members'
-- devices sealed, in the server's order. The server reads none of it
-- (docs/explanation/documents-and-polls.md, "Documents, sealed"). Such a
-- document has a row in documents.documents as well, with the title
-- "encrypted" and an empty tree.

-- +goose Up
SET LOCAL lock_timeout = '5s';

-- What the server knows of one: its newest snapshot, the epoch that was
-- sealed in, whether somebody chose a text since, and whether the next
-- device should seal another as half the retention period passed.
CREATE TABLE documents.sealed (
    document_id      uuid PRIMARY KEY REFERENCES documents.documents (id) ON DELETE CASCADE,
    snapshot_version integer NOT NULL CHECK (snapshot_version >= 1),
    snapshot_epoch   bigint NOT NULL CHECK (snapshot_epoch >= 0),
    snapshot_at      timestamptz NOT NULL,
    settled          boolean NOT NULL DEFAULT false,
    due              boolean NOT NULL DEFAULT false
);
CREATE INDEX sealed_snapshot_at ON documents.sealed (snapshot_at) WHERE NOT due;
GRANT SELECT, INSERT, UPDATE (snapshot_version, snapshot_epoch, snapshot_at, settled, due) ON documents.sealed TO aiyori_app;

-- An entry makes a version of the document: a commit, a snapshot or the
-- choice between texts. sent_by becomes NULL when its account is erased.
CREATE TABLE documents.sealed_entries (
    document_id uuid NOT NULL REFERENCES documents.sealed (document_id) ON DELETE CASCADE,
    version     integer NOT NULL CHECK (version >= 1),
    kind        text NOT NULL CHECK (kind IN ('commit', 'snapshot', 'settling')),
    ref         uuid NOT NULL,
    sealed      text NOT NULL,
    sent_by     uuid,
    sent_at     timestamptz NOT NULL,
    PRIMARY KEY (document_id, version)
);
CREATE UNIQUE INDEX sealed_entries_ref ON documents.sealed_entries (document_id, ref);
CREATE INDEX sealed_entries_sent_by ON documents.sealed_entries (sent_by, document_id, ref) WHERE sent_by IS NOT NULL;
CREATE INDEX sealed_entries_snapshots ON documents.sealed_entries (document_id, version) WHERE kind = 'snapshot';
GRANT SELECT, INSERT, DELETE, UPDATE (sent_by) ON documents.sealed_entries TO aiyori_app;

-- A member's text that is not the one of the snapshot of version: one for
-- each member and snapshot.
CREATE TABLE documents.sealed_objections (
    document_id uuid NOT NULL REFERENCES documents.sealed (document_id) ON DELETE CASCADE,
    ref         uuid NOT NULL,
    version     integer NOT NULL CHECK (version >= 1),
    sealed      text NOT NULL,
    sent_by     uuid,
    sent_at     timestamptz NOT NULL,
    PRIMARY KEY (document_id, ref)
);
CREATE UNIQUE INDEX sealed_objections_member ON documents.sealed_objections (document_id, version, sent_by);
CREATE INDEX sealed_objections_sent_by ON documents.sealed_objections (sent_by, document_id, ref) WHERE sent_by IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (sent_by) ON documents.sealed_objections TO aiyori_app;
