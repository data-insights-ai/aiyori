-- The workspace's policy for workflows (docs/adr/0037-workflows.md,
-- "Limits"): who may create them, the step kinds they may use, the limits
-- on workflows and runs, and the retention of run data. At most one row;
-- without one the defaults hold (workflows.DefaultPolicy). A change names
-- the version it read. updated_by names the admin until they are erased.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE workflows.policy (
    id                    boolean PRIMARY KEY DEFAULT true CHECK (id),
    version               integer NOT NULL CHECK (version >= 1),
    creators              text NOT NULL CHECK (creators IN ('managers', 'admins')),
    step_kinds            text[] CHECK (cardinality(step_kinds) <= 100),
    workflows_per_channel integer NOT NULL CHECK (workflows_per_channel >= 1),
    runs_per_hour         integer NOT NULL CHECK (runs_per_hour >= 1),
    runs_at_once          integer NOT NULL CHECK (runs_at_once >= 1),
    failures_before_pause integer NOT NULL CHECK (failures_before_pause >= 1),
    run_depth             integer NOT NULL CHECK (run_depth >= 0),
    retention_days        integer NOT NULL CHECK (retention_days BETWEEN 0 AND 36500),
    updated_by            uuid,
    updated_at            timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (version, creators, step_kinds, workflows_per_channel, runs_per_hour, runs_at_once,
    failures_before_pause, run_depth, retention_days, updated_by, updated_at) ON workflows.policy TO aiyori_app;
