-- name: InsertSealed :exec
INSERT INTO documents.sealed (document_id, snapshot_version, snapshot_epoch, snapshot_at)
VALUES (sqlc.arg(document_id), sqlc.arg(snapshot_version), sqlc.arg(snapshot_epoch), sqlc.arg(snapshot_at));

-- name: SealedOf :many
-- What the server knows of those of ids that are sealed. A snapshot
-- somebody chose a text after is contested no more.
SELECT s.document_id, s.snapshot_version, s.snapshot_epoch, s.settled, s.due,
    (NOT s.settled AND EXISTS (
        SELECT FROM documents.sealed_objections o WHERE o.document_id = s.document_id AND o.version = s.snapshot_version
    ))::boolean AS contested
FROM documents.sealed s
WHERE s.document_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: AdvanceSealed :execrows
-- None when the document is not at the version before any more. A snapshot
-- is no change of the text: it keeps updated_at, which retention goes by.
-- searched_at goes along, as there is nothing for the search to read: so
-- the index of the documents that wait for it stays small.
UPDATE documents.documents SET version = sqlc.arg(version), saved_version = sqlc.arg(version),
    updated_by = CASE WHEN sqlc.arg(changes)::boolean THEN sqlc.narg(sent_by)::uuid ELSE updated_by END,
    updated_at = CASE WHEN sqlc.arg(changes)::boolean THEN sqlc.arg(sent_at)::timestamptz ELSE updated_at END,
    searched_at = CASE WHEN sqlc.arg(changes)::boolean THEN sqlc.arg(sent_at)::timestamptz ELSE updated_at END
WHERE id = sqlc.arg(id) AND version = sqlc.arg(version)::integer - 1;

-- name: InsertSealedEntry :exec
INSERT INTO documents.sealed_entries (document_id, version, kind, ref, sealed, sent_by, sent_at)
VALUES (sqlc.arg(document_id), sqlc.arg(version), sqlc.arg(kind), sqlc.arg(ref), sqlc.arg(sealed), sqlc.arg(sent_by), sqlc.arg(sent_at));

-- name: TakeSnapshot :exec
UPDATE documents.sealed SET snapshot_version = sqlc.arg(version), snapshot_epoch = sqlc.arg(epoch), snapshot_at = sqlc.arg(sent_at),
    settled = false, due = false
WHERE document_id = sqlc.arg(document_id);

-- name: Settle :exec
UPDATE documents.sealed SET settled = true WHERE document_id = sqlc.arg(document_id);

-- name: InsertObjection :execrows
-- None when the member objected to that snapshot already.
INSERT INTO documents.sealed_objections (document_id, ref, version, sealed, sent_by, sent_at)
VALUES (sqlc.arg(document_id), sqlc.arg(ref), sqlc.arg(version), sqlc.arg(sealed), sqlc.arg(sent_by), sqlc.arg(sent_at))
ON CONFLICT DO NOTHING;

-- name: SealedByRef :many
-- The entry or the objection a device knows by ref.
SELECT document_id, version, kind, ref, sealed, sent_by, sent_at FROM documents.sealed_entries e
WHERE e.document_id = sqlc.arg(document_id) AND e.ref = sqlc.arg(ref)
UNION ALL
SELECT document_id, version, 'objection'::text AS kind, ref, sealed, sent_by, sent_at FROM documents.sealed_objections o
WHERE o.document_id = sqlc.arg(document_id) AND o.ref = sqlc.arg(ref);

-- name: SealedAfter :many
-- Up to row_limit entries after a version, ending with the one that brings
-- their size to max_bytes; the sizes are read without the entries.
SELECT e.* FROM documents.sealed_entries e
JOIN (
    SELECT s.version, sum(octet_length(s.sealed)) OVER (ORDER BY s.version) - octet_length(s.sealed) AS bytes_before
    FROM documents.sealed_entries s
    WHERE s.document_id = sqlc.arg(document_id) AND s.version > sqlc.arg(after)
    ORDER BY s.version
    LIMIT sqlc.arg(row_limit)
) w ON w.version = e.version
WHERE e.document_id = sqlc.arg(document_id) AND w.bytes_before < sqlc.arg(max_bytes)::bigint
ORDER BY e.version;

-- name: ObjectionsTo :many
-- As SealedAfter, the objections to a snapshot by their refs.
SELECT o.* FROM documents.sealed_objections o
JOIN (
    SELECT s.ref, sum(octet_length(s.sealed)) OVER (ORDER BY s.ref) - octet_length(s.sealed) AS bytes_before
    FROM documents.sealed_objections s
    WHERE s.document_id = sqlc.arg(document_id) AND s.version = sqlc.arg(version) AND s.ref > sqlc.arg(after)::uuid
    ORDER BY s.ref
    LIMIT sqlc.arg(row_limit)
) w ON w.ref = o.ref
WHERE o.document_id = sqlc.arg(document_id) AND w.bytes_before < sqlc.arg(max_bytes)::bigint
ORDER BY o.ref;

-- name: SnapshotsBefore :many
-- The snapshots of a document, the newest first, before a version (0 for
-- the first page), without what they hold.
SELECT version, sent_by, sent_at FROM documents.sealed_entries
WHERE document_id = sqlc.arg(document_id) AND kind = 'snapshot'
  AND (sqlc.arg(before)::integer = 0 OR version < sqlc.arg(before)::integer)
ORDER BY version DESC
LIMIT sqlc.arg(row_limit);

-- name: MarkSnapshotsDue :many
-- The documents whose newest snapshot is older than before and whose text
-- changed since; in one conversation, or in every one for none.
UPDATE documents.sealed s SET due = true
FROM documents.documents d
WHERE d.id = s.document_id AND NOT s.due AND s.snapshot_at < sqlc.arg(before) AND d.version > s.snapshot_version
  AND (sqlc.narg(channel_id)::uuid IS NULL OR d.channel_id = sqlc.narg(channel_id)::uuid)
RETURNING d.id, d.channel_id, d.message_id, d.title, d.version, d.created_by, d.updated_by, d.created_at, d.updated_at, d.channel_document;

-- name: PruneSealedEntries :exec
-- The entries sent before a time that a later snapshot without open
-- objections covers, from the oldest on: what stays has no gap.
DELETE FROM documents.sealed_entries e
USING documents.sealed s
WHERE s.document_id = e.document_id AND e.document_id = sqlc.arg(document_id) AND e.version < s.snapshot_version
  AND (s.settled OR NOT EXISTS (
    SELECT FROM documents.sealed_objections o WHERE o.document_id = s.document_id AND o.version = s.snapshot_version
  ))
  AND NOT EXISTS (
    SELECT FROM documents.sealed_entries k
    WHERE k.document_id = e.document_id AND k.version <= e.version AND k.sent_at >= sqlc.arg(before)
  );

-- name: PruneObjections :exec
-- The objections to snapshots PruneSealedEntries deleted.
DELETE FROM documents.sealed_objections o
WHERE o.document_id = sqlc.arg(document_id) AND NOT EXISTS (
    SELECT FROM documents.sealed_entries e WHERE e.document_id = o.document_id AND e.version = o.version
);

-- name: SealedBy :many
-- What a person's devices sealed, by document and ref.
SELECT document_id, version, kind, ref, sealed, sent_by, sent_at FROM documents.sealed_entries e
WHERE e.sent_by = sqlc.arg(person)::uuid AND (e.document_id, e.ref) > (sqlc.arg(after_document)::uuid, sqlc.arg(after_ref)::uuid)
UNION ALL
SELECT document_id, version, 'objection'::text AS kind, ref, sealed, sent_by, sent_at FROM documents.sealed_objections o
WHERE o.sent_by = sqlc.arg(person)::uuid AND (o.document_id, o.ref) > (sqlc.arg(after_document)::uuid, sqlc.arg(after_ref)::uuid)
ORDER BY document_id, ref
LIMIT sqlc.arg(row_limit);

-- name: SealedHistory :many
-- What was sealed for a document, by version and ref.
SELECT document_id, version, kind, ref, sealed, sent_by, sent_at FROM documents.sealed_entries e
WHERE e.document_id = sqlc.arg(document_id) AND (e.version, e.ref) > (sqlc.arg(after_version)::integer, sqlc.arg(after_ref)::uuid)
UNION ALL
SELECT document_id, version, 'objection'::text AS kind, ref, sealed, sent_by, sent_at FROM documents.sealed_objections o
WHERE o.document_id = sqlc.arg(document_id) AND (o.version, o.ref) > (sqlc.arg(after_version)::integer, sqlc.arg(after_ref)::uuid)
ORDER BY version, ref
LIMIT sqlc.arg(row_limit);

-- name: ForgetSealers :exec
UPDATE documents.sealed_entries SET sent_by = NULL
WHERE document_id = sqlc.arg(document_id) AND sent_by = ANY(sqlc.arg(people)::uuid[]);

-- name: ForgetObjectors :exec
UPDATE documents.sealed_objections SET sent_by = NULL
WHERE document_id = sqlc.arg(document_id) AND sent_by = ANY(sqlc.arg(people)::uuid[]);
