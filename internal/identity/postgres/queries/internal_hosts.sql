-- name: InsertInternalHost :exec
INSERT INTO identity.internal_hosts (host, port, created_by, created_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (host, port) DO NOTHING;

-- name: InternalHost :one
SELECT * FROM identity.internal_hosts WHERE host = $1 AND port = $2;

-- name: InternalHosts :many
SELECT * FROM identity.internal_hosts ORDER BY host, port;

-- name: DeleteInternalHost :execrows
DELETE FROM identity.internal_hosts WHERE host = $1 AND port = $2;
