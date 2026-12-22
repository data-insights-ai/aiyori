-- An export is written in steps, so one of any size ends and a restart
-- loses one step's work at most: how many are saved, how many were begun
-- since without saving, and when the last began or was saved. NULL is an
-- export without steps, as the release before writes every one: it reads
-- and changes none of these columns, and leaves an export of saved steps
-- to the release that wrote them, as it takes up only queued ones.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE holds.exports ADD COLUMN steps integer NOT NULL DEFAULT 0;
ALTER TABLE holds.exports ADD COLUMN failures integer NOT NULL DEFAULT 0;
ALTER TABLE holds.exports ADD COLUMN progressed_at timestamptz;
GRANT UPDATE (steps, failures, progressed_at) ON holds.exports TO aiyori_app;
