-- The retention of run data (docs/adr/0037-workflows.md, "Retention"):
-- the compliance sweep empties the data of runs that ended before their
-- channel's retention, oldest first; runs_expiring finds those not
-- emptied yet. States, times and steps stay.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE INDEX runs_expiring ON workflows.runs (ended_at) WHERE ended_at IS NOT NULL AND data <> '{}'::jsonb;
