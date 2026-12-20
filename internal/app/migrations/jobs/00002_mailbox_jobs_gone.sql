-- contract: v0.1.32 the team mailboxes module is gone (docs/explanation/connectors.md), so nothing works its queue of core events any more; its jobs would wait in River for ever
-- The mailboxes module heard chat's message.deleted through River on
-- the queue heard_mailboxes (app.heardQueue). No worker serves that queue
-- now, so its jobs never run, never finish and are never cleaned up.
-- This set runs after River's own migrations, so jobs.river_job exists,
-- also on a new database, where the delete finds nothing.

-- +goose Up
SET LOCAL lock_timeout = '5s';
DELETE FROM jobs.river_job WHERE queue = 'heard_mailboxes';
DELETE FROM jobs.river_queue WHERE name = 'heard_mailboxes';
