-- name: LinksOfMessage :many
SELECT * FROM previews.links WHERE message_id = $1 ORDER BY position;

-- name: DeleteLinks :exec
DELETE FROM previews.links WHERE message_id = $1;

-- name: InsertLink :exec
INSERT INTO previews.links (message_id, position, channel_id, thread_root_id, url, state, title, description, site_name, attempts, next_attempt_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: ClaimLink :one
-- The oldest due preview, leased for one fetch: its next_attempt_at moves
-- to the lease's end, so another worker takes it only once that passed. None
-- of the busy channels, whose fetch this node runs: one channel's slow
-- links hold one of the worker's lanes, never all.
UPDATE previews.links p SET attempts = p.attempts + 1, next_attempt_at = sqlc.arg(lease_until)
WHERE (p.message_id, p.position) = (
    SELECT q.message_id, q.position FROM previews.links q
    WHERE q.state = 'pending' AND q.next_attempt_at <= sqlc.arg(now)
      AND NOT (q.channel_id = ANY(coalesce(sqlc.arg(busy)::uuid[], '{}')))
    ORDER BY q.next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING p.message_id, p.position, p.channel_id, p.thread_root_id, p.url, p.attempts;

-- name: FinishLink :execrows
UPDATE previews.links
SET state = $3, title = $4, description = $5, site_name = $6, next_attempt_at = $7
WHERE message_id = $1 AND position = $2 AND state = 'pending' AND next_attempt_at = sqlc.arg(lease);

-- name: RemoveLink :execrows
UPDATE previews.links SET state = 'removed', title = '', description = '', site_name = '', next_attempt_at = NULL
WHERE message_id = $1 AND position = $2 AND state <> 'removed';

-- name: ReadyLinks :many
SELECT * FROM previews.links WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) AND state = 'ready' ORDER BY message_id, position;

-- name: LockMessage :exec
-- Serializes the jobs of one message until the transaction ends, so the
-- last one stores the latest text; the key is namespaced as the repo's
-- other advisory locks are ("previews:<message id>").
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(key)::text, 0));
