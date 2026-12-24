-- name: FillersOf :many
-- Without the rows that wait, which are up to 2 MB of each.
SELECT data_set_id, workflow_id, agreed_by, attached_at, accepted, rejected_id, pending_id, pending_as, pending_by, pending_at
FROM datasets.fillers WHERE data_set_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY data_set_id, workflow_id;

-- name: LockFiller :many
SELECT * FROM datasets.fillers WHERE data_set_id = sqlc.arg(data_set_id) AND workflow_id = sqlc.arg(workflow_id) FOR UPDATE;

-- name: FilledBy :many
SELECT data_set_id FROM datasets.fillers WHERE workflow_id = sqlc.arg(workflow_id) ORDER BY data_set_id;

-- name: AddFiller :exec
-- A workflow connected before keeps what its owner agreed to. A new owner
-- has agreed to nothing, and the write the old one's run left waiting goes.
INSERT INTO datasets.fillers AS f (data_set_id, workflow_id, agreed_by, attached_at)
SELECT d.id, sqlc.arg(workflow_id), sqlc.arg(agreed_by)::uuid, sqlc.arg(at)::timestamptz FROM datasets.data_sets d WHERE d.id = sqlc.arg(data_set_id)
ON CONFLICT (data_set_id, workflow_id) DO UPDATE SET agreed_by = NULL, attached_at = NULL,
    pending_id = NULL, pending = NULL, pending_digest = NULL, pending_as = NULL, pending_by = NULL, pending_at = NULL
WHERE f.agreed_by IS DISTINCT FROM EXCLUDED.agreed_by;

-- name: DropFillers :exec
DELETE FROM datasets.fillers WHERE workflow_id = sqlc.arg(workflow_id) AND NOT data_set_id = ANY(sqlc.arg(keep)::uuid[]);

-- name: Attach :execrows
-- Agreeing again changes nothing of since when.
UPDATE datasets.fillers SET agreed_by = sqlc.arg(agreed_by)::uuid,
    attached_at = CASE WHEN agreed_by = sqlc.arg(agreed_by)::uuid THEN attached_at ELSE sqlc.arg(at)::timestamptz END
WHERE data_set_id = sqlc.arg(data_set_id) AND workflow_id = sqlc.arg(workflow_id);

-- name: Detach :exec
-- Every workflow but those a person agreed for; all of them for NULL.
UPDATE datasets.fillers SET agreed_by = NULL, attached_at = NULL
WHERE data_set_id = sqlc.arg(data_set_id) AND (sqlc.narg(person)::uuid IS NULL OR agreed_by IS DISTINCT FROM sqlc.narg(person)::uuid);

-- name: SetPending :exec
UPDATE datasets.fillers SET pending_id = sqlc.narg(pending_id), pending = sqlc.narg(pending), pending_as = sqlc.narg(pending_as),
    pending_digest = sqlc.narg(pending_digest),
    pending_by = sqlc.narg(pending_by), pending_at = sqlc.narg(pending_at)
WHERE data_set_id = sqlc.arg(data_set_id) AND workflow_id = sqlc.arg(workflow_id);

-- name: Pending :many
-- The first writes that wait, the oldest first, behind the cursor, each
-- with its first rows (datasets.PreviewRows).
SELECT f.data_set_id, f.workflow_id, f.pending_id, jsonb_path_query_array(f.pending, '$[0 to 9]')::jsonb AS pending, 
    jsonb_array_length(coalesce(f.pending, '[]'))::integer AS pending_count, f.pending_as, f.pending_by, f.pending_at, d.channel_id, d.name FROM datasets.fillers f JOIN datasets.data_sets d ON d.id = f.data_set_id
WHERE f.pending_id IS NOT NULL
  AND (sqlc.narg(in_channel)::uuid IS NULL OR d.channel_id = sqlc.narg(in_channel)::uuid)
  AND (f.pending_at, f.pending_id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after)::uuid)
ORDER BY f.pending_at, f.pending_id LIMIT sqlc.arg(row_limit);

-- name: PendingByID :many
-- One with all its rows.
SELECT f.data_set_id, f.workflow_id, f.pending_id, coalesce(f.pending, '[]')::jsonb AS pending, 
    jsonb_array_length(coalesce(f.pending, '[]'))::integer AS pending_count, f.pending_as, f.pending_by, f.pending_at, d.channel_id, d.name FROM datasets.fillers f JOIN datasets.data_sets d ON d.id = f.data_set_id
WHERE f.pending_id = sqlc.arg(id)::uuid;

-- name: AcceptPending :execrows
UPDATE datasets.fillers SET accepted = pending_as, accepted_id = pending_id, accepted_digest = pending_digest,
    pending_id = NULL, pending = NULL, pending_digest = NULL, pending_as = NULL, pending_by = NULL, pending_at = NULL
WHERE pending_id = sqlc.arg(id)::uuid;

-- name: RejectPending :execrows
UPDATE datasets.fillers SET rejected_id = pending_id,
    pending_id = NULL, pending = NULL, pending_digest = NULL, pending_as = NULL, pending_by = NULL, pending_at = NULL
WHERE pending_id = sqlc.arg(id)::uuid;

-- name: ExpirePending :many
-- Drops the writes that wait since before a time, in one channel unless it
-- is NULL, but for those a legal hold covers; the channels they were in.
-- Each counts as rejected: its run would ask again with the same rows.
UPDATE datasets.fillers f SET rejected_id = f.pending_id, pending_id = NULL, pending = NULL, pending_digest = NULL, pending_as = NULL, pending_by = NULL, pending_at = NULL
FROM datasets.data_sets d
WHERE d.id = f.data_set_id AND f.pending_at < sqlc.arg(before)::timestamptz
  AND (sqlc.narg(in_channel)::uuid IS NULL OR d.channel_id = sqlc.narg(in_channel)::uuid)
  AND NOT d.channel_id = ANY(sqlc.arg(channels)::uuid[]) AND (f.pending_by IS NULL OR NOT f.pending_by = ANY(sqlc.arg(people)::uuid[]))
RETURNING d.channel_id;

-- name: ForgetAgreed :exec
UPDATE datasets.fillers SET agreed_by = NULL, attached_at = NULL WHERE agreed_by = ANY(sqlc.arg(gone)::uuid[]);

-- name: ForgetPendingBy :exec
-- As ForgetWriters, on the writes that wait.
UPDATE datasets.fillers f SET pending_by = NULL FROM datasets.data_sets d
WHERE d.id = f.data_set_id AND f.pending_by = ANY(sqlc.arg(people)::uuid[]) AND NOT d.channel_id = ANY(sqlc.arg(held)::uuid[]);
