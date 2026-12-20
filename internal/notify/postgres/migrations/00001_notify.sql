-- The notify module: each person's notification settings, their
-- overrides per conversation, and the notifications in their notification
-- center. Notifications hold identifiers only, never message text. People
-- are identity's and conversations chat's; their ids here are not foreign
-- keys across schemas.

-- +goose Up
CREATE SCHEMA notify;
GRANT USAGE ON SCHEMA notify TO aiyori_app;

-- A row exists once a person changed a setting; until then the defaults
-- in internal/notify apply. A deleted account's settings go with its
-- notifications and overrides (docs/adr/0016-retention-and-personal-data.md).
CREATE TABLE notify.settings (
    user_id          uuid PRIMARY KEY,
    level            text NOT NULL CHECK (level IN ('all', 'mentions', 'nothing')),
    keywords         text[] NOT NULL DEFAULT '{}' CHECK (cardinality(keywords) <= 20),
    time_zone        text NOT NULL CHECK (length(time_zone) BETWEEN 1 AND 64),
    schedule_enabled boolean NOT NULL DEFAULT false,
    -- The hours per weekday notifications alert in, as JSON:
    -- [{"day":1,"start":540,"end":1020}], minutes after midnight.
    schedule         jsonb NOT NULL DEFAULT '[]',
    dnd_until        timestamptz,
    updated_at       timestamptz NOT NULL,
    -- Whether the person appears offline to everyone else: chat's
    -- presence answers offline for them and tells nobody of their
    -- connections and activity.
    appear_offline   boolean NOT NULL DEFAULT false
);
GRANT SELECT, INSERT, DELETE, UPDATE (level, keywords, time_zone, schedule_enabled, schedule, dnd_until, updated_at, appear_offline)
    ON notify.settings TO aiyori_app;

-- A row exists only while a conversation differs from the person's
-- settings: a level of its own or muted.
CREATE TABLE notify.channel_settings (
    user_id    uuid NOT NULL,
    channel_id uuid NOT NULL,
    level      text CHECK (level IN ('all', 'mentions', 'nothing')),
    muted      boolean NOT NULL,
    PRIMARY KEY (user_id, channel_id)
);
CREATE INDEX channel_settings_channel ON notify.channel_settings (channel_id);
GRANT SELECT, INSERT, DELETE, UPDATE (level, muted) ON notify.channel_settings TO aiyori_app;

-- The id is a UUIDv7, so ordering by id is ordering by time. A request
-- reaches each recipient once: the outbox relay may deliver it again.
-- Notifications are kept for a while, not for ever
-- (docs/explanation/notifications.md): the api deletes read ones after
-- NOTIFY_READ_RETENTION and all after NOTIFY_RETENTION. A deleted
-- message's notifications are marked read by its id; a channel's
-- retention deletes the notifications about it, found by the channel.
CREATE TABLE notify.notifications (
    id             uuid PRIMARY KEY,
    recipient_id   uuid NOT NULL,
    request_id     uuid NOT NULL,
    -- observerPaused tells the workspace's admins that billing refused the
    -- calls of a channel's observer, so it pauses observing there (docs/explanation/assistants.md#who-pays); actionItem puts a channel's confirmed action item into its
    -- owner's inbox (internal/memory).
    source         text NOT NULL CHECK (source IN ('mention', 'direct', 'threadReply', 'keyword', 'reminder', 'assistant', 'observerPaused', 'actionItem')),
    channel_id     uuid,
    message_id     uuid,
    thread_root_id uuid,
    actor_id       uuid,
    created_at     timestamptz NOT NULL,
    read_at        timestamptz,
    silenced_by    text CHECK (silenced_by IN ('doNotDisturb', 'muted', 'level')),
    -- What an assistant's notification is about: its answer waits for the
    -- person to confirm a tool call (AI-10), or it failed. A waiting one
    -- stays unread while the person reads the thread, until the answer
    -- goes on.
    answer         text CHECK (answer IN ('waiting', 'failed')),
    UNIQUE (recipient_id, request_id)
);
CREATE INDEX notifications_recipient ON notify.notifications (recipient_id, id DESC);
CREATE INDEX notifications_unread ON notify.notifications (recipient_id, channel_id) WHERE read_at IS NULL;
CREATE INDEX notifications_created ON notify.notifications (created_at);
CREATE INDEX notifications_message ON notify.notifications (message_id) WHERE read_at IS NULL;
-- The prune deletes read notifications by read_at; only read ones have it.
CREATE INDEX notifications_read ON notify.notifications (read_at) WHERE read_at IS NOT NULL;
CREATE INDEX notifications_channel ON notify.notifications (channel_id, created_at) WHERE channel_id IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (read_at) ON notify.notifications TO aiyori_app;
