-- name: EditsOf :many
SELECT sqlc.embed(e), d.channel_id FROM documents.edits e
JOIN documents.documents d ON d.id = e.document_id
WHERE e.document_id = sqlc.arg(document_id) AND NOT e.rejected AND NOT e.removed ORDER BY e.created_at, e.id;

-- name: EditByID :one
SELECT sqlc.embed(e), d.channel_id FROM documents.edits e
JOIN documents.documents d ON d.id = e.document_id
WHERE e.id = sqlc.arg(id) AND NOT e.removed;

-- name: FreeEditID :exec
-- A removed edit a legal hold keeps holds no id: sent again, the edit is
-- taken as if it were gone.
UPDATE documents.edits SET id = gen_random_uuid() WHERE id = sqlc.arg(id) AND removed;

-- name: InsertEdit :execrows
-- None when there is an edit of this id already.
INSERT INTO documents.edits (id, document_id, suggested, version, changes, range_froms, range_tos, edited_by, for_person, accepted_by,
    run_id, workflow_id, run_depth, foreign_input, created_at)
VALUES (sqlc.arg(id), sqlc.arg(document_id), sqlc.arg(suggested), sqlc.arg(version), sqlc.arg(changes), sqlc.arg(range_froms)::integer[],
    sqlc.arg(range_tos)::integer[], sqlc.arg(edited_by), sqlc.arg(for_person), sqlc.arg(accepted_by), sqlc.arg(run_id),
    sqlc.arg(workflow_id), sqlc.arg(run_depth), sqlc.arg(foreign_input), sqlc.arg(created_at))
ON CONFLICT (id) DO NOTHING;

-- name: AcceptEdit :execrows
-- None when it was decided already.
UPDATE documents.edits SET suggested = false, accepted_by = sqlc.arg(accepted_by), version = sqlc.arg(version), changes = sqlc.arg(changes),
    range_froms = sqlc.arg(range_froms)::integer[], range_tos = sqlc.arg(range_tos)::integer[]
WHERE id = sqlc.arg(id) AND suggested AND NOT removed;

-- name: RejectEdit :execrows
-- None when it was decided already.
UPDATE documents.edits SET suggested = false, rejected = true,
    changes = CASE WHEN sqlc.arg(keep_text)::boolean THEN changes ELSE '[]' END,
    range_froms = CASE WHEN sqlc.arg(keep_text)::boolean THEN range_froms ELSE '{}' END,
    range_tos = CASE WHEN sqlc.arg(keep_text)::boolean THEN range_tos ELSE '{}' END,
    foreign_input = CASE WHEN sqlc.arg(keep_text)::boolean THEN foreign_input END
WHERE id = sqlc.arg(id) AND suggested AND NOT removed;

-- name: SuggestedIn :one
SELECT count(*)::integer AS suggestions, coalesce(sum(octet_length(changes)), 0)::bigint AS bytes
FROM documents.edits WHERE document_id = sqlc.arg(document_id) AND suggested AND NOT removed;

-- name: MoveEdit :exec
-- Where an edit stands at a later version; one that is there already stays.
UPDATE documents.edits SET version = sqlc.arg(version), range_froms = sqlc.arg(range_froms)::integer[], range_tos = sqlc.arg(range_tos)::integer[]
WHERE id = sqlc.arg(id) AND version < sqlc.arg(version);

-- name: DeleteEdits :execrows
DELETE FROM documents.edits WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND NOT removed;

-- name: HideEdits :execrows
-- DeleteEdits while a legal hold covers the document.
UPDATE documents.edits SET removed = true WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND NOT removed;

-- name: EditsOver :many
-- What a document has too much of: the newest edits in effect stay, up to
-- keep and as long as the ones newer than each have less than most_bytes; of
-- the rejected ones the newest up to keep, and each a legal hold kept the
-- text of.
SELECT o.id FROM (
    SELECT e.id, row_number() OVER newest AS place,
        sum(octet_length(e.changes)) OVER (newest ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING) AS newer_bytes
    FROM documents.edits e WHERE e.document_id = sqlc.arg(document_id) AND NOT e.suggested AND NOT e.removed
      AND NOT (e.rejected AND e.changes <> '[]')
    WINDOW newest AS (PARTITION BY e.rejected ORDER BY e.created_at DESC, e.id DESC)
) o WHERE o.place > sqlc.arg(keep)::integer OR o.newer_bytes >= sqlc.arg(most_bytes)::bigint;

-- name: SuggestionsIn :many
-- The suggestions that wait in conversations, the oldest first, behind the
-- cursor. A document holds 20 at most, read through its index.
SELECT sqlc.embed(e), d.channel_id FROM documents.edits e
JOIN documents.documents d ON d.id = e.document_id
WHERE d.channel_id = ANY(sqlc.arg(channel_ids)::uuid[]) AND e.suggested AND NOT e.removed
  AND (e.created_at, e.id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY e.created_at, e.id LIMIT sqlc.arg(row_limit);

-- name: EditsAfter :many
-- All of a document, rejected and removed ones too, by id.
SELECT sqlc.embed(e), d.channel_id FROM documents.edits e
JOIN documents.documents d ON d.id = e.document_id
WHERE e.document_id = sqlc.arg(document_id) AND e.id > sqlc.arg(after)
ORDER BY e.id LIMIT sqlc.arg(row_limit);

-- name: EditsBy :many
-- Those for a person or accepted by them, by id, but none that is there for
-- a legal hold alone.
SELECT sqlc.embed(e), d.channel_id FROM documents.edits e
JOIN documents.documents d ON d.id = e.document_id
WHERE (e.for_person = sqlc.arg(person)::uuid OR e.accepted_by = sqlc.arg(person)::uuid) AND NOT e.removed AND e.id > sqlc.arg(after)
ORDER BY e.id LIMIT sqlc.arg(row_limit);

-- name: PruneEdits :exec
-- Those made before a time, with the text they replaced or suggest.
DELETE FROM documents.edits WHERE document_id = sqlc.arg(document_id) AND created_at < sqlc.arg(before);

-- name: LastEdit :one
-- When automation last edited a document or suggested to.
SELECT created_at FROM documents.edits WHERE document_id = sqlc.arg(document_id) ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: PruneRemovedEdits :exec
-- Those only a legal hold kept.
DELETE FROM documents.edits WHERE document_id = sqlc.arg(document_id) AND removed;

-- name: PruneRejectedText :exec
-- The text only a legal hold kept (RejectEdit).
UPDATE documents.edits SET changes = '[]', range_froms = '{}', range_tos = '{}', foreign_input = NULL
WHERE document_id = sqlc.arg(document_id) AND rejected AND changes <> '[]';

-- name: ForgetInEdits :exec
UPDATE documents.edits SET
    edited_by = CASE WHEN edited_by = ANY(sqlc.arg(people)::uuid[]) THEN NULL ELSE edited_by END,
    for_person = CASE WHEN for_person = ANY(sqlc.arg(people)::uuid[]) THEN NULL ELSE for_person END,
    accepted_by = CASE WHEN accepted_by = ANY(sqlc.arg(people)::uuid[]) THEN NULL ELSE accepted_by END
WHERE document_id = sqlc.arg(document_id) AND (edited_by = ANY(sqlc.arg(people)::uuid[])
    OR for_person = ANY(sqlc.arg(people)::uuid[]) OR accepted_by = ANY(sqlc.arg(people)::uuid[]));
