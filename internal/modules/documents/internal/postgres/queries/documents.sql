-- name: LockConversation :exec
-- One create in a conversation at a time, so two at once cannot both take
-- its last place (InsertDocument); until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('documents.create:' || sqlc.arg(channel_id)::uuid::text, 0));

-- name: InsertDocument :execrows
-- None when the conversation holds document_limit already.
INSERT INTO documents.documents (id, channel_id, message_id, title, version, tree_schema, tree, created_by, updated_by, created_at, updated_at)
SELECT sqlc.arg(id), sqlc.arg(channel_id), sqlc.arg(message_id), sqlc.arg(title), sqlc.arg(version), sqlc.arg(tree_schema), sqlc.arg(tree),
    sqlc.narg(created_by), sqlc.narg(updated_by), sqlc.arg(created_at), sqlc.arg(updated_at)
WHERE (SELECT count(*) FROM documents.documents d WHERE d.channel_id = sqlc.arg(channel_id)) < sqlc.arg(document_limit)::bigint;

-- name: Document :one
SELECT id, channel_id, message_id, title, version, created_by, updated_by, created_at, updated_at, channel_document
FROM documents.documents WHERE id = sqlc.arg(id);

-- name: DocumentState :one
SELECT * FROM documents.documents WHERE id = sqlc.arg(id);

-- name: HasMessage :one
SELECT EXISTS (SELECT 1 FROM documents.documents WHERE message_id = sqlc.arg(message_id));

-- name: DocumentsOf :many
-- A conversation's documents, the newest first, behind the cursor before
-- (NULL for the first page).
SELECT id, channel_id, message_id, title, version, created_by, updated_by, created_at, updated_at, channel_document
FROM documents.documents
WHERE channel_id = sqlc.arg(channel_id)
  AND (sqlc.narg(before)::uuid IS NULL OR id < sqlc.narg(before)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(row_limit);

-- name: RenameDocument :one
UPDATE documents.documents SET title = sqlc.arg(title), updated_by = sqlc.arg(updated_by), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id)
RETURNING id, channel_id, message_id, title, version, created_by, updated_by, created_at, updated_at, channel_document;

-- name: ChannelDocument :one
SELECT id, channel_id, message_id, title, version, created_by, updated_by, created_at, updated_at, channel_document
FROM documents.documents WHERE channel_id = sqlc.arg(channel_id) AND channel_document;

-- name: ReplaceChannelDocument :exec
-- The one another takes the place of: its retention counts from here.
UPDATE documents.documents SET channel_document = false, channel_document_until = sqlc.arg(until)::timestamptz
WHERE channel_id = sqlc.arg(channel_id) AND channel_document AND id <> sqlc.arg(id);

-- name: SetChannelDocument :one
UPDATE documents.documents SET channel_document = true, channel_document_until = NULL
WHERE id = sqlc.arg(id) AND channel_id = sqlc.arg(channel_id)
RETURNING id, channel_id, message_id, title, version, created_by, updated_by, created_at, updated_at, channel_document;

-- name: LockDocument :one
SELECT id FROM documents.documents WHERE id = sqlc.arg(id) FOR NO KEY UPDATE;

-- name: DeleteDocument :execrows
DELETE FROM documents.documents WHERE id = sqlc.arg(id);

-- name: AdvanceDocument :execrows
-- The state a commit leads to, only while no other came first, nor the
-- same one, sent twice at once.
UPDATE documents.documents SET version = sqlc.arg(version), tree_schema = sqlc.arg(tree_schema), tree = sqlc.arg(tree),
    updated_by = sqlc.arg(updated_by), updated_at = sqlc.arg(updated_at), unsaved_bytes = unsaved_bytes + sqlc.arg(bytes)::bigint
WHERE id = sqlc.arg(id) AND version = sqlc.arg(version)::integer - 1
    AND NOT EXISTS (SELECT FROM documents.commits c WHERE c.document_id = sqlc.arg(id) AND c.ref = sqlc.arg(ref));

-- name: InsertCommit :exec
INSERT INTO documents.commits (document_id, version, ref, steps, sent_by, sent_at)
VALUES (sqlc.arg(document_id), sqlc.arg(version), sqlc.arg(ref), sqlc.arg(steps), sqlc.arg(sent_by), sqlc.arg(sent_at));

-- name: CommitByRef :one
SELECT * FROM documents.commits WHERE document_id = sqlc.arg(document_id) AND ref = sqlc.arg(ref);

-- name: CommitsAfter :many
-- Up to row_limit commits after a version, ending with the one whose steps
-- bring their size to max_bytes; the sizes are read without the steps.
SELECT c.* FROM documents.commits c
JOIN (
    SELECT s.version, sum(octet_length(s.steps)) OVER (ORDER BY s.version) - octet_length(s.steps) AS bytes_before
    FROM documents.commits s
    WHERE s.document_id = sqlc.arg(document_id) AND s.version > sqlc.arg(after)
    ORDER BY s.version
    LIMIT sqlc.arg(row_limit)
) w ON w.version = c.version
WHERE c.document_id = sqlc.arg(document_id) AND w.bytes_before < sqlc.arg(max_bytes)::bigint
ORDER BY c.version;

-- name: Policy :many
-- The workspace's policy: no row while the defaults hold.
SELECT * FROM documents.policy;

-- name: InsertPolicy :execrows
-- The first policy an admin sets; of two at once one wins.
INSERT INTO documents.policy (id, version, creators, per_conversation, blocks, state_bytes, commit_bytes, updated_by, updated_at)
VALUES (true, sqlc.arg(version), sqlc.arg(creators), sqlc.arg(per_conversation), sqlc.arg(blocks), sqlc.arg(state_bytes),
    sqlc.arg(commit_bytes), sqlc.arg(updated_by), sqlc.arg(updated_at))
ON CONFLICT (id) DO NOTHING;

-- name: UpdatePolicy :execrows
-- A later policy, only while the stored one is still at from_version.
UPDATE documents.policy SET version = sqlc.arg(version), creators = sqlc.arg(creators), per_conversation = sqlc.arg(per_conversation),
    blocks = sqlc.arg(blocks), state_bytes = sqlc.arg(state_bytes), commit_bytes = sqlc.arg(commit_bytes),
    updated_by = sqlc.arg(updated_by), updated_at = sqlc.arg(updated_at)
WHERE version = sqlc.arg(from_version);

-- name: DocumentsCreatedBy :many
SELECT id, channel_id, message_id, title, version, created_by, updated_by, created_at, updated_at, channel_document
FROM documents.documents WHERE created_by = sqlc.arg(person)::uuid ORDER BY id;

-- name: CommitsBy :many
SELECT * FROM documents.commits
WHERE sent_by = sqlc.arg(person)::uuid AND (document_id, version) > (sqlc.arg(after_document)::uuid, sqlc.arg(after_version)::integer)
ORDER BY document_id, version
LIMIT sqlc.arg(row_limit);

-- name: ForgetCreator :exec
UPDATE documents.documents SET created_by = NULL WHERE created_by = sqlc.arg(person)::uuid;

-- name: ForgetUpdater :exec
UPDATE documents.documents SET updated_by = NULL WHERE updated_by = sqlc.arg(person)::uuid;

-- name: ForgetSender :exec
UPDATE documents.commits SET sent_by = NULL WHERE sent_by = sqlc.arg(person)::uuid;

-- name: ForgetPolicySetter :exec
UPDATE documents.policy SET updated_by = NULL WHERE updated_by = sqlc.arg(person)::uuid;

-- name: UnsavedDocuments :many
-- Documents with commits since the version kept last: those nobody changed
-- after quiet_since, those with many of them and those with large ones.
SELECT id FROM documents.documents
WHERE version > saved_version
  AND (updated_at <= sqlc.arg(quiet_since) OR version - saved_version >= sqlc.arg(many)::integer
    OR unsaved_bytes >= sqlc.arg(bytes)::bigint)
ORDER BY updated_at
LIMIT sqlc.arg(row_limit);

-- name: MarkSaved :execrows
-- None when another took this version, or a later one, already. What it
-- covers is taken off, so a commit that came in meanwhile stays counted.
UPDATE documents.documents SET saved_version = sqlc.arg(version), unsaved_bytes = greatest(0, unsaved_bytes - (
    SELECT coalesce(sum(octet_length(c.steps)), 0) FROM documents.commits c
    WHERE c.document_id = sqlc.arg(id) AND c.version > documents.saved_version AND c.version <= sqlc.arg(version)
))
WHERE id = sqlc.arg(id) AND saved_version < sqlc.arg(version);

-- name: AuthorsBetween :many
SELECT DISTINCT sent_by::uuid AS author FROM documents.commits
WHERE document_id = sqlc.arg(document_id) AND version > sqlc.arg(after) AND version <= sqlc.arg(up_to) AND sent_by IS NOT NULL
ORDER BY author;

-- name: InsertVersion :exec
INSERT INTO documents.versions (document_id, version, tree_schema, tree, authors, saved_at)
VALUES (sqlc.arg(document_id), sqlc.arg(version), sqlc.arg(tree_schema), sqlc.arg(tree), sqlc.arg(authors)::uuid[], sqlc.arg(saved_at));

-- name: VersionsBefore :many
-- The versions of a document, the newest first, before one (0 for the
-- first page).
SELECT version, authors, saved_at FROM documents.versions
WHERE document_id = sqlc.arg(document_id)
  AND (sqlc.arg(before)::integer = 0 OR version < sqlc.arg(before)::integer)
ORDER BY version DESC
LIMIT sqlc.arg(row_limit);

-- name: VersionState :one
SELECT * FROM documents.versions WHERE document_id = sqlc.arg(document_id) AND version = sqlc.arg(version);

-- name: ForgetAuthor :exec
UPDATE documents.versions SET authors = array_remove(authors, sqlc.arg(person)::uuid)
WHERE authors @> ARRAY[sqlc.arg(person)::uuid];

-- name: FirstWithText :many
-- Who sent the first commit after a version whose steps hold a text.
SELECT sent_by FROM documents.commits
WHERE document_id = sqlc.arg(document_id) AND version > sqlc.arg(after) AND position(sqlc.arg(text)::text IN steps) > 0
ORDER BY version
LIMIT 1;

-- name: CommentsOf :many
SELECT * FROM documents.comments WHERE document_id = sqlc.arg(document_id) ORDER BY message_id;

-- name: InsertComment :exec
INSERT INTO documents.comments (message_id, document_id, version, range_from, range_to)
VALUES (sqlc.arg(message_id), sqlc.arg(document_id), sqlc.arg(version), sqlc.arg(range_from), sqlc.arg(range_to));

-- name: MoveComments :exec
-- Where comments stand at a later version; one that is there already stays.
UPDATE documents.comments AS c SET version = sqlc.arg(version), range_from = m.range_from, range_to = m.range_to
FROM (SELECT unnest(sqlc.arg(message_ids)::uuid[]) AS message_id,
             unnest(sqlc.arg(range_froms)::integer[]) AS range_from,
             unnest(sqlc.arg(range_tos)::integer[]) AS range_to) AS m
WHERE c.message_id = m.message_id AND c.version < sqlc.arg(version);

-- name: DeleteComments :exec
DELETE FROM documents.comments WHERE message_id = ANY(sqlc.arg(message_ids)::uuid[]);
