-- name: RowsOf :many
-- A data set's rows, the last written first, behind the cursor before
-- (NULL for the first page).
SELECT * FROM datasets.rows
WHERE data_set_id = sqlc.arg(data_set_id) AND (sqlc.narg(before)::uuid IS NULL OR id < sqlc.narg(before)::uuid)
ORDER BY id DESC LIMIT sqlc.arg(row_limit);

-- name: CountRows :one
SELECT count(*) FROM datasets.rows WHERE data_set_id = sqlc.arg(data_set_id);

-- name: CountRowsOf :many
SELECT data_set_id, count(*) AS n FROM datasets.rows WHERE data_set_id = ANY(sqlc.arg(ids)::uuid[]) GROUP BY data_set_id;

-- name: HasRow :one
SELECT EXISTS (SELECT 1 FROM datasets.rows WHERE id = sqlc.arg(id));

-- name: InsertRow :exec
INSERT INTO datasets.rows (id, data_set_id, key, cells, written_by, workflow_id, written_at)
VALUES (sqlc.arg(id), sqlc.arg(data_set_id), sqlc.narg(key), sqlc.arg(cells), sqlc.narg(written_by), sqlc.narg(workflow_id), sqlc.arg(written_at));

-- name: RowsOfKeys :many
SELECT * FROM datasets.rows WHERE data_set_id = sqlc.arg(data_set_id) AND key = ANY(sqlc.arg(keys)::text[]) ORDER BY id;

-- name: RowsPast :many
-- The rows beyond the newest keep, up to row_limit.
SELECT * FROM datasets.rows WHERE data_set_id = sqlc.arg(data_set_id) ORDER BY id DESC LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(keep)::bigint;

-- name: RowsNotBy :many
-- What widening removes: every row but those written with a person's
-- rights, up to row_limit; all of them for NULL.
SELECT * FROM datasets.rows
WHERE data_set_id = sqlc.arg(data_set_id) AND (sqlc.narg(person)::uuid IS NULL OR written_by IS DISTINCT FROM sqlc.narg(person)::uuid)
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: DeleteRows :exec
DELETE FROM datasets.rows WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ExpiringRows :many
-- A row follows its channel's retention from when it was last written.
SELECT r.*, d.channel_id, d.name FROM datasets.rows r JOIN datasets.data_sets d ON d.id = r.data_set_id
WHERE r.written_at < sqlc.arg(before)::timestamptz AND r.id > sqlc.arg(after)::uuid
  AND (sqlc.narg(in_channel)::uuid IS NULL OR d.channel_id = sqlc.narg(in_channel)::uuid)
ORDER BY r.id LIMIT sqlc.arg(row_limit) FOR UPDATE OF r;

-- name: RowsBy :many
SELECT * FROM datasets.rows WHERE written_by = sqlc.arg(person)::uuid AND id > sqlc.arg(after)::uuid
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: ForgetWriters :exec
-- The erased people's names go from the rows of every channel that no hold
-- names; people a hold names are left out by the caller.
UPDATE datasets.rows r SET written_by = NULL FROM datasets.data_sets d
WHERE d.id = r.data_set_id AND r.written_by = ANY(sqlc.arg(people)::uuid[]) AND NOT d.channel_id = ANY(sqlc.arg(held)::uuid[]);

-- name: KeepRow :exec
INSERT INTO datasets.kept_rows (id, data_set_id, channel_id, name, cells, written_by, workflow_id, written_at, removed_at)
VALUES (sqlc.arg(id), sqlc.arg(data_set_id), sqlc.arg(channel_id), sqlc.arg(name), sqlc.arg(cells), sqlc.narg(written_by),
    sqlc.narg(workflow_id), sqlc.arg(written_at), sqlc.arg(removed_at))
ON CONFLICT (id) DO NOTHING;

-- name: ReleaseKept :exec
-- The copies no hold covers any more.
DELETE FROM datasets.kept_rows
WHERE NOT channel_id = ANY(sqlc.arg(channels)::uuid[]) AND (written_by IS NULL OR NOT written_by = ANY(sqlc.arg(people)::uuid[]));

-- name: HeldRows :many
-- The rows a hold covers in a channel, as they are and as they were kept,
-- and the writes that wait, without their rows, behind the cursor after.
SELECT id, data_set_id, channel_id, name, cells, written_by, workflow_id, written_at, removed_at, waits FROM (
    SELECT r.id, r.data_set_id, d.channel_id, d.name, r.cells, r.written_by, r.workflow_id, r.written_at, NULL::timestamptz AS removed_at, false AS waits
    FROM datasets.rows r JOIN datasets.data_sets d ON d.id = r.data_set_id
    WHERE d.channel_id = sqlc.arg(channel_id)
    UNION ALL
    SELECT k.id, k.data_set_id, k.channel_id, k.name, k.cells, k.written_by, k.workflow_id, k.written_at, k.removed_at, false
    FROM datasets.kept_rows k WHERE k.channel_id = sqlc.arg(channel_id)
    UNION ALL
    SELECT f.pending_id, f.data_set_id, p.channel_id, p.name, '{}'::jsonb, f.pending_by, f.workflow_id, f.pending_at, NULL::timestamptz, true
    FROM datasets.fillers f JOIN datasets.data_sets p ON p.id = f.data_set_id
    WHERE f.pending_id IS NOT NULL AND p.channel_id = sqlc.arg(channel_id)
) h
WHERE h.id > sqlc.arg(after)::uuid
  AND (sqlc.arg(whole_channel)::boolean OR h.written_by = ANY(sqlc.arg(people)::uuid[]))
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR h.written_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR h.written_at < sqlc.narg(to_at)::timestamptz)
ORDER BY h.id LIMIT sqlc.arg(row_limit);

-- name: HeldChannels :many
-- The channels with a row, or a write that waits, a hold may cover.
SELECT d.channel_id FROM datasets.rows r JOIN datasets.data_sets d ON d.id = r.data_set_id
WHERE d.channel_id = ANY(sqlc.arg(channels)::uuid[]) OR r.written_by = ANY(sqlc.arg(people)::uuid[])
UNION
SELECT k.channel_id FROM datasets.kept_rows k
WHERE k.channel_id = ANY(sqlc.arg(channels)::uuid[]) OR k.written_by = ANY(sqlc.arg(people)::uuid[])
UNION
SELECT p.channel_id FROM datasets.fillers f JOIN datasets.data_sets p ON p.id = f.data_set_id
WHERE f.pending_id IS NOT NULL AND (p.channel_id = ANY(sqlc.arg(channels)::uuid[]) OR f.pending_by = ANY(sqlc.arg(people)::uuid[]))
ORDER BY channel_id;

-- name: NamedPeople :many
-- The accounts the module's tables name, but for the copies a hold keeps,
-- by id after the cursor.
SELECT person FROM (
    SELECT created_by AS person FROM datasets.data_sets WHERE created_by > sqlc.arg(after)::uuid
    UNION SELECT written_by FROM datasets.rows WHERE written_by > sqlc.arg(after)::uuid
    UNION SELECT p FROM datasets.data_sets, unnest(people) AS p WHERE p > sqlc.arg(after)::uuid
    UNION SELECT a.person FROM datasets.agreements a WHERE a.person > sqlc.arg(after)::uuid
    UNION SELECT agreed_by FROM datasets.fillers WHERE agreed_by > sqlc.arg(after)::uuid
    UNION SELECT pending_by FROM datasets.fillers WHERE pending_by > sqlc.arg(after)::uuid
    UNION SELECT updated_by FROM datasets.policy WHERE updated_by > sqlc.arg(after)::uuid
) p ORDER BY person LIMIT sqlc.arg(row_limit);
