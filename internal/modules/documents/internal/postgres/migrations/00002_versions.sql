-- The versions of a document people see and go back to: the whole text as
-- it was when edits paused, or after many commits (versions.go).

-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The newest version of the document that was looked at for keeping.
ALTER TABLE documents.documents ADD COLUMN saved_version integer NOT NULL DEFAULT 0;
GRANT UPDATE (saved_version) ON documents.documents TO aiyori_app;

-- version is the document's, tree and tree_schema as in documents. authors
-- are who sent what changed since the version kept before; an erased
-- account leaves the list.
CREATE TABLE documents.versions (
    document_id uuid NOT NULL REFERENCES documents.documents (id) ON DELETE CASCADE,
    version     integer NOT NULL CHECK (version >= 1),
    tree_schema integer NOT NULL CHECK (tree_schema >= 1),
    tree        text NOT NULL,
    authors     uuid[] NOT NULL,
    saved_at    timestamptz NOT NULL,
    PRIMARY KEY (document_id, version)
);
CREATE INDEX versions_authors ON documents.versions USING gin (authors);
CREATE INDEX versions_saved_at ON documents.versions (saved_at);
GRANT SELECT, INSERT, UPDATE (authors) ON documents.versions TO aiyori_app;
