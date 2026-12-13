-- The module queues the switches paused (internal/app/switches, Queues):
-- only these are resumed once their module is on again, so a queue an
-- operator paused by hand stays paused. The api and the work role each
-- pause and resume the queues their own client works. The table is
-- created only if missing, since a database may have it from an earlier
-- form of 00001_switches.sql; the grant is the same either way.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE IF NOT EXISTS switches.paused_queues (
    queue     text PRIMARY KEY,
    module    text NOT NULL,
    paused_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, DELETE ON switches.paused_queues TO aiyori_app, aiyori_work;
