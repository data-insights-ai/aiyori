-- The scheduled messages module: a message to post as its author at
-- send_at. Channel, message and user ids are chat's and identity's; they
-- are not foreign keys across schemas. key_id is the API key it was
-- scheduled with, if one was: the post is made with what that key may do
-- then, so it ends with the key. The table is the round's queue:
-- message_id is the id the current send attempt posts with, claimed_until
-- when another instance may retry it. A sent message is deleted; a
-- refused one stays as failed with its reason.

-- +goose Up
CREATE SCHEMA scheduledmessages;
GRANT USAGE ON SCHEMA scheduledmessages TO aiyori_app;

CREATE TABLE scheduledmessages.messages (
    id              uuid PRIMARY KEY,
    user_id         uuid NOT NULL,
    key_id          uuid,
    channel_id      uuid NOT NULL,
    thread_root_id  uuid,
    also_in_channel boolean NOT NULL DEFAULT false,
    markdown        text NOT NULL CHECK (length(markdown) BETWEEN 1 AND 40000),
    send_at         timestamptz NOT NULL,
    state           text NOT NULL CHECK (state IN ('scheduled', 'failed')),
    failure         text CHECK (failure IN ('access_lost', 'account_disabled', 'channel_archived', 'thread_unavailable', 'notify_all_refused')),
    message_id      uuid,
    claimed_until   timestamptz,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    CHECK ((state = 'failed') = (failure IS NOT NULL)),
    CHECK (also_in_channel = false OR thread_root_id IS NOT NULL)
);
CREATE INDEX messages_due ON scheduledmessages.messages (send_at) WHERE state = 'scheduled';
CREATE INDEX messages_user ON scheduledmessages.messages (user_id, id);
GRANT SELECT, INSERT, UPDATE (markdown, send_at, state, failure, message_id, claimed_until, updated_at), DELETE
    ON scheduledmessages.messages TO aiyori_app;
