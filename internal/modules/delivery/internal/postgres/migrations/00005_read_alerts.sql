-- The alerts push shows on a person's browsers, so that a conversation
-- read on one device closes them on the others: the last of each
-- conversation, as its alerts share one tag and replace each other.
-- read_at is set once its place was read and until a push told the
-- browsers. A subscription says whether its browser's worker closes alerts
-- on a push that shows nothing (withdraws) and counts those sent to it,
-- which browsers allow only few of. The release before this one neither
-- reads nor writes any of it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE delivery.alerts (
    user_id        uuid NOT NULL,
    channel_id     uuid NOT NULL,
    thread_root_id uuid,
    message_id     uuid NOT NULL,
    shown_at       timestamptz NOT NULL,
    read_at        timestamptz,
    PRIMARY KEY (user_id, channel_id)
);
CREATE INDEX alerts_shown ON delivery.alerts (shown_at);
GRANT SELECT, INSERT, DELETE, UPDATE (thread_root_id, message_id, shown_at, read_at) ON delivery.alerts TO aiyori_app;
ALTER TABLE delivery.push_subscriptions
    ADD COLUMN withdraws boolean NOT NULL DEFAULT false,
    ADD COLUMN withdrawn smallint NOT NULL DEFAULT 0,
    ADD COLUMN withdrawn_since timestamptz;
GRANT UPDATE (withdraws, withdrawn, withdrawn_since) ON delivery.push_subscriptions TO aiyori_app;
