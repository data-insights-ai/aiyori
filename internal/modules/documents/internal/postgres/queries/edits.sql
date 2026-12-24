-- name: EditsOf :many
SELECT sqlc.embed(e), d.channel_id FROM documents.edits e
JOIN documents.documents d ON d.id = e.document_id
WHERE e.document_id = sqlc.arg(document_id) ORDER BY e.created_at, e.id;

-- name: EditByID :one
SELECT sqlc.embed(e), d.channel_id FROM documents.edits e
JOIN documents.documents d ON d.id = e.document_id
WHERE e.id = sqlc.arg(id);

-- name: InsertEdit :exec
INSERT INTO documents.edits (id, document_id, suggested, version, changes, range_froms, range_tos, edited_by, for_person, accepted_by,
    run_id, workflow_id, run_depth, foreign_input, created_at)
VALUES (sqlc.arg(id), sqlc.arg(document_id), sqlc.arg(suggested), sqlc.arg(version), sqlc.arg(changes), sqlc.arg(range_froms)::integer[],
    sqlc.arg(range_tos)::integer[], sqlc.arg(edited_by), sqlc.arg(for_person), sqlc.arg(accepted_by), sqlc.arg(run_id),
    sqlc.arg(workflow_id), sqlc.arg(run_depth), sqlc.arg(foreign_input), sqlc.arg(created_at));

-- name: AcceptEdit :execrows
-- None when it was decided already.
UPDATE documents.edits SET suggested = false, accepted_by = sqlc.arg(accepted_by), version = sqlc.arg(version), changes = sqlc.arg(changes),
    range_froms = sqlc.arg(range_froms)::integer[], range_tos = sqlc.arg(range_tos)::integer[]
WHERE id = sqlc.arg(id) AND suggested;

-- name: MoveEdit :exec
-- Where an edit stands at a later version; one that is there already stays.
UPDATE documents.edits SET version = sqlc.arg(version), range_froms = sqlc.arg(range_froms)::integer[], range_tos = sqlc.arg(range_tos)::integer[]
WHERE id = sqlc.arg(id) AND version < sqlc.arg(version);

-- name: DeleteEdits :execrows
DELETE FROM documents.edits WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: TrimEdits :exec
-- The newest edits in effect of a document stay.
DELETE FROM documents.edits WHERE id IN (
    SELECT e.id FROM documents.edits e WHERE e.document_id = sqlc.arg(document_id) AND NOT e.suggested
    ORDER BY e.created_at DESC, e.id DESC OFFSET sqlc.arg(keep)::integer
);

-- name: SuggestionsIn :many
-- The suggestions that wait in conversations, the oldest first, behind the
-- cursor. A document holds 20 at most, read through its index.
SELECT sqlc.embed(e), d.channel_id FROM documents.edits e
JOIN documents.documents d ON d.id = e.document_id
WHERE d.channel_id = ANY(sqlc.arg(channel_ids)::uuid[]) AND e.suggested
  AND (e.created_at, e.id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY e.created_at, e.id LIMIT sqlc.arg(row_limit);

-- name: ForgetInEdits :exec
UPDATE documents.edits SET edited_by = nullif(edited_by, sqlc.arg(person)::uuid), for_person = nullif(for_person, sqlc.arg(person)::uuid),
    accepted_by = nullif(accepted_by, sqlc.arg(person)::uuid)
WHERE edited_by = sqlc.arg(person)::uuid OR for_person = sqlc.arg(person)::uuid OR accepted_by = sqlc.arg(person)::uuid;
