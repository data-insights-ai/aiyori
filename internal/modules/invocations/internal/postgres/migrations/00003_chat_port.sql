-- Chat asks the module about every agent a message asks, in the
-- transaction that stores the message or opens the answer, in the api
-- and in the work role, and closes the invocation with the answer (ADR
-- 0040): a member's call reads as a member does, so only the others are
-- read by their grant (member); a thread grant reads the thread the
-- asking message is in (thread_root_id). Expand-only: new columns with
-- defaults, an index and grants.

-- Not CONCURRENTLY: each migration runs in a transaction, which forbids
-- it; the table is small and the lock waits at most a few seconds.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE invocations.invocations
    ADD COLUMN member boolean NOT NULL DEFAULT false,
    ADD COLUMN thread_root_id uuid;
CREATE INDEX invocations_open_reply ON invocations.invocations (reply_id) WHERE closed_at IS NULL;
GRANT SELECT ON invocations.settings TO aiyori_app;
GRANT USAGE ON SCHEMA invocations TO aiyori_work;
GRANT SELECT, INSERT, UPDATE (outcome, closed_at) ON invocations.invocations TO aiyori_work;
GRANT SELECT, UPDATE (ended_at, end_reason) ON invocations.handles TO aiyori_work;
GRANT SELECT ON invocations.settings, invocations.switches, invocations.policies TO aiyori_work;
