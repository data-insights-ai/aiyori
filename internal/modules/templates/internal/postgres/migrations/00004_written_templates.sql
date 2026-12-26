-- Written templates and the policy (docs/explanation/templates.md). A
-- definition is JSON as its author wrote it, with the version counted
-- here; texts are its title, summary and labels, for the list, which reads
-- no definition. author_id is NULL once the author's account was deleted,
-- which leaves only templates of the workspace. policy holds one row once
-- an admin set it. Only the api reads and writes them.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE templates.definitions (
    id         uuid PRIMARY KEY,
    scope      text NOT NULL CHECK (scope IN ('person', 'workspace')),
    author_id  uuid CHECK (author_id IS NOT NULL OR scope = 'workspace'),
    version    integer NOT NULL CHECK (version >= 1),
    texts      jsonb NOT NULL,
    definition jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);
CREATE INDEX definitions_author ON templates.definitions (author_id, id);
CREATE INDEX definitions_workspace ON templates.definitions (id) WHERE scope = 'workspace';
GRANT SELECT, INSERT, UPDATE (scope, author_id, version, texts, definition, updated_at), DELETE ON templates.definitions TO aiyori_app;

CREATE TABLE templates.policy (
    id               boolean PRIMARY KEY DEFAULT true CHECK (id),
    version          integer NOT NULL CHECK (version >= 1),
    apply            text NOT NULL CHECK (apply IN ('everyone', 'admins')),
    write_person     text NOT NULL CHECK (write_person IN ('everyone', 'admins')),
    write_workspace  text NOT NULL CHECK (write_workspace IN ('everyone', 'admins')),
    hidden           text[] NOT NULL,
    per_person       integer NOT NULL,
    workspace        integer NOT NULL,
    definition_bytes integer NOT NULL,
    parts            integer NOT NULL,
    channels         integer NOT NULL,
    updated_by       uuid,
    updated_at       timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (version, apply, write_person, write_workspace, hidden, per_person, workspace, definition_bytes, parts, channels, updated_by, updated_at)
    ON templates.policy TO aiyori_app;
