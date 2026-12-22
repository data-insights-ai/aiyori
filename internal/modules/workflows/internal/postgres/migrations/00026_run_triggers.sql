-- A run's trigger is any trigger kind of the catalog
-- (docs/adr/0037-workflows.md, "Triggers"): the check still named the
-- first four, so a webhook's or a record's run was refused. The release
-- before writes only those four. The wider check comes NOT VALID, so the
-- lock is short; 00027 validates it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
-- widens: runs_trigger_check takes webhook and recordChanged
ALTER TABLE workflows.runs
    DROP CONSTRAINT runs_trigger_check,
    ADD CONSTRAINT runs_trigger_check CHECK (trigger IN ('schedule', 'message', 'member', 'command', 'webhook', 'recordChanged')) NOT VALID;
