-- name: InsertRun :exec
INSERT INTO imports.runs (id, state, failure, created_at, updated_at, created_by, archive_size, archived)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: Run :one
SELECT * FROM imports.runs WHERE id = $1;

-- name: RunForUpdate :one
SELECT * FROM imports.runs WHERE id = $1 FOR UPDATE;

-- name: Runs :many
SELECT * FROM imports.runs WHERE id < $1 ORDER BY id DESC LIMIT $2;

-- name: SaveRun :execrows
UPDATE imports.runs SET state = $2, failure = $3, updated_at = $4, finished_at = $5, archived = $6, teams = $7, bots = $8,
    team = $9, confirmed_bots = $10, lines_done = $11, lines_total = $12, counts = $13, created_by = $14,
    archive_size = $15, jsonl_size = $16, jsonl_copied = $17, line_offset = $18
WHERE id = $1;

-- name: DeleteRun :execrows
DELETE FROM imports.runs WHERE id = $1;

-- name: Uploading :execrows
-- A long upload says that it goes on.
UPDATE imports.runs SET updated_at = $2 WHERE id = $1 AND state = 'uploading';

-- name: AddProblem :execrows
INSERT INTO imports.problems (run_id, line, reason, name) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- name: Problems :many
SELECT line, reason, name FROM imports.problems WHERE run_id = $1 ORDER BY line, reason, name LIMIT $2;

-- name: Objects :many
SELECT source_key, target_id FROM imports.objects
WHERE namespace = $1 AND kind = $2 AND source_key = ANY(sqlc.arg(keys)::text[]);

-- name: PutObject :exec
INSERT INTO imports.objects (namespace, kind, source_key, target_id, run_id) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT DO NOTHING;

-- name: Targets :many
SELECT target_id FROM imports.objects WHERE namespace = $1 AND kind = ANY(sqlc.arg(kinds)::text[]) ORDER BY target_id;

-- name: RunObjects :many
SELECT target_id FROM imports.objects WHERE namespace = $1 AND kind = $2 AND run_id = $3 ORDER BY target_id;

-- name: ObjectsOf :many
SELECT * FROM imports.objects WHERE target_id = $1 ORDER BY namespace, kind, source_key;

-- name: ForgetTarget :exec
DELETE FROM imports.objects WHERE target_id = $1;

-- name: ForgetCreator :exec
UPDATE imports.runs SET created_by = NULL WHERE created_by = $1;

-- name: ArchivesBefore :many
SELECT * FROM imports.runs WHERE (archived OR state = 'uploading') AND state <> 'done' AND updated_at < $1 ORDER BY updated_at LIMIT 100;

-- name: Given :many
SELECT * FROM imports.given WHERE message_id = $1;

-- name: PutGiven :exec
INSERT INTO imports.given (message_id, user_id, what, run_id)
SELECT unnest(sqlc.arg(message_ids)::uuid[]), unnest(sqlc.arg(user_ids)::uuid[]), unnest(sqlc.arg(whats)::text[]), unnest(sqlc.arg(run_ids)::uuid[])
ON CONFLICT DO NOTHING;

-- name: ForgetGiven :exec
DELETE FROM imports.given WHERE message_id = ANY(sqlc.arg(message_ids)::uuid[]);

-- name: ForgetGivenBy :exec
DELETE FROM imports.given WHERE user_id = $1;

-- name: GivenMessages :many
-- The messages imports gave to, after one, in order: the retention sweep
-- pages through them.
SELECT DISTINCT message_id FROM imports.given WHERE message_id > $1 ORDER BY message_id LIMIT $2;
