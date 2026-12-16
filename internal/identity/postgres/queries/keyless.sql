-- name: InsertKeylessAccount :exec
INSERT INTO identity.keyless_accounts (user_id, created_at) VALUES ($1, $2);

-- name: KeylessAccount :one
SELECT EXISTS (SELECT 1 FROM identity.keyless_accounts WHERE user_id = $1);

-- name: KeylessAmong :many
SELECT user_id FROM identity.keyless_accounts WHERE user_id = ANY(sqlc.arg(ids)::uuid[]);
