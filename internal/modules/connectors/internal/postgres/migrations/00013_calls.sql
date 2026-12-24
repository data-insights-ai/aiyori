-- The calls workflows' connector steps make (docs/explanation/workflows.md,
-- "Autonomy"): the api adds one and lets it go on, the work role calls a
-- remote server's tool, which alone opens its tokens, the api a built-in
-- connector's. A call holds its input until it is answered, and its
-- answer until the workflow read it; people are those whose words the
-- input may hold, whom an erasure finds it by, filled the inputs that hold
-- data. digest is what it asks a yes for, which allows nothing else. The release before
-- neither reads nor writes the table.

-- +goose Up
CREATE TABLE connectors.calls (
    id         uuid PRIMARY KEY,
    server_id  uuid NOT NULL,
    tool       text NOT NULL,
    input      jsonb NOT NULL,
    channel_id uuid,
    person_id  uuid,
    guests     boolean NOT NULL,
    depth      integer NOT NULL,
    people     uuid[] NOT NULL,
    filled     text[] NOT NULL,
    state      text NOT NULL CHECK (state IN ('queued', 'running', 'asks', 'succeeded', 'failed')),
    allowed    boolean NOT NULL DEFAULT false,
    guarded    boolean NOT NULL DEFAULT false,
    tool_group text NOT NULL DEFAULT '',
    recipients text[] NOT NULL DEFAULT '{}',
    digest     text NOT NULL DEFAULT '',
    answer     text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    changed_at timestamptz NOT NULL
);
CREATE INDEX calls_created ON connectors.calls (created_at);

GRANT SELECT, INSERT, DELETE ON connectors.calls TO aiyori_app;
GRANT UPDATE (state, allowed, guests, guarded, tool_group, recipients, digest, input, answer, people, person_id, changed_at) ON connectors.calls TO aiyori_app;
GRANT SELECT ON connectors.calls TO aiyori_work;
GRANT UPDATE (state, guarded, tool_group, recipients, digest, input, answer, changed_at) ON connectors.calls TO aiyori_work;
