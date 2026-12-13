-- name: Keys :one
SELECT * FROM encryption.keys WHERE user_id = $1;

-- name: KeysForUpdate :one
SELECT * FROM encryption.keys WHERE user_id = $1 FOR UPDATE;

-- name: KeysForShare :one
SELECT * FROM encryption.keys WHERE user_id = $1 FOR SHARE;

-- name: Passkeys :many
SELECT * FROM encryption.passkeys WHERE user_id = $1 ORDER BY created_at, credential_id;

-- name: IdentityKeys :many
SELECT user_id, identity_key FROM encryption.keys WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: SaveKeys :exec
INSERT INTO encryption.keys (user_id, identity_key, recovery, generation, updated_at, recovery_updated_at) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id) DO UPDATE SET identity_key = EXCLUDED.identity_key, recovery = EXCLUDED.recovery,
    generation = EXCLUDED.generation, updated_at = EXCLUDED.updated_at, recovery_updated_at = EXCLUDED.recovery_updated_at, renewal = NULL;

-- name: DeletePasskeys :exec
DELETE FROM encryption.passkeys WHERE user_id = $1;

-- name: SavePasskey :exec
INSERT INTO encryption.passkeys (user_id, credential_id, wrapped, name, created_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, credential_id) DO UPDATE SET wrapped = EXCLUDED.wrapped, name = EXCLUDED.name, created_at = EXCLUDED.created_at;

-- name: StartRenewal :execrows
-- A browser session starts renewing the backup key: what the next
-- generation held (a renewal that broke off or lost) goes.
UPDATE encryption.keys SET renewal = $2 WHERE user_id = $1;

-- name: DeletePendingEntries :exec
DELETE FROM encryption.entries e USING encryption.keys k
WHERE e.user_id = $1 AND k.user_id = $1 AND e.generation = k.generation + 1;

-- name: Rotate :execrows
-- A new backup key: wrapped by a new recovery code, of the next
-- generation, by the renewal started; none when either is another.
UPDATE encryption.keys SET recovery = $2, recovery_updated_at = $3, generation = sqlc.arg(generation)::bigint, renewal = NULL
WHERE user_id = $1 AND generation = sqlc.arg(generation)::bigint - 1 AND renewal = sqlc.arg(renewal)::uuid;

-- name: DeletePasskey :execrows
DELETE FROM encryption.passkeys WHERE user_id = $1 AND credential_id = $2;

-- name: DeleteKeys :exec
DELETE FROM encryption.keys WHERE user_id = $1;

-- name: AppendEntry :exec
INSERT INTO encryption.entries (id, user_id, generation, dedupe, data, created_at) VALUES ($1, $2, $3, $4, $5, $6);

-- name: EntryByDedupe :one
SELECT * FROM encryption.entries WHERE user_id = $1 AND generation = $2 AND dedupe = $3;

-- name: CountEntries :one
SELECT count(*)::integer FROM encryption.entries WHERE user_id = $1 AND generation = $2;

-- name: CountAllEntries :one
SELECT count(*)::integer FROM encryption.entries WHERE user_id = $1;

-- name: PruneEntries :execrows
DELETE FROM encryption.entries WHERE user_id = $1 AND generation < $2;

-- name: Entries :many
SELECT * FROM encryption.entries WHERE user_id = $1 AND id > $2 ORDER BY id LIMIT $3;

-- name: DeleteEntries :exec
DELETE FROM encryption.entries WHERE user_id = $1;
