-- name: SaveDraft :one
-- One draft per person and place: a second save replaces the text.
INSERT INTO drafts.drafts (id, user_id, channel_id, thread_root_id, markdown, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT ON CONSTRAINT drafts_place DO UPDATE SET markdown = EXCLUDED.markdown, updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: DraftAt :one
SELECT * FROM drafts.drafts
WHERE user_id = $1 AND channel_id = $2 AND thread_root_id IS NOT DISTINCT FROM sqlc.narg(thread_root_id)::uuid;

-- name: CountDrafts :one
SELECT count(*)::integer FROM drafts.drafts WHERE user_id = $1;

-- name: DeleteDraftAt :exec
DELETE FROM drafts.drafts
WHERE user_id = $1 AND channel_id = $2 AND thread_root_id IS NOT DISTINCT FROM sqlc.narg(thread_root_id)::uuid;

-- name: DeleteDraft :one
DELETE FROM drafts.drafts WHERE user_id = $1 AND id = $2 RETURNING *;

-- name: DraftsOf :many
-- A list shows the start of each draft; the full text is read by place.
-- channels, when set, keeps a key limited to them to its own (ADR 0009).
-- The last edited first; with continues, behind the cursor's key.
SELECT id, user_id, channel_id, thread_root_id, left(markdown, sqlc.arg(text_length)::integer)::text AS markdown, updated_at
FROM drafts.drafts
WHERE user_id = sqlc.arg(user_id)
  AND (sqlc.narg(channels)::uuid[] IS NULL OR channel_id = ANY(sqlc.narg(channels)::uuid[]))
  AND (NOT sqlc.arg(continues)::boolean OR (updated_at, id) < (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY updated_at DESC, id DESC LIMIT sqlc.arg(row_limit);

-- name: DraftSummary :one
-- channels, when set, counts only a key's channels (ADR 0009).
SELECT count(*)::integer AS drafts,
       coalesce(array_agg(DISTINCT channel_id ORDER BY channel_id), '{}')::uuid[] AS channels
FROM drafts.drafts
WHERE user_id = sqlc.arg(user_id) AND (sqlc.narg(channels)::uuid[] IS NULL OR channel_id = ANY(sqlc.narg(channels)::uuid[]));

-- name: AllDraftsOf :many
-- A person's export reads them in full (bounded by MaxDrafts); deleting
-- the account deletes them (docs/adr/0016-retention-and-personal-data.md).
SELECT * FROM drafts.drafts WHERE user_id = $1 ORDER BY id;

-- name: DeleteDraftsOf :exec
DELETE FROM drafts.drafts WHERE user_id = $1;

-- name: DeleteDraftsBefore :many
-- Retention: up to row_limit drafts not saved since before, with whose
-- and where they were, so their people's tabs are told.
-- The outer check repeats the age: a draft saved while the delete waited
-- on its row is kept (the subquery's rows are not checked again).
DELETE FROM drafts.drafts o WHERE o.updated_at < sqlc.arg(before) AND o.id IN (
    SELECT d.id FROM drafts.drafts d WHERE d.updated_at < sqlc.arg(before) LIMIT sqlc.arg(row_limit))
RETURNING o.user_id, o.channel_id;
