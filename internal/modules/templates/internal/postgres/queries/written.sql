-- name: LockWritten :exec
-- One write that a limit holds for at a time, so two at once cannot both
-- take the last place; until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('templates.written', 0));

-- name: CountWritten :one
SELECT count(*) FILTER (WHERE author_id = sqlc.arg(author_id)::uuid) AS of_author, count(*) FILTER (WHERE scope = 'workspace') AS of_workspace
FROM templates.definitions WHERE author_id = sqlc.arg(author_id)::uuid OR scope = 'workspace';

-- name: InsertWritten :exec
INSERT INTO templates.definitions (id, scope, author_id, version, texts, definition, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(scope), sqlc.arg(author_id), sqlc.arg(version), sqlc.arg(texts), sqlc.arg(definition), sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: UpdateWritten :execrows
UPDATE templates.definitions SET scope = sqlc.arg(scope), version = sqlc.arg(version), texts = sqlc.arg(texts), definition = sqlc.arg(definition),
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND version = sqlc.arg(from_version);

-- name: DeleteWritten :execrows
DELETE FROM templates.definitions WHERE id = $1 AND version = $2;

-- name: Written :one
SELECT * FROM templates.definitions WHERE id = $1;

-- name: VisibleWritten :many
-- Without the definitions, up to 256 KiB each.
SELECT id, scope, author_id, version, texts, created_at, updated_at FROM templates.definitions
WHERE (scope = 'workspace' OR author_id = sqlc.arg(viewer)::uuid) AND (sqlc.narg(before)::uuid IS NULL OR id < sqlc.narg(before)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(max_rows);

-- name: WrittenBy :many
SELECT * FROM templates.definitions WHERE author_id = $1 ORDER BY id;

-- name: DeletePersonWritten :exec
DELETE FROM templates.definitions WHERE author_id = $1 AND scope = 'person';

-- name: ForgetAuthor :exec
UPDATE templates.definitions SET author_id = NULL WHERE author_id = $1;

-- name: Policy :many
SELECT * FROM templates.policy;

-- name: InsertPolicy :execrows
INSERT INTO templates.policy (version, apply, write_person, write_workspace, hidden, per_person, workspace, definition_bytes, parts, channels, updated_by, updated_at)
VALUES (sqlc.arg(version), sqlc.arg(apply), sqlc.arg(write_person), sqlc.arg(write_workspace), sqlc.arg(hidden)::text[], sqlc.arg(per_person),
    sqlc.arg(workspace), sqlc.arg(definition_bytes), sqlc.arg(parts), sqlc.arg(channels), sqlc.arg(updated_by), sqlc.arg(updated_at))
ON CONFLICT (id) DO NOTHING;

-- name: UpdatePolicy :execrows
UPDATE templates.policy SET version = sqlc.arg(version), apply = sqlc.arg(apply), write_person = sqlc.arg(write_person),
    write_workspace = sqlc.arg(write_workspace), hidden = sqlc.arg(hidden)::text[], per_person = sqlc.arg(per_person), workspace = sqlc.arg(workspace),
    definition_bytes = sqlc.arg(definition_bytes), parts = sqlc.arg(parts), channels = sqlc.arg(channels), updated_by = sqlc.arg(updated_by),
    updated_at = sqlc.arg(updated_at)
WHERE version = sqlc.arg(from_version);

-- name: ForgetPolicySetter :exec
UPDATE templates.policy SET updated_by = NULL WHERE updated_by = $1;
