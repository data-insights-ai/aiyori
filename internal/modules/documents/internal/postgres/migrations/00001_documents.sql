-- The documents module: the documents of a conversation, the commits their
-- people sent and the workspace's policy (docs/adr/0038-documents.md).
-- Channel, message and account ids are chat's and identity's; they are not
-- foreign keys across schemas. An end-to-end encrypted conversation has no
-- document (the service refuses it).

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE SCHEMA documents;
GRANT USAGE ON SCHEMA documents TO aiyori_app;

-- A document with its text as it is now: tree is the editor's JSON, kept as
-- text because its object keys have an order the editor's steps rely on,
-- and tree_schema the number of the schema it is written in. version
-- counts the commits. created_by and updated_by become NULL when their
-- account is erased.
CREATE TABLE documents.documents (
    id          uuid PRIMARY KEY,
    channel_id  uuid NOT NULL,
    message_id  uuid NOT NULL,
    title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    version     integer NOT NULL CHECK (version >= 0),
    tree_schema integer NOT NULL CHECK (tree_schema >= 1),
    tree        text NOT NULL,
    created_by  uuid,
    updated_by  uuid,
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL
);
CREATE UNIQUE INDEX documents_message ON documents.documents (message_id);
CREATE INDEX documents_channel ON documents.documents (channel_id, id);
CREATE INDEX documents_created_by ON documents.documents (created_by) WHERE created_by IS NOT NULL;
CREATE INDEX documents_updated_by ON documents.documents (updated_by) WHERE updated_by IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (title, version, tree_schema, tree, created_by, updated_by, updated_at)
    ON documents.documents TO aiyori_app;

-- A commit: the steps that led to a version, as applied. ref is the
-- sender's own id of it, by which one sent twice counts once. sent_by
-- becomes NULL when its account is erased.
CREATE TABLE documents.commits (
    document_id uuid NOT NULL REFERENCES documents.documents (id) ON DELETE CASCADE,
    version     integer NOT NULL CHECK (version >= 1),
    ref         uuid NOT NULL,
    steps       text NOT NULL,
    sent_by     uuid,
    sent_at     timestamptz NOT NULL,
    PRIMARY KEY (document_id, version)
);
CREATE UNIQUE INDEX commits_ref ON documents.commits (document_id, ref);
CREATE INDEX commits_sent_by ON documents.commits (sent_by, document_id, version) WHERE sent_by IS NOT NULL;
CREATE INDEX commits_sent_at ON documents.commits (sent_at);
GRANT SELECT, INSERT, DELETE, UPDATE (sent_by) ON documents.commits TO aiyori_app;

-- The workspace's policy: no row while the defaults hold, one at most.
CREATE TABLE documents.policy (
    id               boolean PRIMARY KEY DEFAULT true CHECK (id),
    version          integer NOT NULL CHECK (version >= 1),
    creators         text NOT NULL CHECK (creators IN ('members', 'managers')),
    per_conversation integer NOT NULL,
    blocks           integer NOT NULL,
    state_bytes      integer NOT NULL,
    commit_bytes     integer NOT NULL,
    updated_by       uuid,
    updated_at       timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (version, creators, per_conversation, blocks, state_bytes, commit_bytes, updated_by, updated_at)
    ON documents.policy TO aiyori_app;
