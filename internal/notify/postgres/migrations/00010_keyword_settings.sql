-- The people who have keywords (KeywordSettings): a message looks for
-- its keyword matches among them, not among its conversation's members,
-- so the index holds only their rows. An index only; the release before
-- reads past it.
-- Not CONCURRENTLY: each migration runs in a transaction, which forbids it.
-- The lock waits at most a few seconds behind a running query.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE INDEX settings_keywords ON notify.settings (user_id) WHERE keywords <> '{}';
