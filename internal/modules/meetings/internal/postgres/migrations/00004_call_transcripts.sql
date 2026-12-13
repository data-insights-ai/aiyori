-- Google Meet transcripts of the calls people start with /meet in a
-- channel. The admin names the Pub/Sub topic Google publishes the calls'
-- events to and the service account its push subscription signs with;
-- the app's account posts the transcripts. A followed call keeps its
-- Workspace Events subscription, renewed before it lapses, and goes with
-- its person's connection; each transcript Google announces is an import
-- of the call (the queue and its log, without content). The release
-- before reads none of the new columns or tables.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE meetings.apps
    ADD COLUMN pubsub_topic text CHECK (pubsub_topic ~ '^projects/[a-z][a-z0-9-]{4,28}[a-z0-9]/topics/[A-Za-z][A-Za-z0-9._~+%-]{2,254}$'),
    ADD COLUMN push_account text CHECK (char_length(push_account) BETWEEN 3 AND 254),
    -- The service account that posts the transcripts, made once.
    ADD COLUMN account_id uuid,
    ADD CONSTRAINT apps_push_check CHECK ((pubsub_topic IS NULL) = (push_account IS NULL));
GRANT UPDATE (pubsub_topic, push_account, account_id) ON meetings.apps TO aiyori_app;

CREATE TABLE meetings.calls (
    id            uuid PRIMARY KEY,
    user_id       uuid NOT NULL,
    tool          text NOT NULL,
    channel_id    uuid NOT NULL,
    -- The API key that started the call: the summary does no more than it
    -- may (ADR 0009); NULL for a browser session.
    key_id        uuid,
    space         text NOT NULL CHECK (space ~ '^spaces/[A-Za-z0-9_-]{1,128}$'),
    title         text NOT NULL CHECK (char_length(title) <= 200),
    subscription  text CHECK (subscription ~ '^subscriptions/[A-Za-z0-9_.-]{1,255}$'),
    expires_at    timestamptz,
    -- When the worker next subscribes or renews.
    due_at        timestamptz NOT NULL,
    -- After this the call is no longer followed and goes.
    follow_until  timestamptz NOT NULL,
    created_at    timestamptz NOT NULL,
    UNIQUE (tool, space),
    FOREIGN KEY (user_id, tool) REFERENCES meetings.connections (user_id, tool) ON DELETE CASCADE
);
CREATE INDEX calls_due ON meetings.calls (due_at);
CREATE INDEX calls_follow ON meetings.calls (follow_until);
CREATE INDEX calls_user ON meetings.calls (user_id, tool);
CREATE INDEX calls_subscription ON meetings.calls (subscription);
GRANT SELECT, INSERT, DELETE, UPDATE (subscription, expires_at, due_at) ON meetings.calls TO aiyori_app;

CREATE TABLE meetings.call_imports (
    id              uuid PRIMARY KEY,
    call_id         uuid NOT NULL REFERENCES meetings.calls (id) ON DELETE CASCADE,
    transcript      text NOT NULL CHECK (transcript ~ '^conferenceRecords/[A-Za-z0-9_-]{1,128}/transcripts/[A-Za-z0-9_-]{1,128}$'),
    status          text NOT NULL CHECK (status IN ('pending', 'imported', 'failed', 'skipped')),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    error           text CHECK (char_length(error) <= 200),
    message_id      uuid,
    next_attempt_at timestamptz,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    CHECK ((status = 'pending') = (next_attempt_at IS NOT NULL)),
    UNIQUE (call_id, transcript)
);
CREATE INDEX call_imports_due ON meetings.call_imports (next_attempt_at) WHERE status = 'pending';
GRANT SELECT, INSERT, DELETE, UPDATE (status, attempts, error, message_id, next_attempt_at, updated_at)
    ON meetings.call_imports TO aiyori_app;
