-- Workflow runs (docs/adr/0037-workflows.md, "Durable state"): one row per
-- run of one version, one per step it reached, the next time of each
-- schedule, and the service account a workflow posts as. A run's data
-- holds ids, the values steps gave and a command's text, never a
-- message's; runs_people finds the runs that name a person, for their
-- export and erasure. Only the api reads and writes them; the River job
-- workflows.advance moves a run.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE workflows.workflows ADD COLUMN account_id uuid;
GRANT UPDATE (account_id) ON workflows.workflows TO aiyori_app;

CREATE TABLE workflows.runs (
    id          uuid PRIMARY KEY,
    workflow_id uuid NOT NULL REFERENCES workflows.workflows (id) ON DELETE CASCADE,
    version     integer NOT NULL CHECK (version >= 1),
    channel_id  uuid NOT NULL,
    state       text NOT NULL CHECK (state IN ('queued', 'running', 'waiting', 'succeeded', 'failed', 'canceled', 'skipped')),
    trigger     text NOT NULL CHECK (trigger IN ('schedule', 'message', 'member', 'command')),
    trigger_key text NOT NULL CHECK (char_length(trigger_key) BETWEEN 1 AND 200),
    started_by  uuid,
    depth       integer NOT NULL CHECK (depth >= 0),
    data        jsonb NOT NULL CHECK (octet_length(data::text) <= 1048576),
    position    text NOT NULL,
    wait_until  timestamptz,
    deadline    timestamptz NOT NULL,
    error       text,
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    ended_at    timestamptz,
    UNIQUE (workflow_id, trigger_key)
);
CREATE INDEX runs_workflow ON workflows.runs (workflow_id, id DESC);
CREATE INDEX runs_open ON workflows.runs (workflow_id, created_at) WHERE ended_at IS NULL;
CREATE INDEX runs_due ON workflows.runs (wait_until) WHERE state = 'waiting';
CREATE INDEX runs_deadline ON workflows.runs (deadline) WHERE ended_at IS NULL;
CREATE INDEX runs_started_by ON workflows.runs (started_by) WHERE started_by IS NOT NULL;
CREATE INDEX runs_running ON workflows.runs (updated_at) WHERE state = 'running';
CREATE INDEX runs_people ON workflows.runs USING gin (data jsonb_path_ops);
GRANT SELECT, INSERT, UPDATE (state, data, position, wait_until, error, updated_at, ended_at, started_by)
    ON workflows.runs TO aiyori_app;

CREATE TABLE workflows.run_steps (
    run_id     uuid NOT NULL REFERENCES workflows.runs (id) ON DELETE CASCADE,
    path       text NOT NULL CHECK (char_length(path) BETWEEN 1 AND 200),
    step_id    text NOT NULL,
    kind       text NOT NULL,
    state      text NOT NULL CHECK (state IN ('running', 'succeeded', 'failed', 'skipped')),
    effect_id  uuid NOT NULL,
    error      text,
    started_at timestamptz NOT NULL,
    ended_at   timestamptz,
    PRIMARY KEY (run_id, path)
);
GRANT SELECT, INSERT, UPDATE (state, effect_id, error, started_at, ended_at) ON workflows.run_steps TO aiyori_app;

CREATE TABLE workflows.schedules (
    workflow_id uuid PRIMARY KEY REFERENCES workflows.workflows (id) ON DELETE CASCADE,
    version     integer NOT NULL,
    due_at      timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (version, due_at) ON workflows.schedules TO aiyori_app;

-- The places a workflow's account joined, so it leaves them when the
-- workflow is deleted or its owner loses one. Keyed by the account, not
-- the workflow: the job that retires the account reads them after the
-- workflow is gone.
CREATE TABLE workflows.account_places (
    account_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    PRIMARY KEY (account_id, channel_id)
);
GRANT SELECT, INSERT, DELETE ON workflows.account_places TO aiyori_app;
