-- name: InsertAPIKey :exec
INSERT INTO identity.api_keys (id, user_id, name, secret_hash, scopes, channel_ids, created_by, created_at, expires_at, run_id, client_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: APIKeyByID :one
SELECT * FROM identity.api_keys WHERE id = $1;

-- name: APIKeyLimits :one
-- What limits a key, without its secret, name and uses: all of it the
-- work role may read.
SELECT id, user_id, scopes, channel_ids, expires_at, revoked_at FROM identity.api_keys WHERE id = $1;

-- name: APIKeysOfUser :many
SELECT * FROM identity.api_keys
WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > $2
ORDER BY created_at DESC, id;

-- name: TouchAPIKey :exec
UPDATE identity.api_keys SET last_used_at = $2 WHERE id = $1;

-- name: RevokeAPIKey :execrows
UPDATE identity.api_keys SET revoked_at = $3
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: RevokeAPIKeysOfUser :many
-- The keys revoked, so their OAuth tokens go in the same transaction.
UPDATE identity.api_keys SET revoked_at = $2 WHERE user_id = $1 AND revoked_at IS NULL RETURNING id;

-- name: DeleteRunKey :one
-- The key of a script's run goes when the run ends.
DELETE FROM identity.api_keys WHERE run_id = $1 RETURNING id, user_id;

-- name: DeleteExpiredRunKeys :many
-- The keys of runs whose time ended, also of runs that crashed.
DELETE FROM identity.api_keys WHERE run_id IS NOT NULL AND expires_at <= $1 RETURNING id, user_id, run_id;
