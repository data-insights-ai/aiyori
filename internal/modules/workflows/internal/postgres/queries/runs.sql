-- name: VersionOf :one
SELECT definition FROM workflows.versions WHERE workflow_id = $1 AND version = $2;

-- name: Triggered :many
-- The enabled workflows with an owner whose current trigger is of a kind
-- and listens in a channel: the place it names, else its own channel.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.enabled AND w.owner_id IS NOT NULL
  AND v.definition -> 'trigger' ->> 'kind' = sqlc.arg(kind)::text
  AND coalesce(v.definition -> 'trigger' ->> 'place', w.channel_id::text) = sqlc.arg(channel_id)::uuid::text
ORDER BY w.created_at, w.id;

-- name: LockWorkflowRuns :exec
-- Serializes starting a workflow's runs until the transaction ends, so
-- counting and adding is one step on every replica.
SELECT pg_advisory_xact_lock(hashtextextended('workflow-runs:' || sqlc.arg(workflow_id)::uuid::text, 0));

-- name: RunByTrigger :one
SELECT * FROM workflows.runs WHERE workflow_id = $1 AND trigger_key = $2;

-- name: CountRunsSince :one
SELECT count(*) FROM workflows.runs WHERE workflow_id = $1 AND created_at > sqlc.arg(since) AND state <> 'skipped';

-- name: CountOpenRuns :one
SELECT count(*) FROM workflows.runs WHERE workflow_id = $1 AND state IN ('running', 'waiting');

-- name: InsertRun :exec
INSERT INTO workflows.runs (id, workflow_id, version, channel_id, state, trigger, trigger_key, started_by, depth, data,
    position, wait_until, deadline, error, created_at, updated_at, ended_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17);

-- name: Run :one
SELECT * FROM workflows.runs WHERE id = $1;

-- name: RunForUpdate :one
SELECT * FROM workflows.runs WHERE id = $1 FOR UPDATE;

-- name: Runs :many
SELECT * FROM workflows.runs
WHERE workflow_id = $1 AND (sqlc.arg(before)::uuid = '00000000-0000-0000-0000-000000000000' OR id < sqlc.arg(before)::uuid)
ORDER BY id DESC
LIMIT $2;

-- name: RunsStartedBy :many
SELECT * FROM workflows.runs WHERE started_by = $1 ORDER BY id;

-- name: UnnameRuns :exec
UPDATE workflows.runs SET started_by = NULL WHERE started_by = $1;

-- name: UpdateRun :exec
UPDATE workflows.runs
SET state = $2, data = $3, position = $4, wait_until = $5, error = $6, updated_at = $7, ended_at = $8
WHERE id = $1;

-- name: OldestQueued :one
SELECT * FROM workflows.runs WHERE workflow_id = $1 AND state = 'queued' ORDER BY created_at, id LIMIT 1 FOR UPDATE;

-- name: RunSteps :many
SELECT * FROM workflows.run_steps WHERE run_id = $1 ORDER BY started_at, path;

-- name: RunStep :one
SELECT * FROM workflows.run_steps WHERE run_id = $1 AND path = $2;

-- name: InsertRunStep :exec
INSERT INTO workflows.run_steps (run_id, path, step_id, kind, state, effect_id, error, started_at, ended_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: UpdateRunStep :exec
UPDATE workflows.run_steps SET state = $3, effect_id = $4, error = $5, started_at = $6, ended_at = $7
WHERE run_id = $1 AND path = $2;

-- name: WakeRuns :many
-- Claims waiting runs whose wait or deadline passed, skipping those
-- another transaction holds, and makes them running.
UPDATE workflows.runs r SET state = 'running', wait_until = NULL, updated_at = sqlc.arg(now)
WHERE r.id IN (
    SELECT d.id FROM workflows.runs d
    WHERE d.state = 'waiting' AND (d.wait_until <= sqlc.arg(now) OR d.deadline <= sqlc.arg(now))
    ORDER BY d.wait_until
    LIMIT sqlc.arg(max_runs)
    FOR UPDATE SKIP LOCKED
)
RETURNING r.id, r.workflow_id, r.channel_id;

-- name: LastEnded :many
SELECT state FROM workflows.runs WHERE workflow_id = $1 AND ended_at IS NOT NULL AND state <> 'skipped'
ORDER BY ended_at DESC, id DESC LIMIT $2;

-- name: DueSchedule :one
-- One enabled workflow with a schedule trigger whose next time is
-- unknown, of an older version, or due; another replica's is skipped.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id,
    s.due_at AS due_at, s.version AS due_version
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
LEFT JOIN workflows.schedules s ON s.workflow_id = w.id
WHERE w.enabled AND w.owner_id IS NOT NULL AND v.definition -> 'trigger' ->> 'kind' = 'schedule'
  AND (s.workflow_id IS NULL OR s.version <> w.version OR s.due_at <= sqlc.arg(now))
ORDER BY s.due_at NULLS FIRST, w.id
LIMIT 1
FOR UPDATE OF w SKIP LOCKED;

-- name: SetSchedule :exec
INSERT INTO workflows.schedules (workflow_id, version, due_at) VALUES ($1, $2, $3)
ON CONFLICT (workflow_id) DO UPDATE SET version = excluded.version, due_at = excluded.due_at;

-- name: SetAccount :one
-- Gives the workflow its account unless it has one; returns the one it has.
UPDATE workflows.workflows SET account_id = coalesce(account_id, sqlc.arg(account_id))
WHERE id = $1
RETURNING account_id;
