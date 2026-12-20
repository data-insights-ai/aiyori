-- Old versions of workspace files a legal hold keeps (docs/explanation/legal-holds.md, docs/explanation/agent-tools.md#the-workspace): a write or a command's removal that replaces a file in a held
-- channel, or one written for a custodian, keeps it here instead of
-- deleting its bytes, as chat keeps a held message's versions. The api's
-- round deletes a row once no hold covers it any more; its bytes then go
-- with the purge. The release before never writes or reads it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE assistant.held_workspace_files (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES assistant.workspaces (id) ON DELETE CASCADE,
    path         text NOT NULL CHECK (octet_length(path) BETWEEN 1 AND 512),
    blob         text NOT NULL UNIQUE CHECK (length(blob) BETWEEN 1 AND 200),
    size         bigint NOT NULL CHECK (size BETWEEN 0 AND 8388608),
    written_by   uuid NOT NULL,
    updated_at   timestamptz NOT NULL,
    replaced_at  timestamptz NOT NULL
);
CREATE INDEX held_workspace_files_workspace ON assistant.held_workspace_files (workspace_id);
CREATE INDEX held_workspace_files_written_by ON assistant.held_workspace_files (written_by);
GRANT SELECT, INSERT, DELETE ON assistant.held_workspace_files TO aiyori_app;
