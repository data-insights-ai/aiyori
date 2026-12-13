-- name: InsertScheduled :exec
INSERT INTO scheduledmessages.messages
    (id, user_id, key_id, channel_id, thread_root_id, also_in_channel, markdown, send_at, state, created_at, updated_at, priority, request_ack, attachment_ids)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: Scheduled :one
SELECT * FROM scheduledmessages.messages WHERE user_id = $1 AND id = $2;

-- name: ScheduledForUpdate :one
SELECT * FROM scheduledmessages.messages WHERE user_id = $1 AND id = $2 FOR UPDATE;

-- name: UpdateScheduled :execrows
UPDATE scheduledmessages.messages
SET markdown = $2, send_at = $3, state = $4, failure = $5, message_id = $6, claimed_until = $7, updated_at = $8, attachment_ids = $9
WHERE id = $1;

-- name: DeleteScheduled :exec
DELETE FROM scheduledmessages.messages WHERE id = $1;

-- name: ScheduledOf :many
-- channels, when set, keeps a key limited to them to its own (ADR 0009).
-- By send time; with continues, behind the cursor's key.
SELECT *
FROM scheduledmessages.messages
WHERE user_id = sqlc.arg(user_id)
  AND (sqlc.narg(channels)::uuid[] IS NULL OR channel_id = ANY(sqlc.narg(channels)::uuid[]))
  AND (NOT sqlc.arg(continues)::boolean OR (send_at, id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY send_at, id LIMIT sqlc.arg(row_limit);

-- name: CountScheduled :one
SELECT count(*)::integer FROM scheduledmessages.messages WHERE user_id = $1;

-- name: ClaimScheduled :one
-- The scheduler's claim of one due message no instance holds, the
-- earliest, by the database's clock: every instance claims with the same
-- time. SKIP LOCKED lets instances claim different ones at once. A first
-- attempt gets the id it posts with (new_id, a UUIDv7 the api makes, as
-- for any message); a retry keeps it, and retry says an earlier attempt
-- held the message and did not settle it.
WITH due AS (
    SELECT id, (claimed_until IS NOT NULL)::boolean AS retry FROM scheduledmessages.messages
    WHERE state = 'scheduled' AND send_at <= now() AND (claimed_until IS NULL OR claimed_until <= now())
    ORDER BY send_at LIMIT 1
    FOR UPDATE SKIP LOCKED
)
UPDATE scheduledmessages.messages AS m
SET message_id = coalesce(m.message_id, sqlc.arg(new_id)::uuid), claimed_until = now() + make_interval(secs => sqlc.arg(lease_seconds)::double precision)
FROM due WHERE m.id = due.id
RETURNING m.*, due.retry::boolean;
