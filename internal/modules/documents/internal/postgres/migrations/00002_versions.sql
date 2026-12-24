-- The versions of a document people see and go back to: the whole text as
-- it was when edits paused, or after many commits (versions.go).

-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The newest version of the document that was looked at for keeping.
ALTER TABLE documents.documents ADD COLUMN saved_version integer NOT NULL DEFAULT 0;
-- How many bytes the steps of the commits after it take.
ALTER TABLE documents.documents ADD COLUMN unsaved_bytes bigint NOT NULL DEFAULT 0;
GRANT UPDATE (saved_version, unsaved_bytes) ON documents.documents TO aiyori_app;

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

-- The comments on a document: a reply in the thread of its message and the
-- range of the text it is about, by the editor's positions in the
-- document's version. The service moves the range over the commits since; an
-- empty one lost its words.
CREATE TABLE documents.comments (
    message_id  uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents.documents (id) ON DELETE CASCADE,
    version     integer NOT NULL CHECK (version >= 0),
    range_from  integer NOT NULL CHECK (range_from >= 0),
    range_to    integer NOT NULL CHECK (range_to >= range_from)
);
CREATE INDEX comments_document ON documents.comments (document_id);
GRANT SELECT, INSERT, DELETE, UPDATE (version, range_from, range_to) ON documents.comments TO aiyori_app;
