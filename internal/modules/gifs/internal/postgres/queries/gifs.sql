-- name: Settings :one
SELECT enabled, provider, sealed_key, updated_by, updated_at FROM gifs.settings;

-- name: SaveSettings :exec
INSERT INTO gifs.settings (enabled, provider, sealed_key, updated_by, updated_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (id) DO UPDATE SET enabled = excluded.enabled, provider = excluded.provider, sealed_key = excluded.sealed_key,
    updated_by = excluded.updated_by, updated_at = excluded.updated_at;
