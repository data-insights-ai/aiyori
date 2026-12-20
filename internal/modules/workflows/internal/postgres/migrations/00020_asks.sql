-- asks: the people an ask step waits for (docs/adr/0037-workflows.md,
-- steps), so each finds its question among what waits for them
-- (listProposals, kind ask) and answers at its message. A row goes once
-- the person answered or the step ended; one of a run that ended is left
-- out by the step's state and goes with the run. A new table, which the
-- release before neither reads nor writes: its asks wait unlisted.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE workflows.asks (
    message_id     uuid NOT NULL,
    person_id      uuid NOT NULL,
    run_id         uuid NOT NULL REFERENCES workflows.runs (id) ON DELETE CASCADE,
    channel_id     uuid NOT NULL,
    thread_root_id uuid,
    account_id     uuid NOT NULL,
    created_at     timestamptz NOT NULL,
    expires_at     timestamptz NOT NULL,
    PRIMARY KEY (message_id, person_id)
);
CREATE INDEX asks_person ON workflows.asks (person_id, created_at, message_id);
CREATE INDEX asks_run ON workflows.asks (run_id);
GRANT SELECT, INSERT, DELETE ON workflows.asks TO aiyori_app;
