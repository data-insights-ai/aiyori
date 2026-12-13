-- name: Settings :one
SELECT mode, base_url, model, sealed_key, updated_by, updated_at FROM dictation.settings;

-- name: SaveSettings :exec
INSERT INTO dictation.settings (mode, base_url, model, sealed_key, updated_by, updated_at) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO UPDATE SET mode = excluded.mode, base_url = excluded.base_url, model = excluded.model,
    sealed_key = excluded.sealed_key, updated_by = excluded.updated_by, updated_at = excluded.updated_at;
