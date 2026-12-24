-- The workflow's run whose step a run answers: what its module tools write
-- (a document) says so, and the workflows count it for their loops
-- (docs/explanation/workflows.md, "Loops").

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.run_tool_grants
    ADD COLUMN workflow_id uuid,
    ADD COLUMN run_depth integer;
