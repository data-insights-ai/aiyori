-- The people whose push level for a conversation may be all
-- (PushAllCandidates): every new message looks for them, not through its
-- conversation's members, so each index holds only their rows. Indexes
-- only; the release before reads past them.
-- Not CONCURRENTLY: each migration runs in a transaction, which forbids it.
-- The lock waits at most a few seconds behind a running query.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE INDEX settings_push_all ON notify.settings (user_id)
    WHERE push_level = 'all' OR (push_level IS NULL AND level = 'all');
CREATE INDEX channel_settings_push_all ON notify.channel_settings (channel_id, user_id)
    WHERE push_level = 'all' OR (push_level IS NULL AND level = 'all');
