-- The policy's limits on definitions and run data (docs/adr/0037-workflows.md,
-- "Limits"): steps per definition, branches per parallel step, the
-- shortest interval of a schedule in minutes and the bytes of data per
-- run. The release before neither reads nor writes them: its first
-- policy takes the defaults, its later ones keep what is stored. The
-- checks come NOT VALID, so the lock is short; 00009 validates them.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.policy
    ADD COLUMN steps_per_definition integer NOT NULL DEFAULT 100,
    ADD COLUMN branches_per_parallel integer NOT NULL DEFAULT 5,
    ADD COLUMN min_interval_minutes integer NOT NULL DEFAULT 5,
    ADD COLUMN data_per_run integer NOT NULL DEFAULT 1048576,
    ADD CONSTRAINT policy_steps_per_definition_check CHECK (steps_per_definition >= 1) NOT VALID,
    ADD CONSTRAINT policy_branches_per_parallel_check CHECK (branches_per_parallel >= 2) NOT VALID,
    ADD CONSTRAINT policy_min_interval_minutes_check CHECK (min_interval_minutes BETWEEN 1 AND 1440) NOT VALID,
    ADD CONSTRAINT policy_data_per_run_check CHECK (data_per_run >= 1024) NOT VALID;
GRANT UPDATE (steps_per_definition, branches_per_parallel, min_interval_minutes, data_per_run) ON workflows.policy TO aiyori_app;
