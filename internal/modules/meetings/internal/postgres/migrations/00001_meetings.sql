-- The meetings module (docs/adr/0018-feature-modules.md): the meeting
-- tools an admin set up with the workspace's app at each, the channels
-- connected to an account at a tool (feeds) and the transcripts each
-- brings (imports: the queue and its log, without content). The
-- transcripts themselves are chat messages. Channel, message and account
-- ids belong to chat and identity; they are not foreign keys across
-- schemas. A sign-in that waits for a tool's answer is rho-kit's OAuth
-- state in Redis, not a row.

-- +goose Up
CREATE SCHEMA meetings;
GRANT USAGE ON SCHEMA meetings TO aiyori_app;

CREATE TABLE meetings.apps (
    tool       text PRIMARY KEY CHECK (tool IN ('zoom')),
    client_id  text NOT NULL CHECK (char_length(client_id) BETWEEN 1 AND 256),
    -- The client and webhook secrets, sealed under SECRETS_KEK.
    sealed     bytea NOT NULL,
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE, UPDATE (client_id, sealed, updated_by, updated_at) ON meetings.apps TO aiyori_app;

CREATE TABLE meetings.feeds (
    id             uuid PRIMARY KEY,
    channel_id     uuid NOT NULL,
    -- A tool is removed only once no channel is connected to it.
    tool           text NOT NULL REFERENCES meetings.apps (tool),
    -- The service account that posts the transcripts.
    account_id     uuid NOT NULL,
    assistant_id   uuid,
    meeting_id     text CHECK (meeting_id ~ '^[A-Za-z0-9+/=_-]{1,64}$'),
    remote_user_id text NOT NULL CHECK (char_length(remote_user_id) BETWEEN 1 AND 256),
    -- The OAuth tokens, sealed under AI_KEYS_KEK bound to the feed.
    sealed         bytea NOT NULL,
    expires_at     timestamptz,
    -- When the tokens were last issued: a refresh token that sits too
    -- long expires at the tool (Zoom: 90 days), so the worker renews old
    -- ones; refused_at is when the tool refused a renewal, and the
    -- channel must be connected again.
    refreshed_at   timestamptz NOT NULL,
    refused_at     timestamptz,
    created_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL
);
CREATE INDEX feeds_channel ON meetings.feeds (channel_id, id);
CREATE INDEX feeds_user ON meetings.feeds (tool, remote_user_id);
CREATE INDEX feeds_creator ON meetings.feeds (created_by);
CREATE INDEX feeds_refresh ON meetings.feeds (refreshed_at) WHERE refused_at IS NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (assistant_id, meeting_id, sealed, expires_at, refreshed_at, refused_at)
    ON meetings.feeds TO aiyori_app;

CREATE TABLE meetings.imports (
    id              uuid PRIMARY KEY,
    feed_id         uuid NOT NULL REFERENCES meetings.feeds (id) ON DELETE CASCADE,
    channel_id      uuid NOT NULL,
    meeting_id      text NOT NULL CHECK (meeting_id ~ '^[A-Za-z0-9+/=_-]{1,64}$'),
    status          text NOT NULL CHECK (status IN ('pending', 'imported', 'failed', 'skipped')),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    error           text CHECK (char_length(error) <= 200),
    -- The transcript's first message, fixed at the first attempt.
    message_id      uuid,
    -- The occurrence the tool answered with: a meeting asked for by its ID
    -- and by its instance's UUID is still imported once.
    instance        text CHECK (char_length(instance) BETWEEN 1 AND 256),
    next_attempt_at timestamptz,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    CHECK ((status = 'pending') = (next_attempt_at IS NOT NULL)),
    UNIQUE (feed_id, meeting_id),
    UNIQUE (feed_id, instance)
);
CREATE INDEX imports_log ON meetings.imports (feed_id, id);
CREATE INDEX imports_due ON meetings.imports (next_attempt_at) WHERE status = 'pending';
CREATE INDEX imports_age ON meetings.imports (created_at);
GRANT SELECT, INSERT, DELETE, UPDATE (status, attempts, error, message_id, instance, next_attempt_at, updated_at)
    ON meetings.imports TO aiyori_app;
