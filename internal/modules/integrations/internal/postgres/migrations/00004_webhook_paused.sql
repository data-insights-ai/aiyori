-- A channel owner's webhook pauses when its creator's account is disabled
-- or leaves the webhook's channel: it neither delivers nor accepts posts
-- until an owner of the channel or an admin resumes it and so becomes its
-- creator.

-- +goose Up
SET LOCAL lock_timeout = '5s';
-- paused_notified: the owners the pause told, whose notices the resume
-- settles, though they may no longer be owners or members by then.
ALTER TABLE integrations.integrations ADD COLUMN paused_at timestamptz,
    ADD COLUMN paused_notified uuid[] NOT NULL DEFAULT '{}';
GRANT UPDATE (paused_at, paused_notified, created_by) ON integrations.integrations TO aiyori_app;
