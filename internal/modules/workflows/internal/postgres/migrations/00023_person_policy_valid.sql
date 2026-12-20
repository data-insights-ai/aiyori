-- 00022 added the check of the workflows per person NOT VALID, so its
-- lock was short; validating it reads the one row without stopping a
-- writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.policy VALIDATE CONSTRAINT policy_workflows_per_person_check;
