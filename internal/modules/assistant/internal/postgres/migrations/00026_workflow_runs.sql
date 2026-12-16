-- A workflow's assistant step (ADR 0037) runs its assistant with the
-- trigger workflow, without a message that asked, and the run names its
-- workflow run (workflow_run_id), so usage sums by workflow. The checks
-- admit it NOT VALID, so their lock is short; 00027 validates them. The
-- release before writes no such run and runs on this schema.
-- widens: runs_trigger_check takes workflow
-- widens: runs_message_check takes a workflow's run without a message

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.runs
    ADD COLUMN workflow_run_id uuid,
    DROP CONSTRAINT runs_trigger_check,
    ADD CONSTRAINT runs_trigger_check CHECK (trigger IN ('mention', 'direct', 'command', 'observe', 'observeReply', 'followUp',
        'task', 'evaluation', 'eventRule', 'meeting', 'embed', 'search', 'workflow')) NOT VALID,
    DROP CONSTRAINT runs_message_check,
    ADD CONSTRAINT runs_message_check CHECK (trigger = 'eventRule'
        OR (message_id IS NULL) = (trigger IN ('command', 'followUp', 'task', 'evaluation', 'meeting', 'embed', 'search', 'workflow'))) NOT VALID,
    ADD CONSTRAINT runs_workflow_check CHECK ((workflow_run_id IS NULL) = (trigger <> 'workflow')) NOT VALID;
