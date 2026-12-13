-- What the api lets a run's module tools do (the modules' assistant tools,
-- reached on the api's internal port): the person, assistant and
-- conversation of the run, where it was asked (a draft revision's
-- contexts, or the answers of a mention) and the API key it was asked
-- with, NULL for a browser session. Only the api writes and reads it: the
-- work role, which writes runs and command answers, cannot grant a run
-- what nobody asked for. A grant serves its run until it expires (the
-- longest an answer stays open, pushed on when a person decides its
-- confirmation); it goes with the runs' retention and an erased account.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE assistant.run_tool_grants (
    run_id       uuid PRIMARY KEY,
    requested_by uuid NOT NULL,
    assistant_id uuid NOT NULL,
    channel_id   uuid,
    contexts     text[] NOT NULL,
    key_id       uuid,
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL
);
CREATE INDEX run_tool_grants_requested_by ON assistant.run_tool_grants (requested_by);
CREATE INDEX run_tool_grants_created_at ON assistant.run_tool_grants (created_at);
GRANT SELECT, INSERT, DELETE ON assistant.run_tool_grants TO aiyori_app;
GRANT UPDATE (expires_at) ON assistant.run_tool_grants TO aiyori_app;
