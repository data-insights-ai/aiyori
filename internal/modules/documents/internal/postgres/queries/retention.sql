-- name: LockHolds :exec
-- Shared, around a removal that keeps what legal holds cover (chat.HoldsLock).
SELECT pg_advisory_xact_lock_shared(hashtextextended('chat.holds', 0));

-- name: DocumentsOfMessages :many
SELECT id, channel_id, message_id, title, version, created_by, updated_by, created_at, updated_at, channel_document
FROM documents.documents WHERE message_id = ANY(sqlc.arg(message_ids)::uuid[]) ORDER BY id;

-- name: FirstCommit :one
-- The version of the oldest commit kept, 0 for none.
SELECT coalesce(min(version), 0)::integer AS version FROM documents.commits WHERE document_id = sqlc.arg(document_id);

-- name: ExpiringDocuments :many
-- Documents nobody changed since before, in one conversation or, without
-- one, in all; not a channel's document, nor one that was until then.
SELECT id FROM documents.documents
WHERE updated_at < sqlc.arg(before) AND NOT channel_document
  AND (channel_document_until IS NULL OR channel_document_until < sqlc.arg(before))
  AND (sqlc.narg(channel_id)::uuid IS NULL OR channel_id = sqlc.narg(channel_id)::uuid)
  AND id > sqlc.arg(after)
ORDER BY id
LIMIT sqlc.arg(row_limit);

-- name: PrunableDocuments :many
-- Documents with a commit PruneCommits, a version PruneVersions, an entry
-- PruneSealedEntries or an edit PruneEdits removes, or with what a legal hold
-- left of edits.
SELECT d.id FROM documents.documents d
WHERE d.id > sqlc.arg(after)
  AND (sqlc.narg(channel_id)::uuid IS NULL OR d.channel_id = sqlc.narg(channel_id)::uuid)
  AND (EXISTS (
      SELECT FROM documents.commits c
      WHERE c.document_id = d.id AND c.version <= d.saved_version AND c.sent_at < sqlc.arg(commits_before)::timestamptz
  ) OR EXISTS (
      SELECT FROM documents.versions v
      WHERE v.document_id = d.id AND v.saved_at < sqlc.arg(versions_before)::timestamptz
        AND v.version < (SELECT max(l.version) FROM documents.versions l WHERE l.document_id = d.id)
  ) OR EXISTS (
      SELECT FROM documents.sealed s JOIN documents.sealed_entries e ON e.document_id = s.document_id
      WHERE s.document_id = d.id AND e.sent_at < sqlc.arg(versions_before)::timestamptz AND e.version < s.snapshot_version
        AND e.version = (SELECT min(f.version) FROM documents.sealed_entries f WHERE f.document_id = d.id)
        AND (s.settled OR NOT EXISTS (
            SELECT FROM documents.sealed_objections o WHERE o.document_id = d.id AND o.version = s.snapshot_version))
  ) OR EXISTS (
      SELECT FROM documents.edits e WHERE e.document_id = d.id
        AND (e.created_at < sqlc.arg(versions_before)::timestamptz OR e.removed OR e.rejected AND e.changes <> '[]')
  ))
ORDER BY d.id
LIMIT sqlc.arg(row_limit);

-- name: PruneCommits :exec
-- From the oldest up to the last one sent before a time, so the rest has
-- no gap, but none of those no version was looked at for yet.
DELETE FROM documents.commits c
WHERE c.document_id = sqlc.arg(document_id) AND c.version <= (
    SELECT max(o.version) FROM documents.commits o
    JOIN documents.documents d ON d.id = o.document_id
    WHERE o.document_id = sqlc.arg(document_id) AND o.sent_at < sqlc.arg(before) AND o.version <= d.saved_version
);

-- name: PruneVersions :exec
-- Those written before a time, but the newest.
DELETE FROM documents.versions v
WHERE v.document_id = sqlc.arg(document_id) AND v.saved_at < sqlc.arg(before)
  AND v.version < (SELECT max(l.version) FROM documents.versions l WHERE l.document_id = sqlc.arg(document_id));

-- name: DocumentsNaming :many
-- Which of some documents name one of people anywhere.
SELECT d.id FROM documents.documents d
WHERE d.id = ANY(sqlc.arg(ids)::uuid[]) AND (
    d.created_by = ANY(sqlc.arg(people)::uuid[]) OR d.updated_by = ANY(sqlc.arg(people)::uuid[])
    OR EXISTS (SELECT FROM documents.commits c WHERE c.document_id = d.id AND c.sent_by = ANY(sqlc.arg(people)::uuid[]))
    OR EXISTS (SELECT FROM documents.versions v WHERE v.document_id = d.id AND v.authors && sqlc.arg(people)::uuid[])
    OR EXISTS (SELECT FROM documents.sealed_entries e WHERE e.document_id = d.id AND e.sent_by = ANY(sqlc.arg(people)::uuid[]))
    OR EXISTS (SELECT FROM documents.sealed_objections o WHERE o.document_id = d.id AND o.sent_by = ANY(sqlc.arg(people)::uuid[]))
    OR EXISTS (SELECT FROM documents.edits e WHERE e.document_id = d.id AND (e.edited_by = ANY(sqlc.arg(people)::uuid[]) OR e.for_person = ANY(sqlc.arg(people)::uuid[])
        OR e.accepted_by = ANY(sqlc.arg(people)::uuid[]))))
ORDER BY d.id;

-- name: DocumentsNamingAfter :many
-- All documents that name one of people anywhere, each part by its index.
SELECT n.id::uuid AS id FROM (
    SELECT d.id FROM documents.documents d WHERE d.created_by = ANY(sqlc.arg(people)::uuid[])
    UNION SELECT u.id FROM documents.documents u WHERE u.updated_by = ANY(sqlc.arg(people)::uuid[])
    UNION SELECT c.document_id FROM documents.commits c WHERE c.sent_by = ANY(sqlc.arg(people)::uuid[])
    UNION SELECT v.document_id FROM documents.versions v WHERE v.authors && sqlc.arg(people)::uuid[]
    UNION SELECT e.document_id FROM documents.sealed_entries e WHERE e.sent_by = ANY(sqlc.arg(people)::uuid[])
    UNION SELECT o.document_id FROM documents.sealed_objections o WHERE o.sent_by = ANY(sqlc.arg(people)::uuid[])
    UNION SELECT e.document_id FROM documents.edits e WHERE e.edited_by = ANY(sqlc.arg(people)::uuid[])
    UNION SELECT f.document_id FROM documents.edits f WHERE f.for_person = ANY(sqlc.arg(people)::uuid[])
    UNION SELECT a.document_id FROM documents.edits a WHERE a.accepted_by = ANY(sqlc.arg(people)::uuid[])
) n
WHERE n.id > sqlc.arg(after)::uuid
ORDER BY n.id
LIMIT sqlc.arg(row_limit);

-- name: NamedPeople :many
-- The accounts the module names anywhere, by id; only a demo instance asks.
SELECT n.person::uuid AS person FROM (
    SELECT d.created_by AS person FROM documents.documents d
    UNION SELECT u.updated_by FROM documents.documents u
    UNION SELECT c.sent_by FROM documents.commits c
    UNION SELECT unnest(v.authors) FROM documents.versions v
    UNION SELECT e.sent_by FROM documents.sealed_entries e
    UNION SELECT o.sent_by FROM documents.sealed_objections o
    UNION SELECT e.edited_by FROM documents.edits e
    UNION SELECT f.for_person FROM documents.edits f
    UNION SELECT a.accepted_by FROM documents.edits a
    UNION SELECT p.updated_by FROM documents.policy p
) n
WHERE n.person > sqlc.arg(after)::uuid
ORDER BY n.person
LIMIT sqlc.arg(row_limit);

-- name: ForgetInDocument :exec
UPDATE documents.documents SET
    created_by = CASE WHEN created_by = ANY(sqlc.arg(people)::uuid[]) THEN NULL ELSE created_by END,
    updated_by = CASE WHEN updated_by = ANY(sqlc.arg(people)::uuid[]) THEN NULL ELSE updated_by END
WHERE id = sqlc.arg(id) AND (created_by = ANY(sqlc.arg(people)::uuid[]) OR updated_by = ANY(sqlc.arg(people)::uuid[]));

-- name: ForgetSenders :exec
UPDATE documents.commits SET sent_by = NULL
WHERE document_id = sqlc.arg(document_id) AND sent_by = ANY(sqlc.arg(people)::uuid[]);

-- name: ForgetAuthors :exec
UPDATE documents.versions SET authors = ARRAY(
    SELECT a.author FROM unnest(authors) WITH ORDINALITY AS a (author, place)
    WHERE a.author <> ALL(sqlc.arg(people)::uuid[]) ORDER BY a.place)
WHERE document_id = sqlc.arg(document_id) AND authors && sqlc.arg(people)::uuid[];

-- name: ForgetSetters :exec
UPDATE documents.policy SET updated_by = NULL WHERE updated_by = ANY(sqlc.arg(people)::uuid[]);

-- name: VersionsBy :many
SELECT document_id, version, authors, saved_at FROM documents.versions
WHERE authors @> ARRAY[sqlc.arg(person)::uuid]
  AND (document_id, version) > (sqlc.arg(after_document)::uuid, sqlc.arg(after_version)::integer)
ORDER BY document_id, version
LIMIT sqlc.arg(row_limit);

-- name: HeldChannels :many
-- Conversations with a document that lived in a hold's time and is in a
-- conversation or names a person of the hold. An edit of automation counts
-- by when it was made: a suggestion leaves updated_at as it is.
SELECT DISTINCT d.channel_id FROM documents.documents d
WHERE (sqlc.narg(from_at)::timestamptz IS NULL OR d.updated_at >= sqlc.narg(from_at)::timestamptz
    OR EXISTS (SELECT FROM documents.edits s WHERE s.document_id = d.id AND s.created_at >= sqlc.narg(from_at)::timestamptz))
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR d.created_at < sqlc.narg(to_at)::timestamptz)
  AND (d.channel_id = ANY(sqlc.arg(channels)::uuid[])
    OR d.created_by = ANY(sqlc.arg(people)::uuid[]) OR d.updated_by = ANY(sqlc.arg(people)::uuid[])
    OR EXISTS (SELECT FROM documents.commits c WHERE c.document_id = d.id AND c.sent_by = ANY(sqlc.arg(people)::uuid[]))
    OR EXISTS (SELECT FROM documents.versions v WHERE v.document_id = d.id AND v.authors && sqlc.arg(people)::uuid[])
    OR EXISTS (SELECT FROM documents.sealed_entries e WHERE e.document_id = d.id AND e.sent_by = ANY(sqlc.arg(people)::uuid[]))
    OR EXISTS (SELECT FROM documents.sealed_objections o WHERE o.document_id = d.id AND o.sent_by = ANY(sqlc.arg(people)::uuid[]))
    OR EXISTS (SELECT FROM documents.edits e WHERE e.document_id = d.id AND (e.edited_by = ANY(sqlc.arg(people)::uuid[]) OR e.for_person = ANY(sqlc.arg(people)::uuid[])
        OR e.accepted_by = ANY(sqlc.arg(people)::uuid[]))))
ORDER BY d.channel_id;
