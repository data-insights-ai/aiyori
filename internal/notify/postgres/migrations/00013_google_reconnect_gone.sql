-- contract: v0.1.34 the notices to connect Google again (googleReconnect) are deleted; after a rollback the release before misses those it wrote, and its move of the Google connections, finished on every host, writes no new one
-- The move of the Google connections from before Google became a
-- built-in connector is finished (docs/explanation/connectors.md): nothing tells a person to
-- connect Google again any more (googleReconnect), so those
-- notifications are deleted. The source's check keeps the value, so the
-- release before, which may still write one, runs on this schema.

-- +goose Up
SET LOCAL lock_timeout = '5s';
DELETE FROM notify.notifications WHERE source = 'googleReconnect';
