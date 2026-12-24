-- name: HeardQuiet :exec
-- Counts a message for a quiet trigger, once: one at or before the last
-- that fired, or counted already, changes nothing. A row of an older
-- version, or one that began before since (when the workflow was last
-- changed or resumed there), starts anew.
INSERT INTO workflows.quiets AS q (workflow_id, channel_id, version, message_ids, first_at, last_id, last_at, quiet_minutes, min_messages, max_wait_minutes)
VALUES (sqlc.arg(workflow_id), sqlc.arg(channel_id), sqlc.arg(version), ARRAY[sqlc.arg(message_id)::uuid], sqlc.arg(at), sqlc.arg(message_id),
    sqlc.arg(at), sqlc.arg(quiet_minutes), sqlc.arg(min_messages), sqlc.arg(max_wait_minutes))
ON CONFLICT (workflow_id, channel_id) DO UPDATE SET
    version = excluded.version,
    quiet_minutes = excluded.quiet_minutes, min_messages = excluded.min_messages, max_wait_minutes = excluded.max_wait_minutes,
    message_ids = CASE
        WHEN q.version <> excluded.version OR q.first_at < sqlc.arg(since)::timestamptz OR cardinality(q.message_ids) = 0 THEN excluded.message_ids
        WHEN cardinality(q.message_ids) >= q.min_messages THEN q.message_ids
        ELSE q.message_ids || excluded.message_ids END,
    first_at = CASE
        WHEN q.version <> excluded.version OR q.first_at < sqlc.arg(since)::timestamptz OR cardinality(q.message_ids) = 0 THEN excluded.first_at
        ELSE least(q.first_at, excluded.first_at) END,
    last_id = CASE
        WHEN q.version <> excluded.version OR q.first_at < sqlc.arg(since)::timestamptz OR cardinality(q.message_ids) = 0 THEN excluded.last_id
        ELSE greatest(q.last_id, excluded.last_id) END,
    last_at = CASE
        WHEN q.version <> excluded.version OR q.first_at < sqlc.arg(since)::timestamptz OR cardinality(q.message_ids) = 0 THEN excluded.last_at
        ELSE greatest(q.last_at, excluded.last_at) END
WHERE (q.fired IS NULL OR excluded.last_id > q.fired) AND NOT excluded.last_id = ANY(q.message_ids);

-- name: DueQuiets :many
-- The quiet triggers whose place was quiet, or that waited as long as they
-- do: candidates, read without a lock. skip are those this round could
-- not fire.
SELECT workflow_id, channel_id FROM workflows.quiets
WHERE cardinality(message_ids) >= min_messages
  AND least(last_at + make_interval(mins => quiet_minutes), first_at + make_interval(mins => max_wait_minutes)) <= sqlc.arg(now)::timestamptz
  AND workflow_id <> ALL(sqlc.arg(skip)::uuid[])
ORDER BY first_at, workflow_id, channel_id
LIMIT sqlc.arg(max_quiets);

-- name: DueQuiet :one
-- One candidate of DueQuiets, read again under its workflow's lock, if it
-- is still due.
SELECT * FROM workflows.quiets
WHERE workflow_id = sqlc.arg(workflow_id) AND channel_id = sqlc.arg(channel_id) AND cardinality(message_ids) >= min_messages
  AND least(last_at + make_interval(mins => quiet_minutes), first_at + make_interval(mins => max_wait_minutes)) <= sqlc.arg(now)::timestamptz
FOR UPDATE;

-- name: FiredQuiet :exec
UPDATE workflows.quiets SET message_ids = '{}', fired = last_id WHERE workflow_id = $1 AND channel_id = $2;

-- name: OpenForm :one
-- The form a workflow keeps in a place: the one there, else a new one.
INSERT INTO workflows.forms AS f (workflow_id, channel_id, version, message_id, created_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workflow_id, channel_id) DO UPDATE SET poster_id = f.poster_id
RETURNING *;

-- name: FormPosted :exec
UPDATE workflows.forms SET poster_id = $2 WHERE message_id = $1;

-- name: Forms :many
SELECT * FROM workflows.forms WHERE message_id > sqlc.arg(after)::uuid ORDER BY message_id LIMIT sqlc.arg(max_forms);

-- name: FormOf :one
SELECT * FROM workflows.forms WHERE message_id = $1;

-- name: DeleteForm :exec
DELETE FROM workflows.forms WHERE message_id = $1;
