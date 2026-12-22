-- name: InsertAssistantTask :exec
INSERT INTO assistant.tasks
    (id, kind, assistant_id, user_id, channel_id, thread_root_id, asked, instruction, depth, run_at, repeat, time_zone,
     reply_id, server_id, tool, remote_id, status, created_at, agent_depth, guests, key_id, set_by_run, confirmed_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, sqlc.narg(set_by_run)::uuid,
    sqlc.narg(confirmed_by)::uuid);

-- name: InsertPersonTask :exec
-- A recurring task the person set through the API, in the api: person_set,
-- which the work role may not write, lets its wakes use their module tools.
INSERT INTO assistant.tasks
    (id, kind, assistant_id, user_id, channel_id, asked, instruction, run_at, repeat, time_zone, created_at, agent_depth, key_id, person_set)
VALUES (@id, 'recurring', @assistant_id, @user_id, sqlc.narg(channel_id)::uuid, 'direct', @instruction, @run_at, @repeat, @time_zone,
    @created_at, @agent_depth, sqlc.narg(key_id)::uuid, true);

-- name: AssistantTask :one
SELECT * FROM assistant.tasks WHERE id = $1;

-- name: AssistantTaskForUpdate :one
SELECT * FROM assistant.tasks WHERE id = $1 FOR UPDATE;

-- name: UpdateAssistantTask :execrows
UPDATE assistant.tasks
SET run_at = $2, attempt_id = $3, claimed_until = $4, status = $5, canceled = $6
WHERE id = $1;

-- name: SetAssistantTaskStatus :execrows
-- The work role's only change: the progress of a connector's job.
UPDATE assistant.tasks SET status = $2 WHERE id = $1;

-- name: DeleteAssistantTask :exec
DELETE FROM assistant.tasks WHERE id = $1;

-- name: AssistantTasksOf :many
-- A person's own (assistant_id zero), or one assistant's, by id; not a
-- recurring task the upgrade copied, which is listed as its workflow.
SELECT *
FROM assistant.tasks
WHERE id > sqlc.arg(after)::uuid AND copied_at IS NULL
  AND (CASE WHEN sqlc.arg(assistant_id)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
            THEN user_id = sqlc.arg(user_id)::uuid ELSE assistant_id = sqlc.arg(assistant_id)::uuid END)
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: CountAssistantTasksOf :one
SELECT count(*)::integer FROM assistant.tasks WHERE user_id = $1;

-- name: CountAssistantTasksBy :one
SELECT count(*)::integer FROM assistant.tasks WHERE assistant_id = $1;

-- name: ClaimAssistantTask :one
-- The scheduler's claim of one due follow-up or task, as ClaimScheduled
-- claims a message: by the database's clock, SKIP LOCKED, a first
-- attempt gets new_id to open its answer with, a retry keeps it.
WITH due AS (
    SELECT id FROM assistant.tasks
    WHERE run_at IS NOT NULL AND run_at <= now() AND (claimed_until IS NULL OR claimed_until <= now())
        -- A recurring task the upgrade copied runs only as its workflow.
        AND copied_at IS NULL
    ORDER BY run_at LIMIT 1
    FOR UPDATE SKIP LOCKED
)
UPDATE assistant.tasks AS t
SET attempt_id = coalesce(t.attempt_id, sqlc.arg(new_id)::uuid), claimed_until = now() + make_interval(secs => sqlc.arg(lease_seconds)::double precision)
FROM due WHERE t.id = due.id
RETURNING t.*;

-- name: LongJobsBefore :many
SELECT * FROM assistant.tasks
WHERE kind = 'connector' AND created_at < sqlc.arg(before)
    AND (created_at, id) > (sqlc.arg(after_created_at)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY created_at, id LIMIT sqlc.arg(row_limit);

-- name: DeleteTasksOf :exec
-- Deleting a person's account deletes the tasks for them
-- (docs/adr/0016-retention-and-personal-data.md).
DELETE FROM assistant.tasks WHERE user_id = $1;

-- name: UncopiedRecurringTasks :many
-- The recurring tasks the upgrade to 0.5.0 has not copied into workflows
-- yet (ADR 0037), a page after the cursor id.
SELECT * FROM assistant.tasks WHERE kind = 'recurring' AND copied_at IS NULL AND id > @after ORDER BY id LIMIT @lim;

-- name: MarkTaskCopied :exec
UPDATE assistant.tasks SET copied_at = $2 WHERE id = $1 AND copied_at IS NULL;

-- name: UncopiedTaskForCopy :one
-- Locks a recurring task not marked copied yet, to mark it only as the
-- copy read it.
SELECT * FROM assistant.tasks WHERE id = $1 AND kind = 'recurring' AND copied_at IS NULL FOR UPDATE;
