-- 00008 added the checks of the policy's definition limits NOT VALID, so
-- its lock was short; validating them reads the one row without stopping
-- a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.policy VALIDATE CONSTRAINT policy_steps_per_definition_check;
ALTER TABLE workflows.policy VALIDATE CONSTRAINT policy_branches_per_parallel_check;
ALTER TABLE workflows.policy VALIDATE CONSTRAINT policy_min_interval_minutes_check;
ALTER TABLE workflows.policy VALIDATE CONSTRAINT policy_data_per_run_check;
