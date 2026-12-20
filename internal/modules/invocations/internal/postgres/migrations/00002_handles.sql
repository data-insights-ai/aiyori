-- The api issues, looks up and ends external agents' read handles and
-- closes invocations (docs/explanation/agents.md, "The read handle"). Only grants: the
-- release before runs on them unchanged.

-- +goose Up
SET LOCAL lock_timeout = '5s';
GRANT SELECT, INSERT, UPDATE (ended_at, end_reason) ON invocations.handles TO aiyori_app;
GRANT UPDATE (outcome, closed_at) ON invocations.invocations TO aiyori_app;
