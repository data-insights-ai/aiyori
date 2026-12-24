-- What the triggers quiet and form keep between events
-- (docs/explanation/workflows.md, "Triggers"). Two new tables, which the
-- release before neither reads nor writes.
--
-- quiets: the new messages of people in a place since a quiet trigger
-- last fired there: the ids it counts, at most as many as it needs, the
-- first and the newest with their times, and the trigger's minutes. A row
-- stays after it fired with fired, the newest message then, so a message
-- delivered twice counts once.
--
-- forms: the standing form a form trigger keeps in a place. It names its
-- workflow without a foreign key: a form whose workflow is gone is still
-- to be closed in the chat, by poster_id.
--
-- asks.effect_id: the effect of the step that asks, where a connector
-- call's question, one message per person asked, is not the effect itself;
-- NULL, as the release before leaves it, says the message is.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE workflows.quiets (
    workflow_id      uuid NOT NULL REFERENCES workflows.workflows (id) ON DELETE CASCADE,
    channel_id       uuid NOT NULL,
    version          integer NOT NULL,
    message_ids      uuid[] NOT NULL,
    first_at         timestamptz NOT NULL,
    last_id          uuid NOT NULL,
    last_at          timestamptz NOT NULL,
    fired            uuid,
    quiet_minutes    integer NOT NULL,
    min_messages     integer NOT NULL,
    max_wait_minutes integer NOT NULL,
    PRIMARY KEY (workflow_id, channel_id)
);
GRANT SELECT, INSERT ON workflows.quiets TO aiyori_app;
GRANT UPDATE (version, message_ids, first_at, last_id, last_at, fired, quiet_minutes, min_messages, max_wait_minutes)
    ON workflows.quiets TO aiyori_app;

CREATE TABLE workflows.forms (
    workflow_id uuid NOT NULL,
    channel_id  uuid NOT NULL,
    version     integer NOT NULL,
    message_id  uuid NOT NULL UNIQUE,
    poster_id   uuid,
    created_at  timestamptz NOT NULL,
    PRIMARY KEY (workflow_id, channel_id)
);
GRANT SELECT, INSERT, DELETE, UPDATE (poster_id) ON workflows.forms TO aiyori_app;

ALTER TABLE workflows.asks ADD COLUMN effect_id uuid;
