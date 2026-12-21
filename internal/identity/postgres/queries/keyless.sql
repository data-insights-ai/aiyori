-- name: InsertKeylessAccount :exec
-- An account made keyless twice (an upgrade that runs again) stays so.
INSERT INTO identity.keyless_accounts (user_id, created_at) VALUES ($1, $2) ON CONFLICT (user_id) DO NOTHING;

-- name: KeylessAccount :one
SELECT EXISTS (SELECT 1 FROM identity.keyless_accounts WHERE user_id = $1);

-- name: KeylessAmong :many
SELECT user_id FROM identity.keyless_accounts WHERE user_id = ANY(sqlc.arg(ids)::uuid[]);
