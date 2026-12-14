-- name: Settings :one
SELECT mode, url, max_size, over_limit, unreachable, release_after, backfill_per_minute, updated_by, updated_at FROM scanning.settings;

-- name: SaveSettings :exec
-- release_after is in seconds.
INSERT INTO scanning.settings (mode, url, max_size, over_limit, unreachable, release_after, backfill_per_minute, updated_by, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (id) DO UPDATE SET mode = excluded.mode, url = excluded.url, max_size = excluded.max_size,
    over_limit = excluded.over_limit, unreachable = excluded.unreachable, release_after = excluded.release_after,
    backfill_per_minute = excluded.backfill_per_minute, updated_by = excluded.updated_by, updated_at = excluded.updated_at;
