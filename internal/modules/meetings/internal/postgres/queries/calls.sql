-- name: CallSettings :one
SELECT * FROM meetings.call_settings WHERE tool = $1;

-- name: PutCallSettings :exec
-- The settings keep the account that posts the transcripts.
INSERT INTO meetings.call_settings (tool, pubsub_topic, push_account, updated_by, updated_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tool) DO UPDATE
SET pubsub_topic = EXCLUDED.pubsub_topic, push_account = EXCLUDED.push_account,
    updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at;

-- name: SetCallAccount :one
-- The first account made for the settings stays; a second one made
-- meanwhile reads the first.
UPDATE meetings.call_settings SET account_id = COALESCE(account_id, $2) WHERE tool = $1
RETURNING account_id;

-- name: DeleteCallSettings :exec
DELETE FROM meetings.call_settings WHERE tool = $1;

-- name: InsertCall :execrows
INSERT INTO meetings.calls
    (id, user_id, tool, channel_id, key_id, space, title, due_at, follow_until, created_at, account)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (tool, space) DO NOTHING;

-- name: CallBySpace :one
SELECT * FROM meetings.calls WHERE tool = $1 AND space = $2;

-- name: CallByID :one
SELECT * FROM meetings.calls WHERE id = $1;

-- name: CallsDue :many
SELECT * FROM meetings.calls WHERE due_at <= $1 AND follow_until > $1 ORDER BY due_at LIMIT $2;

-- name: CallsOf :many
SELECT * FROM meetings.calls WHERE user_id = $1 ORDER BY id;

-- name: SetCallSubscription :exec
UPDATE meetings.calls SET subscription = $2, expires_at = $3, due_at = $4 WHERE id = $1;

-- name: DelayCall :exec
UPDATE meetings.calls SET due_at = $2 WHERE id = $1;

-- name: DeleteCallsBefore :execrows
-- A call followed long enough goes with its imports; its subscription
-- lapses at Google on its own.
DELETE FROM meetings.calls WHERE follow_until <= $1;

-- name: InsertCallImport :execrows
-- Google may announce a transcript twice; it is imported once.
INSERT INTO meetings.call_imports (id, call_id, transcript, status, attempts, next_attempt_at, created_at, updated_at)
VALUES ($1, $2, $3, 'pending', 0, $4, $4, $4)
ON CONFLICT (call_id, transcript) DO NOTHING;

-- name: ClaimDueCallImport :many
-- Takes the next due import of a call, as ClaimDueImport does a feed's.
UPDATE meetings.call_imports
SET next_attempt_at = sqlc.arg(lease_until), attempts = attempts + 1, message_id = COALESCE(message_id, sqlc.arg(message_id))
WHERE id IN (
    SELECT i.id FROM meetings.call_imports i
    WHERE i.status = 'pending' AND i.next_attempt_at <= sqlc.arg(now)
    ORDER BY i.next_attempt_at LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: FinishCallImport :execrows
UPDATE meetings.call_imports
SET status = sqlc.arg(status), error = sqlc.arg(error), next_attempt_at = sqlc.narg(next_attempt_at), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND status = 'pending' AND next_attempt_at = sqlc.arg(lease);

-- name: CallImportExists :one
SELECT EXISTS (SELECT 1 FROM meetings.call_imports WHERE id = $1);

-- name: CallBySubscription :one
SELECT * FROM meetings.calls WHERE tool = $1 AND subscription = $2;

-- name: DeleteCall :exec
DELETE FROM meetings.calls WHERE id = $1;

-- name: DeleteCallsAt :exec
-- A tool that brings no transcripts any more follows no call.
DELETE FROM meetings.calls WHERE tool = $1;

-- name: DeleteCallsOf :exec
DELETE FROM meetings.calls WHERE user_id = $1;
