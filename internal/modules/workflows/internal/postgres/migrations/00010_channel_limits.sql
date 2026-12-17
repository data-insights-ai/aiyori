-- A channel's own limits for its workflows and the retention of their
-- run data (docs/adr/0037-workflows.md, "Limits", "Retention"): a row
-- per channel whose owners set them, each value within the workspace's
-- policy, NULL following the workspace's. A change names the version it
-- read. updated_by names who set them until they are erased. A new
-- table, which the release before neither reads nor writes.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE workflows.channel_limits (
    channel_id            uuid PRIMARY KEY,
    version               integer NOT NULL CHECK (version >= 1),
    workflows_per_channel integer CHECK (workflows_per_channel >= 1),
    runs_per_hour         integer CHECK (runs_per_hour >= 1),
    runs_at_once          integer CHECK (runs_at_once >= 1),
    failures_before_pause integer CHECK (failures_before_pause >= 1),
    run_depth             integer CHECK (run_depth >= 0),
    steps_per_definition  integer CHECK (steps_per_definition >= 1),
    branches_per_parallel integer CHECK (branches_per_parallel >= 2),
    min_interval_minutes  integer CHECK (min_interval_minutes BETWEEN 1 AND 1440),
    data_per_run          integer CHECK (data_per_run >= 1024),
    retention_days        integer CHECK (retention_days BETWEEN 1 AND 36500),
    updated_by            uuid,
    updated_at            timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (version, workflows_per_channel, runs_per_hour, runs_at_once, failures_before_pause,
    run_depth, steps_per_definition, branches_per_parallel, min_interval_minutes, data_per_run, retention_days,
    updated_by, updated_at) ON workflows.channel_limits TO aiyori_app;
