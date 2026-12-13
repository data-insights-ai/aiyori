-- A channel's owners (OwnersOfChannel), found without reading its other
-- members: partial, so it holds the few owners of each channel. An index
-- only; the release before reads past it.
-- Not CONCURRENTLY: each migration runs in a transaction, which forbids it.
-- The lock waits at most a few seconds behind a running query, as in 00013.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE INDEX members_owners ON chat.members (channel_id) WHERE role = 'owner';
