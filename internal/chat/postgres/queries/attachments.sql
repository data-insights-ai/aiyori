-- name: InsertAttachment :exec
INSERT INTO chat.attachments (id, channel_id, uploader_id, name, content_type, size, state, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: AttachmentByID :one
SELECT * FROM chat.attachments WHERE id = $1;

-- name: AttachmentForUpdate :one
SELECT * FROM chat.attachments WHERE id = $1 FOR UPDATE;

-- name: MarkAttachmentReady :execrows
-- The stored size, the state the upload goes on with and the scanner's
-- word on it (null without a scanner); a pending scan is due at once.
UPDATE chat.attachments SET size = sqlc.arg(size), state = sqlc.arg(state), scan = sqlc.narg(scan)::text,
    scan_due_at = CASE WHEN sqlc.narg(scan)::text = 'pending' THEN sqlc.arg(at)::timestamptz END
WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: SetAttachmentThumbnail :execrows
-- The size of the image's thumbnail, once it is stored.
UPDATE chat.attachments SET thumb_width = sqlc.arg(width)::integer, thumb_height = sqlc.arg(height)::integer
WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: AttachToMessage :execrows
UPDATE chat.attachments SET message_id = $2 WHERE id = $1 AND message_id IS NULL AND deleted_at IS NULL;

-- name: AttachmentsOfMessages :many
-- The files of those of the messages that belong to the channel, oldest upload first.
SELECT * FROM chat.attachments
WHERE channel_id = sqlc.arg(channel_id) AND message_id = ANY(sqlc.arg(ids)::uuid[]) AND deleted_at IS NULL
ORDER BY message_id, id;

-- name: MarkAttachmentDeleted :exec
UPDATE chat.attachments SET deleted_at = $2 WHERE id = $1 AND deleted_at IS NULL;

-- name: MarkMessageAttachmentsDeleted :exec
UPDATE chat.attachments SET deleted_at = $2 WHERE message_id = $1 AND deleted_at IS NULL;

-- name: MarkStaleUploadsDeleted :exec
-- Uploads never attached, by their upload or the time a scheduled message
-- keeps them until; the row lock of an attach in flight makes it wait.
UPDATE chat.attachments SET deleted_at = sqlc.arg(at)
WHERE message_id IS NULL AND deleted_at IS NULL AND created_at < sqlc.arg(before)
    AND (kept_until IS NULL OR kept_until < sqlc.arg(before));

-- name: KeepUpload :execrows
-- Keeps a free upload until at least kept_until; GREATEST skips a NULL.
UPDATE chat.attachments SET kept_until = GREATEST(kept_until, sqlc.arg(kept_until))
WHERE id = sqlc.arg(id) AND message_id IS NULL AND deleted_at IS NULL;

-- name: ReleaseUpload :exec
-- Gives a free upload of the uploader back to the purge's own time.
UPDATE chat.attachments SET kept_until = NULL
WHERE id = sqlc.arg(id) AND uploader_id = sqlc.arg(uploader_id) AND message_id IS NULL AND deleted_at IS NULL;

-- name: DeletedAttachments :many
-- What the purge removes: deleted files, but those a legal hold keeps
-- with their deleted message (chat.held_messages).
SELECT * FROM chat.attachments a WHERE a.deleted_at IS NOT NULL
    AND NOT EXISTS (SELECT FROM chat.held_messages h WHERE h.message_id = a.message_id)
ORDER BY a.deleted_at LIMIT $1;

-- name: DeleteAttachment :exec
DELETE FROM chat.attachments WHERE id = $1 AND deleted_at IS NOT NULL;

-- name: RequeueDeletedAttachment :exec
-- The purge queue is ordered by deleted_at; a file that failed goes last.
UPDATE chat.attachments SET deleted_at = $2 WHERE id = $1 AND deleted_at IS NOT NULL;

-- name: FilesOfChannelNewest :many
-- A channel's files newest first, by id (a UUIDv7); the filters and the
-- cursor as in FilesOfChannelByName.
SELECT a.* FROM chat.attachments a JOIN chat.messages m ON m.id = a.message_id
WHERE a.channel_id = sqlc.arg(channel_id) AND a.message_id IS NOT NULL AND a.deleted_at IS NULL
    AND m.deleted_at IS NULL
    AND (sqlc.narg(kind)::text IS NULL OR sqlc.narg(kind)::text = CASE
        WHEN a.content_type LIKE 'image/%' THEN 'image'
        WHEN a.content_type LIKE 'video/%' THEN 'video'
        WHEN a.content_type LIKE 'audio/%' THEN 'audio'
        WHEN a.content_type = 'application/pdf' OR a.content_type LIKE 'text/%' THEN 'document'
        ELSE 'other' END)
    AND (sqlc.arg(pattern)::text = '' OR a.name ILIKE sqlc.arg(pattern))
    AND (NOT sqlc.arg(bounded)::boolean
        OR m.id = ANY(sqlc.arg(read_ids)::uuid[])
        OR m.id <= sqlc.narg(read_up_to)::uuid
        OR EXISTS (SELECT 1 FROM unnest(sqlc.arg(thread_roots)::uuid[]) WITH ORDINALITY AS r(root, n)
            JOIN unnest(sqlc.arg(thread_up_tos)::uuid[]) WITH ORDINALITY AS u(up_to, n) USING (n)
            WHERE (m.id = r.root OR m.thread_root_id = r.root) AND m.id <= u.up_to))
    AND (NOT sqlc.arg(continues)::boolean OR a.id < sqlc.arg(after_id)::uuid)
ORDER BY a.id DESC
LIMIT sqlc.arg(row_limit);

-- name: FilesOfChannelByName :many
-- A channel's files by name, bytewise, then id: the attached files of
-- messages that are not deleted, of one kind when kind is set (the API's
-- ChannelFileKind, by the type detected from the content), whose name is
-- like pattern when it is not empty; with bounded, only of messages an
-- invocation's grant reads (chat.ReadBounds: read_ids, up to read_up_to,
-- the threads up to theirs), so a page holds only what an agent that is
-- no member reads; with continues, behind the cursor's key. Each order has a query and an index of its own
-- (attachments_channel, attachments_channel_name, attachments_channel_size).
SELECT a.* FROM chat.attachments a JOIN chat.messages m ON m.id = a.message_id
WHERE a.channel_id = sqlc.arg(channel_id) AND a.message_id IS NOT NULL AND a.deleted_at IS NULL
    AND m.deleted_at IS NULL
    AND (sqlc.narg(kind)::text IS NULL OR sqlc.narg(kind)::text = CASE
        WHEN a.content_type LIKE 'image/%' THEN 'image'
        WHEN a.content_type LIKE 'video/%' THEN 'video'
        WHEN a.content_type LIKE 'audio/%' THEN 'audio'
        WHEN a.content_type = 'application/pdf' OR a.content_type LIKE 'text/%' THEN 'document'
        ELSE 'other' END)
    AND (sqlc.arg(pattern)::text = '' OR a.name ILIKE sqlc.arg(pattern))
    AND (NOT sqlc.arg(bounded)::boolean
        OR m.id = ANY(sqlc.arg(read_ids)::uuid[])
        OR m.id <= sqlc.narg(read_up_to)::uuid
        OR EXISTS (SELECT 1 FROM unnest(sqlc.arg(thread_roots)::uuid[]) WITH ORDINALITY AS r(root, n)
            JOIN unnest(sqlc.arg(thread_up_tos)::uuid[]) WITH ORDINALITY AS u(up_to, n) USING (n)
            WHERE (m.id = r.root OR m.thread_root_id = r.root) AND m.id <= u.up_to))
    AND (NOT sqlc.arg(continues)::boolean
        OR (a.name COLLATE "C", a.id) > (sqlc.arg(after_name)::text COLLATE "C", sqlc.arg(after_id)::uuid))
ORDER BY a.name COLLATE "C", a.id
LIMIT sqlc.arg(row_limit);

-- name: FilesOfChannelBySize :many
-- A channel's files largest first, then newest; the filters and the
-- cursor as in FilesOfChannelByName.
SELECT a.* FROM chat.attachments a JOIN chat.messages m ON m.id = a.message_id
WHERE a.channel_id = sqlc.arg(channel_id) AND a.message_id IS NOT NULL AND a.deleted_at IS NULL
    AND m.deleted_at IS NULL
    AND (sqlc.narg(kind)::text IS NULL OR sqlc.narg(kind)::text = CASE
        WHEN a.content_type LIKE 'image/%' THEN 'image'
        WHEN a.content_type LIKE 'video/%' THEN 'video'
        WHEN a.content_type LIKE 'audio/%' THEN 'audio'
        WHEN a.content_type = 'application/pdf' OR a.content_type LIKE 'text/%' THEN 'document'
        ELSE 'other' END)
    AND (sqlc.arg(pattern)::text = '' OR a.name ILIKE sqlc.arg(pattern))
    AND (NOT sqlc.arg(bounded)::boolean
        OR m.id = ANY(sqlc.arg(read_ids)::uuid[])
        OR m.id <= sqlc.narg(read_up_to)::uuid
        OR EXISTS (SELECT 1 FROM unnest(sqlc.arg(thread_roots)::uuid[]) WITH ORDINALITY AS r(root, n)
            JOIN unnest(sqlc.arg(thread_up_tos)::uuid[]) WITH ORDINALITY AS u(up_to, n) USING (n)
            WHERE (m.id = r.root OR m.thread_root_id = r.root) AND m.id <= u.up_to))
    AND (NOT sqlc.arg(continues)::boolean
        OR (a.size, a.id) < (sqlc.arg(after_size)::bigint, sqlc.arg(after_id)::uuid))
ORDER BY a.size DESC, a.id DESC
LIMIT sqlc.arg(row_limit);

-- name: UploadedBytesOf :one
-- What the files an account uploaded take, not deleted ones, for its
-- storage quota (files.WithQuota); by the index attachments_uploader.
SELECT coalesce(sum(size), 0)::bigint FROM chat.attachments WHERE uploader_id = $1 AND deleted_at IS NULL;

-- name: ClaimAttachmentScan :one
-- The file waiting longest for the malware scanner that is due, leased
-- until until for one try; another api skips it while it is locked.
UPDATE chat.attachments SET scan_due_at = sqlc.arg(until), scan_attempts = scan_attempts + 1
WHERE id = (
    SELECT q.id FROM chat.attachments q
    WHERE q.scan = 'pending' AND q.deleted_at IS NULL AND q.scan_due_at <= sqlc.arg(now)
    ORDER BY q.scan_due_at LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: FinishAttachmentScan :one
-- A scan's outcome, while its lease holds: the file's state, the
-- scanner's word, the threat it named, and when it is due again while it
-- stays pending.
UPDATE chat.attachments SET state = sqlc.arg(state), scan = sqlc.arg(scan), threat = sqlc.narg(threat),
    scan_due_at = sqlc.narg(next)
WHERE id = sqlc.arg(id) AND scan = 'pending' AND scan_due_at = sqlc.arg(lease) AND deleted_at IS NULL
RETURNING *;

-- name: AttachmentScanBacklog :one
-- How many files wait for the scanner, and the upload time of the oldest;
-- now when none waits.
SELECT count(*) AS waiting, coalesce(min(created_at), sqlc.arg(now)::timestamptz)::timestamptz AS oldest
FROM chat.attachments WHERE scan = 'pending' AND deleted_at IS NULL;

-- name: ClaimAttachmentBackfill :one
-- The newest file stored without a scan (before scanning was on, while it
-- was off or released unchecked, by an import or an earlier release) that
-- is due, leased until until for one try. It stays ready meanwhile.
UPDATE chat.attachments SET scan_due_at = sqlc.arg(until), scan_attempts = scan_attempts + 1
WHERE id = (
    SELECT q.id FROM chat.attachments q
    WHERE q.state = 'ready' AND (q.scan IS NULL OR q.scan = 'unavailable') AND q.deleted_at IS NULL
      AND (q.scan_due_at IS NULL OR q.scan_due_at <= sqlc.arg(now))
    ORDER BY q.created_at DESC, q.id LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: FinishAttachmentBackfill :one
-- A stored file's check, while its lease holds: its state, the scanner's
-- word (unchanged when null: tried again at next) and the threat it named.
UPDATE chat.attachments SET state = sqlc.arg(state), scan = coalesce(sqlc.narg(scan), scan), threat = sqlc.narg(threat),
    scan_due_at = sqlc.narg(next)
WHERE id = sqlc.arg(id) AND state = 'ready' AND (scan IS NULL OR scan = 'unavailable') AND scan_due_at = sqlc.arg(lease)
  AND deleted_at IS NULL
RETURNING *;

-- name: AttachmentBackfillWaiting :one
-- How many stored files wait for their first check.
SELECT count(*) FROM chat.attachments
WHERE state = 'ready' AND (scan IS NULL OR scan = 'unavailable') AND deleted_at IS NULL;
