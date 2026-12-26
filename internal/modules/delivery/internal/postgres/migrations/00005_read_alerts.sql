-- The alerts push shows on a person's browsers, so that a conversation
-- read on one device closes them on the others: the last of each
-- conversation, as its alerts share one tag and replace each other.
-- read_at is set once its place was read and until a push told the
-- browsers. id is the push's own, which the browser keeps with the alert.
-- withdraws_at is when a subscription's browser last said that its worker
-- closes alerts on a push that shows nothing: it holds while it equals
-- renewed_at, so a renewal by the release before this one, whose worker
-- does not, ends it. withdrawn counts those pushes, which browsers allow
-- only few of, and withdrawn_at is the last. The release before neither
-- reads nor writes any of it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE delivery.alerts (
    id             uuid NOT NULL,
    user_id        uuid NOT NULL,
    channel_id     uuid NOT NULL,
    thread_root_id uuid,
    message_id     uuid NOT NULL,
    shown_at       timestamptz NOT NULL,
    read_at        timestamptz,
    PRIMARY KEY (user_id, channel_id)
);
CREATE INDEX alerts_shown ON delivery.alerts (shown_at);
GRANT SELECT, INSERT, DELETE, UPDATE (id, thread_root_id, message_id, shown_at, read_at) ON delivery.alerts TO aiyori_app;
ALTER TABLE delivery.push_subscriptions
    ADD COLUMN withdraws_at timestamptz,
    ADD COLUMN withdrawn smallint NOT NULL DEFAULT 0,
    ADD COLUMN withdrawn_at timestamptz;
GRANT UPDATE (withdraws_at, withdrawn, withdrawn_at) ON delivery.push_subscriptions TO aiyori_app;
