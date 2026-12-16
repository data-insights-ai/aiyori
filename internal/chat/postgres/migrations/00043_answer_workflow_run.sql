-- An answer a workflow's assistant step opened names its workflow run
-- (answer_workflow_run), so only that run's module cancels it
-- (answers.CancelAnswer). The release before writes none and reads
-- nothing of it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages ADD COLUMN answer_workflow_run uuid;
