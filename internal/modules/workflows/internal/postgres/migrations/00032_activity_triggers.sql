-- A run's trigger may be quiet, form or poll (docs/explanation/workflows.md,
-- "Triggers"). The release before writes none of them. The wider check
-- comes NOT VALID, so the lock is short; 00033 validates it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
-- widens: runs_trigger_check takes quiet, form and poll
ALTER TABLE workflows.runs
    DROP CONSTRAINT runs_trigger_check,
    ADD CONSTRAINT runs_trigger_check CHECK (
        trigger IN ('schedule', 'message', 'member', 'command', 'webhook', 'recordChanged', 'quiet', 'form', 'poll')
    ) NOT VALID;
