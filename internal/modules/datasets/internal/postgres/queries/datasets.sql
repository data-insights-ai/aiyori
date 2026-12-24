-- name: LockChannel :exec
-- One create in a channel at a time, so two at once cannot both take its
-- last place (InsertDataSet); until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('datasets.create:' || sqlc.arg(channel_id)::uuid::text, 0));

-- name: LockHolds :exec
-- Shared, around a removal that keeps what legal holds cover (chat.HoldsLock).
SELECT pg_advisory_xact_lock_shared(hashtextextended('chat.holds', 0));

-- name: InsertDataSet :execrows
-- None when the channel holds data_set_limit already.
INSERT INTO datasets.data_sets (id, channel_id, name, columns, key_column, audience, people, groups, source, version, created_by, created_at, updated_at)
SELECT sqlc.arg(id), sqlc.arg(channel_id), sqlc.arg(name), sqlc.arg(columns), sqlc.narg(key_column), sqlc.arg(audience),
    sqlc.arg(people)::uuid[], sqlc.arg(groups)::uuid[], sqlc.narg(source), 1, sqlc.narg(created_by), sqlc.arg(created_at), sqlc.arg(created_at)
WHERE (SELECT count(*) FROM datasets.data_sets d WHERE d.channel_id = sqlc.arg(channel_id)) < sqlc.arg(data_set_limit)::bigint;

-- name: EmptyTwin :one
-- The first data set without rows that is like a new one.
SELECT * FROM datasets.data_sets d
WHERE d.channel_id = sqlc.arg(channel_id) AND d.created_by = sqlc.arg(created_by)::uuid AND d.name = sqlc.arg(name)
    AND d.columns = sqlc.arg(columns) AND d.key_column IS NOT DISTINCT FROM sqlc.narg(key_column) AND d.audience = sqlc.arg(audience)
    AND NOT EXISTS (SELECT 1 FROM datasets.rows r WHERE r.data_set_id = d.id)
ORDER BY d.id LIMIT 1;

-- name: DataSet :one
SELECT * FROM datasets.data_sets WHERE id = sqlc.arg(id);

-- name: LockDataSet :one
SELECT * FROM datasets.data_sets WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: DataSetsOf :many
-- A channel's data sets, the newest first, behind the cursor before (NULL
-- for the first page).
SELECT * FROM datasets.data_sets
WHERE channel_id = sqlc.arg(channel_id) AND (sqlc.narg(before)::uuid IS NULL OR id < sqlc.narg(before)::uuid)
ORDER BY id DESC LIMIT sqlc.arg(row_limit);

-- name: UpdateDataSet :exec
UPDATE datasets.data_sets SET name = sqlc.arg(name), columns = sqlc.arg(columns), key_column = sqlc.narg(key_column),
    audience = sqlc.arg(audience), people = sqlc.arg(people)::uuid[], groups = sqlc.arg(groups)::uuid[], source = sqlc.narg(source),
    version = sqlc.arg(version), updated_at = sqlc.arg(updated_at), widened_at = sqlc.narg(widened_at)
WHERE id = sqlc.arg(id);

-- name: DeleteDataSet :exec
DELETE FROM datasets.data_sets WHERE id = sqlc.arg(id);

-- name: MarkWritten :exec
UPDATE datasets.data_sets SET written_at = sqlc.arg(written_at), failed_at = NULL, failure = NULL,
    minute = sqlc.arg(minute), writes = sqlc.arg(writes)
WHERE id = sqlc.arg(id);

-- name: MarkFailed :exec
UPDATE datasets.data_sets SET failed_at = sqlc.arg(failed_at), failure = sqlc.arg(failure) WHERE id = sqlc.arg(id);

-- name: ClearWritten :exec
UPDATE datasets.data_sets SET written_at = NULL, failed_at = NULL, failure = NULL WHERE id = sqlc.arg(id);

-- name: DataSetsCreatedBy :many
SELECT * FROM datasets.data_sets WHERE created_by = sqlc.arg(person)::uuid ORDER BY id;

-- name: ForgetReader :exec
-- Erased people are no readers any more; the setting stays.
UPDATE datasets.data_sets SET people = ARRAY(SELECT p FROM unnest(people) WITH ORDINALITY AS u (p, n) WHERE NOT p = ANY(sqlc.arg(gone)::uuid[]) ORDER BY n)
WHERE people && sqlc.arg(gone)::uuid[];

-- name: ForgetCreator :exec
UPDATE datasets.data_sets SET created_by = NULL WHERE created_by = ANY(sqlc.arg(gone)::uuid[]);

-- name: Agree :exec
INSERT INTO datasets.agreements (data_set_id, person, source, agreed_at)
VALUES (sqlc.arg(data_set_id), sqlc.arg(person), sqlc.arg(source), sqlc.arg(agreed_at))
ON CONFLICT (data_set_id, person) DO UPDATE SET source = EXCLUDED.source, agreed_at = EXCLUDED.agreed_at;

-- name: Agreement :many
SELECT source FROM datasets.agreements WHERE data_set_id = sqlc.arg(data_set_id) AND person = sqlc.arg(person);

-- name: ForgetAgreements :exec
DELETE FROM datasets.agreements WHERE person = ANY(sqlc.arg(gone)::uuid[]);

-- name: Policy :many
SELECT * FROM datasets.policy;

-- name: InsertPolicy :execrows
INSERT INTO datasets.policy (version, per_channel, rows, writes_per_minute, tools, updated_by, updated_at)
VALUES (sqlc.arg(version), sqlc.arg(per_channel), sqlc.arg(rows), sqlc.arg(writes_per_minute), sqlc.arg(tools)::text[], sqlc.narg(updated_by), sqlc.arg(updated_at))
ON CONFLICT (id) DO NOTHING;

-- name: UpdatePolicy :execrows
UPDATE datasets.policy SET version = sqlc.arg(version), per_channel = sqlc.arg(per_channel), rows = sqlc.arg(rows),
    writes_per_minute = sqlc.arg(writes_per_minute), tools = sqlc.arg(tools)::text[], updated_by = sqlc.narg(updated_by), updated_at = sqlc.arg(updated_at)
WHERE version = sqlc.arg(from_version);

-- name: ForgetPolicySetter :exec
UPDATE datasets.policy SET updated_by = NULL WHERE updated_by = ANY(sqlc.arg(gone)::uuid[]);
