-- name: AskedPeople :many
-- SetAsked locks the run first (RunForUpdate): asks grants no UPDATE,
-- which FOR UPDATE needs.
SELECT person_id FROM workflows.asks WHERE message_id = $1;

-- name: InsertAsked :exec
INSERT INTO workflows.asks (message_id, person_id, run_id, channel_id, thread_root_id, account_id, created_at, expires_at, effect_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (message_id, person_id) DO NOTHING;

-- name: QuestionsOf :many
SELECT DISTINCT message_id FROM workflows.asks WHERE run_id = $1 AND effect_id = sqlc.arg(effect_id)::uuid ORDER BY message_id;

-- name: DeleteAsked :exec
DELETE FROM workflows.asks WHERE message_id = $1 AND person_id = ANY(sqlc.arg(people)::uuid[]);

-- name: AskedOf :many
-- An ask waits while its step, the run's current one or an open
-- branch's (as WakeStep), still runs in an open run.
SELECT a.message_id, a.run_id, a.channel_id, a.thread_root_id, a.account_id, a.created_at, a.expires_at
FROM workflows.asks a
JOIN workflows.runs r ON r.id = a.run_id AND r.ended_at IS NULL
JOIN workflows.run_steps s ON s.run_id = r.id AND s.effect_id = coalesce(a.effect_id, a.message_id) AND s.state = 'running'
    AND (s.path = r.position OR EXISTS (
        SELECT 1 FROM jsonb_each_text(r.data) d WHERE d.key LIKE 'run.branch.%' AND d.value = s.path))
WHERE a.person_id = sqlc.arg(person_id)
  AND (sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000' OR a.channel_id = sqlc.arg(channel_id)::uuid)
  AND (a.created_at, a.message_id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY a.created_at, a.message_id
LIMIT sqlc.arg(row_limit);

-- name: AskedOne :one
SELECT a.message_id, a.run_id, a.channel_id, a.thread_root_id, a.account_id, a.created_at, a.expires_at
FROM workflows.asks a
JOIN workflows.runs r ON r.id = a.run_id AND r.ended_at IS NULL
JOIN workflows.run_steps s ON s.run_id = r.id AND s.effect_id = coalesce(a.effect_id, a.message_id) AND s.state = 'running'
    AND (s.path = r.position OR EXISTS (
        SELECT 1 FROM jsonb_each_text(r.data) d WHERE d.key LIKE 'run.branch.%' AND d.value = s.path))
WHERE a.person_id = $1 AND a.message_id = $2;

-- name: EraseAsked :exec
DELETE FROM workflows.asks WHERE person_id = $1;

-- name: Reviewing :many
-- The workflows that wait for the person to check and enable them: their
-- own the upgrade copied paused, and the drafts proposed to them.
SELECT r.id, r.name, r.created_at, r.channel_id, r.proposed_by, r.draft
FROM (
    SELECT w.id, w.name, w.created_at, NULL::uuid AS channel_id, NULL::uuid AS proposed_by, false AS draft
    FROM workflows.workflows w
    WHERE w.person_id = sqlc.arg(person_id)::uuid AND NOT w.enabled AND w.paused_reason = 'review' AND w.deleted_at IS NULL
    UNION ALL
    SELECT d.id, d.name, d.created_at, d.channel_id, d.proposed_by, true AS draft
    FROM workflows.drafts d
    WHERE d.person_id = sqlc.arg(person_id)::uuid
) r
WHERE (sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000' OR r.channel_id = sqlc.arg(channel_id)::uuid)
  AND (r.created_at, r.id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY r.created_at, r.id
LIMIT sqlc.arg(row_limit);

-- name: ReviewingOne :one
SELECT w.id, w.name, w.created_at, NULL::uuid AS channel_id, NULL::uuid AS proposed_by, false AS draft
FROM workflows.workflows w
WHERE w.person_id = sqlc.arg(person_id)::uuid AND w.id = sqlc.arg(id) AND NOT w.enabled AND w.paused_reason = 'review' AND w.deleted_at IS NULL
UNION ALL
SELECT d.id, d.name, d.created_at, d.channel_id, d.proposed_by, true AS draft
FROM workflows.drafts d
WHERE d.person_id = sqlc.arg(person_id)::uuid AND d.id = sqlc.arg(id);
