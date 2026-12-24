-- name: UnindexedDocuments :many
-- The documents that changed since their words were written, the newest
-- change first, which a round asks for every few seconds.
SELECT id FROM documents.documents
WHERE searched_at IS DISTINCT FROM updated_at
ORDER BY updated_at DESC
LIMIT sqlc.arg(row_limit);

-- name: MarkIndexed :execrows
-- None when the document changed again or is gone.
UPDATE documents.documents SET searched_at = updated_at
WHERE id = sqlc.arg(id) AND updated_at = sqlc.arg(updated_at);

-- name: SetWords :exec
-- The words are folded already, so they go into the index as they are.
INSERT INTO documents.words (document_id, words)
VALUES (sqlc.arg(document_id), array_to_tsvector(sqlc.arg(words)::text[]))
ON CONFLICT (document_id) DO UPDATE SET words = excluded.words;

-- name: FindDocuments :many
SELECT d.id
FROM documents.words w
JOIN documents.documents d ON d.id = w.document_id
WHERE w.words @@ sqlc.arg(query)::text::tsquery
  AND d.channel_id = ANY(sqlc.arg(channel_ids)::uuid[])
  AND (sqlc.narg(since)::timestamptz IS NULL OR d.updated_at >= sqlc.narg(since)::timestamptz)
  AND (sqlc.narg(until)::timestamptz IS NULL OR d.updated_at < sqlc.narg(until)::timestamptz)
ORDER BY d.updated_at DESC, d.id DESC
LIMIT sqlc.arg(row_limit);
