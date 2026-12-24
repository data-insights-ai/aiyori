-- The workflow run a commit came from (causes.go): the workflow and the
-- run's depth, by which a workflow does not hear its own change and
-- workflows that set each other off end. Both are NULL for a commit of a
-- person.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE documents.commits ADD COLUMN workflow_id uuid;
ALTER TABLE documents.commits ADD COLUMN run_depth integer;
