-- name: InsertApplied :exec
INSERT INTO templates.applied (id, template_id, source, version, parameter_values, applied_by, owner_id, applied_at, parts)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: Applied :one
SELECT id, template_id, source, version, parameter_values, applied_by, owner_id, applied_at, parts
FROM templates.applied WHERE id = $1;

-- name: VisibleApplied :many
SELECT id, template_id, source, version, parameter_values, applied_by, owner_id, applied_at, parts
FROM templates.applied
WHERE (owner_id = sqlc.arg(viewer)::uuid OR applied_by = sqlc.arg(viewer)::uuid OR (sqlc.arg(admin)::boolean AND owner_id IS NULL))
  AND (sqlc.narg(before)::uuid IS NULL OR id < sqlc.narg(before)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(max_rows);

-- name: AppliedOwnedBy :many
SELECT id, template_id, source, version, parameter_values, applied_by, owner_id, applied_at, parts
FROM templates.applied WHERE owner_id = $1 ORDER BY id;

-- name: DeleteApplied :execrows
DELETE FROM templates.applied WHERE id = $1;

-- name: DeleteAppliedOwnedBy :exec
DELETE FROM templates.applied WHERE owner_id = $1;

-- name: ForgetApplier :exec
UPDATE templates.applied SET applied_by = NULL WHERE applied_by = $1;

-- name: AppliedPartsForUpdate :one
SELECT parts FROM templates.applied WHERE id = $1 FOR UPDATE;

-- name: SetAppliedParts :exec
UPDATE templates.applied SET parts = $2 WHERE id = $1;

-- name: AppliedForUpdate :one
SELECT id, template_id, source, version, parameter_values, applied_by, owner_id, applied_at, parts
FROM templates.applied WHERE id = $1 FOR UPDATE;

-- name: ReplaceApplied :exec
UPDATE templates.applied SET version = $2, parameter_values = $3, parts = $4 WHERE id = $1;

-- name: AppliedNaming :many
SELECT id, parameter_values FROM templates.applied
WHERE position(sqlc.arg(person)::text IN parameter_values::text) > 0
FOR UPDATE;

-- name: SetAppliedValues :exec
UPDATE templates.applied SET parameter_values = $2 WHERE id = $1;
