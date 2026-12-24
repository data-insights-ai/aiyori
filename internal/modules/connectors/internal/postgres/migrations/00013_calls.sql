-- The calls workflows' connector steps make (docs/explanation/workflows.md,
-- "Autonomy"): the api adds one and lets it go on, the work role calls a
-- remote server's tool, which alone opens its tokens, the api a built-in
-- connector's. A call holds its input until it is answered, and its
-- answer until the workflow's step took it; a step that waits for it no
-- more, and a workflow that is deleted, end it, and it holds no word from
-- then on (ended). people are those whose words the input may hold, whom an
-- erasure finds it by, filled the inputs that hold data. digest is what it
-- asks a yes for, which allows nothing else. The row stays until no run
-- could make the call again. The release before neither reads nor writes
-- the table.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE connectors.calls (
    id          uuid PRIMARY KEY,
    server_id   uuid NOT NULL,
    workflow_id uuid NOT NULL,
    tool        text NOT NULL,
    input       jsonb NOT NULL,
    channel_id  uuid,
    person_id   uuid,
    guests      boolean NOT NULL,
    depth       integer NOT NULL,
    people      uuid[] NOT NULL,
    filled      text[] NOT NULL,
    state       text NOT NULL CHECK (state IN ('queued', 'running', 'asks', 'succeeded', 'failed')),
    allowed     boolean NOT NULL DEFAULT false,
    guarded     boolean NOT NULL DEFAULT false,
    tool_group  text NOT NULL DEFAULT '',
    recipients  text[] NOT NULL DEFAULT '{}',
    digest      text NOT NULL DEFAULT '',
    account     text NOT NULL DEFAULT '',
    ended       boolean NOT NULL DEFAULT false,
    answer      text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL,
    changed_at  timestamptz NOT NULL
);
CREATE INDEX calls_created ON connectors.calls (created_at);
CREATE INDEX calls_workflow ON connectors.calls (workflow_id);

GRANT SELECT, INSERT, DELETE ON connectors.calls TO aiyori_app;
GRANT UPDATE (state, allowed, guests, guarded, tool_group, recipients, digest, account, ended, input, answer, people, person_id, changed_at)
    ON connectors.calls TO aiyori_app;
GRANT SELECT ON connectors.calls TO aiyori_work;
GRANT UPDATE (state, guarded, tool_group, recipients, digest, account, input, answer, changed_at) ON connectors.calls TO aiyori_work;
