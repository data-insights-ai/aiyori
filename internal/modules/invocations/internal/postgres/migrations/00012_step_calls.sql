-- A workflow's agent step may ask an agent that runs outside. A member
-- answers with a message of its own, which answer_id names; reply_id stays
-- what the agent was told, so an answer sent again finds the first. The
-- release before never writes it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE invocations.invocations ADD COLUMN answer_id uuid;
GRANT UPDATE (answer_id) ON invocations.invocations TO aiyori_app;
