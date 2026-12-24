-- name: LockDrafts :exec
-- Counting a person's drafts and adding one are one step for each person.
SELECT pg_advisory_xact_lock(hashtextextended('workflows.drafts:' || sqlc.arg(person_id)::uuid::text, 0));

-- name: CountDrafts :one
SELECT count(*) FROM workflows.drafts WHERE person_id = $1;

-- name: InsertDraft :exec
INSERT INTO workflows.drafts (id, person_id, channel_id, name, definition, autonomy, version, proposed_by, foreign_input, created_at, updated_at)
VALUES ($1, $2, sqlc.narg(channel_id), $3, $4, $5, $6, sqlc.narg(proposed_by), $7, $8, $9);

-- name: Draft :one
SELECT id, person_id, channel_id, name, definition, autonomy, version, proposed_by, foreign_input, created_at, updated_at
FROM workflows.drafts
WHERE person_id = $1 AND id = $2;

-- name: DraftsOf :many
SELECT id, person_id, channel_id, name, definition, autonomy, version, proposed_by, foreign_input, created_at, updated_at
FROM workflows.drafts
WHERE person_id = $1
ORDER BY created_at, id;

-- name: UpdateDraft :execrows
-- Every change is a new version, so a draft read before it is stale.
UPDATE workflows.drafts
SET name = $4, definition = $5, autonomy = $6, version = version + 1, foreign_input = $7, updated_at = $8
WHERE person_id = $1 AND id = $2 AND version = $3;

-- name: DeleteDraft :execrows
DELETE FROM workflows.drafts WHERE person_id = $1 AND id = $2;

-- name: TakeDraft :execrows
-- The draft as it was read becomes a workflow; one changed or taken
-- meanwhile does not.
DELETE FROM workflows.drafts WHERE person_id = $1 AND id = $2 AND version = $3;

-- name: ExpireDrafts :many
DELETE FROM workflows.drafts
WHERE id IN (SELECT d.id FROM workflows.drafts d WHERE d.created_at < sqlc.arg(before) ORDER BY d.created_at LIMIT sqlc.arg(row_limit))
RETURNING id, person_id, channel_id, version;

-- name: EraseDraftsOf :many
DELETE FROM workflows.drafts WHERE person_id = $1 RETURNING id, person_id, channel_id, version;

-- name: UnnameDrafts :exec
UPDATE workflows.drafts SET proposed_by = NULL WHERE proposed_by = $1;
