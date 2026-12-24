-- Workflows somebody proposed to a person (docs/explanation/workflows.md,
-- "Proposed by an assistant"): a draft nobody but person_id sees, which
-- runs nothing until they enable it. It then becomes a workflow of the
-- draft's id, and the row goes. A table of its own, so no trigger, command,
-- count or list of the workflows, and nothing of the release before, ever
-- finds one.
--
-- channel_id is the channel it would belong to, NULL for the person's own.
-- foreign_input are the URLs and mentions of it the person did not write,
-- with where the assistant read them (internal/chat/foreign).

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE workflows.drafts (
    id            uuid PRIMARY KEY,
    person_id     uuid NOT NULL,
    channel_id    uuid,
    name          text NOT NULL,
    definition    jsonb NOT NULL CHECK (octet_length(definition::text) <= 524288),
    autonomy      text NOT NULL CHECK (autonomy IN ('act', 'propose')),
    version       integer NOT NULL CHECK (version > 0),
    proposed_by   uuid,
    foreign_input jsonb NOT NULL,
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL
);
CREATE INDEX drafts_person ON workflows.drafts (person_id, created_at, id);
CREATE INDEX drafts_created ON workflows.drafts (created_at);
CREATE INDEX drafts_proposed_by ON workflows.drafts (proposed_by);
GRANT SELECT, INSERT, DELETE ON workflows.drafts TO aiyori_app;
GRANT UPDATE (name, definition, autonomy, version, foreign_input, updated_at, proposed_by) ON workflows.drafts TO aiyori_app;
