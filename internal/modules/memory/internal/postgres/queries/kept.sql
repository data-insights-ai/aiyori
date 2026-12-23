-- Former states of entries a legal hold keeps (memory.KeptEntry).

-- name: InsertKept :exec
INSERT INTO memory.kept_entries (id, entry_id, channel_id, kind, state, text, message_id, message_at, owner_id, due_at,
    proposed_by, requested_by, confirmed_by, confirmed_at, closed_at, created_at, updated_at, by_kind, by_run, acting, foreign_input,
    replaced_at, replaced_by, removed)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24);

-- name: KeptEntries :many
SELECT * FROM memory.kept_entries
WHERE id > sqlc.arg(after)::uuid
  AND (sqlc.narg(in_channel)::uuid IS NULL OR channel_id = sqlc.narg(in_channel)::uuid)
  AND (sqlc.narg(naming)::uuid IS NULL OR sqlc.narg(naming)::uuid IN (owner_id, proposed_by, requested_by, confirmed_by, replaced_by))
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: DeleteKept :exec
DELETE FROM memory.kept_entries WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: HeldChannels :many
-- The channels whose record a hold may cover (memory.Coverage), of the
-- entries and of what is kept of them.
SELECT channel_id FROM memory.entries
WHERE (sqlc.narg(from_at)::timestamptz IS NULL OR message_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR message_at < sqlc.narg(to_at)::timestamptz)
  AND (channel_id = ANY(sqlc.arg(channels)::uuid[]) OR proposed_by = ANY(sqlc.arg(people)::uuid[])
       OR requested_by = ANY(sqlc.arg(people)::uuid[]) OR confirmed_by = ANY(sqlc.arg(people)::uuid[]))
UNION
SELECT channel_id FROM memory.kept_entries
WHERE (sqlc.narg(from_at)::timestamptz IS NULL OR message_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR message_at < sqlc.narg(to_at)::timestamptz)
  AND (channel_id = ANY(sqlc.arg(channels)::uuid[]) OR proposed_by = ANY(sqlc.arg(people)::uuid[])
       OR requested_by = ANY(sqlc.arg(people)::uuid[]) OR confirmed_by = ANY(sqlc.arg(people)::uuid[]))
ORDER BY channel_id;
