-- contract: v0.1.23 the check on sandbox_runs.kind is replaced by a wider one that also allows 'command'; every kind the release before writes stays allowed, and a work role of that release that starts a queued command run during the deploy finds no skill for it and ends it failed, which its answer reports
-- The assistant workspace (docs/explanation/agent-tools.md#the-workspace): files per conversation, a command
-- kind of sandbox run over them, and two switches of an assistant.
-- workspace offers the file tools and run; web offers web_fetch,
-- web_search and run's internet. Both start off; a version keeps them as
-- it keeps the browser. The release before writes neither and leaves
-- them as they are.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.assistants ADD COLUMN workspace boolean NOT NULL DEFAULT false;
ALTER TABLE assistant.assistants ADD COLUMN web boolean NOT NULL DEFAULT false;
GRANT UPDATE (workspace, web) ON assistant.assistants TO aiyori_app;
ALTER TABLE assistant.versions ADD COLUMN workspace boolean NOT NULL DEFAULT false;
ALTER TABLE assistant.versions ADD COLUMN web boolean NOT NULL DEFAULT false;

-- A command runs beside a skill's script and a browser; the release
-- before never queues one.
ALTER TABLE assistant.sandbox_runs DROP CONSTRAINT sandbox_runs_kind_check;
ALTER TABLE assistant.sandbox_runs ADD CONSTRAINT sandbox_runs_kind_check CHECK (kind IN ('script', 'browser', 'command'));

-- A conversation's workspace: a channel's thread, or a direct
-- conversation itself (thread_root_id NULL). used_at moves with every
-- read and write; a round of the api deletes it AI_WORKSPACE_TTL after.
CREATE TABLE assistant.workspaces (
    id             uuid PRIMARY KEY,
    channel_id     uuid NOT NULL,
    thread_root_id uuid,
    created_at     timestamptz NOT NULL,
    used_at        timestamptz NOT NULL,
    UNIQUE NULLS NOT DISTINCT (channel_id, thread_root_id)
);
CREATE INDEX workspaces_used ON assistant.workspaces (used_at);
GRANT SELECT, INSERT, DELETE, UPDATE (used_at) ON assistant.workspaces TO aiyori_app;

-- A workspace's files: the bytes are in the blob store under blob,
-- encrypted like attachments; written_by is the person whose run wrote
-- the file last (their export and erasure).
CREATE TABLE assistant.workspace_files (
    workspace_id uuid NOT NULL REFERENCES assistant.workspaces (id) ON DELETE CASCADE,
    path         text NOT NULL CHECK (octet_length(path) BETWEEN 1 AND 512),
    blob         text NOT NULL CHECK (length(blob) BETWEEN 1 AND 200),
    size         bigint NOT NULL CHECK (size BETWEEN 0 AND 8388608),
    written_by   uuid NOT NULL,
    updated_at   timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, path)
);
CREATE INDEX workspace_files_written_by ON assistant.workspace_files (written_by);
GRANT SELECT, INSERT, DELETE, UPDATE (blob, size, written_by, updated_at) ON assistant.workspace_files TO aiyori_app;
