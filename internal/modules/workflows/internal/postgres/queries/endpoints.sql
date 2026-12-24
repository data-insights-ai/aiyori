-- name: InsertConfirmation :exec
INSERT INTO workflows.confirmations (workflow_id, version, confirmed_by, confirmed_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: ConfirmedBy :many
SELECT confirmed_by FROM workflows.confirmations WHERE workflow_id = $1 AND version = $2 ORDER BY confirmed_by;

-- name: UnnameConfirmations :exec
DELETE FROM workflows.confirmations WHERE confirmed_by = $1;

-- name: DeleteConfirmations :exec
DELETE FROM workflows.confirmations WHERE workflow_id = $1;

-- name: WakeVersion :many
-- Wakes the waiting runs of a version, as WakeStep does one: each step
-- that waits reads again what it waits for, and waits on.
UPDATE workflows.runs r SET state = 'running', wait_until = NULL,
    updated_at = greatest(sqlc.arg(now)::timestamptz, r.updated_at + interval '1 microsecond')
WHERE r.workflow_id = sqlc.arg(workflow_id) AND r.version = sqlc.arg(version) AND r.state = 'waiting' AND r.deadline > sqlc.arg(now)
RETURNING r.id;

-- name: StepOfEffect :one
-- The step that has the effect, a message it posted, with its run, also
-- after the run went on: whose buttons someone pressed, whose poll closed.
SELECT r.id AS run_id, r.workflow_id, r.version, r.channel_id, r.depth, s.path, s.kind
FROM workflows.run_steps s JOIN workflows.runs r ON r.id = s.run_id
WHERE s.effect_id = $1
LIMIT 1;

-- name: SetEnabler :exec
INSERT INTO workflows.enablers (workflow_id, version, enabled_by, enabled_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (workflow_id, version) DO UPDATE SET enabled_by = excluded.enabled_by, enabled_at = excluded.enabled_at;

-- name: EnablerOf :one
SELECT enabled_by FROM workflows.enablers WHERE workflow_id = $1 AND version = $2;

-- name: UnnameEnablers :exec
DELETE FROM workflows.enablers WHERE enabled_by = $1;

-- name: DeleteEnablers :exec
DELETE FROM workflows.enablers WHERE workflow_id = $1;

-- name: InsertUnconfirmed :execrows
INSERT INTO workflows.unconfirmed (id, workflow_id, version, person_id, channel_id, account_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT DO NOTHING;

-- name: DeleteUnconfirmed :many
-- What a confirmed version and those before it waited for.
DELETE FROM workflows.unconfirmed WHERE workflow_id = $1 AND version <= $2
RETURNING id, person_id;

-- name: UnconfirmedOf :many
-- A version waits while it is the workflow's current one and a run of it is
-- open.
SELECT u.id, u.workflow_id, u.version, u.channel_id, u.account_id, u.created_at
FROM workflows.unconfirmed u
JOIN workflows.workflows w ON w.id = u.workflow_id AND w.version = u.version
WHERE u.person_id = sqlc.arg(person_id)
  AND (sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000' OR u.channel_id = sqlc.arg(channel_id)::uuid)
  AND (u.created_at, u.id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid)
  AND EXISTS (SELECT 1 FROM workflows.runs r WHERE r.workflow_id = u.workflow_id AND r.version = u.version AND r.ended_at IS NULL)
ORDER BY u.created_at, u.id
LIMIT sqlc.arg(row_limit);

-- name: UnconfirmedOne :one
SELECT u.id, u.workflow_id, u.version, u.channel_id, u.account_id, u.created_at
FROM workflows.unconfirmed u
JOIN workflows.workflows w ON w.id = u.workflow_id AND w.version = u.version
WHERE u.person_id = $1 AND u.id = $2
  AND EXISTS (SELECT 1 FROM workflows.runs r WHERE r.workflow_id = u.workflow_id AND r.version = u.version AND r.ended_at IS NULL);

-- name: EraseUnconfirmed :exec
DELETE FROM workflows.unconfirmed WHERE person_id = $1;

-- name: DeleteUnconfirmedOf :exec
DELETE FROM workflows.unconfirmed WHERE workflow_id = $1;

-- name: Superseded :many
-- What a workflow's versions but the current one waited for. The lists
-- leave them out (UnconfirmedOf); they stay until a later version is
-- confirmed, as whoever confirms without naming a version may have seen
-- one of these (AskedOnlyFor).
SELECT id, person_id FROM workflows.unconfirmed WHERE workflow_id = $1 AND version <> $2;

-- name: AskedOnlyFor :one
-- Whether a person was asked about a version's calls, or confirmed them
-- already, and no earlier version still waits for an answer.
SELECT ((EXISTS (SELECT 1 FROM workflows.unconfirmed u
            WHERE u.workflow_id = sqlc.arg(workflow_id) AND u.version = sqlc.arg(version) AND u.person_id = sqlc.arg(person_id))
        OR EXISTS (SELECT 1 FROM workflows.confirmations c
            WHERE c.workflow_id = sqlc.arg(workflow_id) AND c.version = sqlc.arg(version) AND c.confirmed_by = sqlc.arg(person_id)))
    AND NOT EXISTS (SELECT 1 FROM workflows.unconfirmed e
            WHERE e.workflow_id = sqlc.arg(workflow_id) AND e.version < sqlc.arg(version)))::boolean AS asked;

-- name: WakeSuperseded :many
-- Wakes the waiting runs of a workflow's versions but the current one, as
-- WakeVersion: one that waits for its calls to be confirmed ends, any
-- other step reads again what it waits for.
UPDATE workflows.runs r SET state = 'running', wait_until = NULL,
    updated_at = greatest(sqlc.arg(now)::timestamptz, r.updated_at + interval '1 microsecond')
WHERE r.workflow_id = sqlc.arg(workflow_id) AND r.version <> sqlc.arg(version) AND r.state = 'waiting' AND r.deadline > sqlc.arg(now)
RETURNING r.id;
