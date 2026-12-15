-- The workflows module (docs/adr/0037-workflows.md): a channel's workflows
-- and every version of their definitions. A workflow run finishes on the
-- version it started with, so a version stays while a run of it is kept.
-- owner_id and created_by name a person until they are erased; the
-- workflow then stays, paused. Only the api reads and writes them.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE SCHEMA workflows;
GRANT USAGE ON SCHEMA workflows TO aiyori_app;

CREATE TABLE workflows.workflows (
    id         uuid PRIMARY KEY,
    scope      text NOT NULL CHECK (scope IN ('channel')),
    channel_id uuid NOT NULL,
    owner_id   uuid,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    enabled    boolean NOT NULL,
    version    integer NOT NULL CHECK (version >= 1),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    UNIQUE (channel_id, name)
);
CREATE INDEX workflows_owner ON workflows.workflows (owner_id) WHERE owner_id IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (owner_id, name, enabled, version, updated_at)
    ON workflows.workflows TO aiyori_app;

CREATE TABLE workflows.versions (
    workflow_id uuid NOT NULL REFERENCES workflows.workflows (id) ON DELETE CASCADE,
    version     integer NOT NULL CHECK (version >= 1),
    definition  jsonb NOT NULL CHECK (octet_length(definition::text) <= 524288),
    created_by  uuid,
    created_at  timestamptz NOT NULL,
    PRIMARY KEY (workflow_id, version)
);
CREATE INDEX versions_created_by ON workflows.versions (created_by) WHERE created_by IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (created_by) ON workflows.versions TO aiyori_app;
