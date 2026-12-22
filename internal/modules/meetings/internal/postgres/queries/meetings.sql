-- name: PutApp :exec
INSERT INTO meetings.apps (tool, client_id, sealed, updated_by, updated_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tool) DO UPDATE
SET client_id = EXCLUDED.client_id, sealed = EXCLUDED.sealed, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at;

-- name: App :one
SELECT * FROM meetings.apps WHERE tool = $1;

-- name: Apps :many
SELECT * FROM meetings.apps ORDER BY tool;

-- name: DeleteApp :execrows
DELETE FROM meetings.apps WHERE tool = $1;

-- name: InsertFeed :exec
INSERT INTO meetings.feeds
    (id, channel_id, tool, account_id, assistant_id, meeting_id, remote_user_id, sealed, expires_at, refreshed_at, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: Feed :one
SELECT * FROM meetings.feeds WHERE id = $1;

-- name: MeetingFeedForUpdate :one
SELECT * FROM meetings.feeds WHERE id = $1 FOR UPDATE;

-- name: FeedsOfChannel :many
SELECT * FROM meetings.feeds WHERE channel_id = $1 ORDER BY id;

-- name: FeedsOfUser :many
SELECT * FROM meetings.feeds WHERE tool = $1 AND remote_user_id = $2 ORDER BY id;

-- name: FeedsCreatedBy :many
SELECT * FROM meetings.feeds WHERE created_by = $1 ORDER BY id;

-- name: UpdateFeed :execrows
UPDATE meetings.feeds SET assistant_id = $2, assistant_key_id = $3, meeting_id = $4 WHERE id = $1;

-- name: SetMeetingTokens :exec
-- New tokens end a refusal: the tool took the sign-in again.
UPDATE meetings.feeds SET sealed = $2, expires_at = $3, refreshed_at = $4, refused_at = NULL WHERE id = $1;

-- name: RefuseFeed :execrows
UPDATE meetings.feeds SET refused_at = $2 WHERE id = $1 AND refused_at IS NULL;

-- name: FeedsToRefresh :many
SELECT * FROM meetings.feeds WHERE refused_at IS NULL AND refreshed_at < $1 ORDER BY refreshed_at LIMIT $2;

-- name: DeleteFeed :execrows
DELETE FROM meetings.feeds WHERE id = $1;

-- name: InsertImport :execrows
-- An event may come twice; a feed imports a meeting once.
INSERT INTO meetings.imports
    (id, feed_id, channel_id, meeting_id, key_id, status, attempts, next_attempt_at, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, 0, $7, $8, $8)
ON CONFLICT (feed_id, meeting_id) DO NOTHING;

-- name: ImportOf :one
SELECT * FROM meetings.imports WHERE feed_id = $1 AND meeting_id = $2;

-- name: RequeueImport :execrows
-- The message id stays, so what a failed attempt posted is not posted twice.
UPDATE meetings.imports
SET status = 'pending', attempts = 0, error = NULL, key_id = sqlc.narg(key_id), next_attempt_at = sqlc.arg(at), updated_at = sqlc.arg(at)::timestamptz
WHERE id = sqlc.arg(id) AND status <> 'pending' AND error <> '';

-- name: ClaimDueImport :many
-- Takes the next due import, counts an attempt, leases it until
-- lease_until and fixes its message id, so a retry posts the same message.
UPDATE meetings.imports
SET next_attempt_at = sqlc.arg(lease_until), attempts = attempts + 1, message_id = COALESCE(message_id, sqlc.arg(message_id))
WHERE id IN (
    SELECT i.id FROM meetings.imports i
    WHERE i.status = 'pending' AND i.next_attempt_at <= sqlc.arg(now)
    ORDER BY i.next_attempt_at LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: FinishImport :execrows
UPDATE meetings.imports
SET status = sqlc.arg(status), error = sqlc.arg(error), next_attempt_at = sqlc.narg(next_attempt_at), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND status = 'pending' AND next_attempt_at = sqlc.arg(lease);

-- name: ImportExists :one
SELECT EXISTS (SELECT 1 FROM meetings.imports WHERE id = $1);

-- name: Imports :many
SELECT * FROM meetings.imports WHERE feed_id = $1 AND id < $2 ORDER BY id DESC LIMIT $3;

-- name: DeleteImportsBefore :execrows
DELETE FROM meetings.imports WHERE created_at < $1 AND status <> 'pending';

-- name: SetImportInstance :exec
UPDATE meetings.imports SET instance = $2 WHERE id = $1;

-- name: SystemAccountsAmong :many
-- The accounts among ids that feeds and the tools' calls post as.
SELECT account_id FROM meetings.feeds WHERE account_id = ANY(sqlc.arg(ids)::uuid[])
UNION
SELECT account_id FROM meetings.call_settings WHERE account_id = ANY(sqlc.arg(ids)::uuid[]);
