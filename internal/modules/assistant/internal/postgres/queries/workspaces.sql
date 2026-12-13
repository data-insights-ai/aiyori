-- name: OpenWorkspace :one
-- The conversation's workspace, made on first use; using it moves
-- used_at, from which it expires.
INSERT INTO assistant.workspaces (id, channel_id, thread_root_id, created_at, used_at)
VALUES (@id, @channel_id, sqlc.narg(thread_root_id)::uuid, sqlc.arg(at)::timestamptz, sqlc.arg(at)::timestamptz)
ON CONFLICT (channel_id, thread_root_id) DO UPDATE SET used_at = excluded.used_at
RETURNING id;

-- name: LockWorkspace :one
-- Writes to one workspace one at a time, so its bounds hold; its channel
-- decides whether a legal hold keeps what a write replaces.
SELECT channel_id FROM assistant.workspaces WHERE id = $1 FOR UPDATE;

-- name: WorkspaceFiles :many
SELECT path, blob, size, written_by, updated_at FROM assistant.workspace_files WHERE workspace_id = $1 ORDER BY path;

-- name: WorkspaceFile :one
SELECT path, blob, size, written_by, updated_at FROM assistant.workspace_files WHERE workspace_id = $1 AND path = $2;

-- name: PutWorkspaceFile :exec
INSERT INTO assistant.workspace_files (workspace_id, path, blob, size, written_by, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (workspace_id, path) DO UPDATE
SET blob = excluded.blob, size = excluded.size, written_by = excluded.written_by, updated_at = excluded.updated_at;

-- name: DeleteWorkspaceFile :exec
DELETE FROM assistant.workspace_files WHERE workspace_id = $1 AND path = $2;

-- name: ExpiredWorkspaces :many
-- Workspaces unused since before, a batch at a time, but those a legal
-- hold keeps (as DeleteExpiredWorkspace).
SELECT w.id FROM assistant.workspaces w WHERE w.used_at < sqlc.arg(before)::timestamptz
    AND NOT (w.channel_id = ANY(sqlc.arg(held_channels)::uuid[]))
    AND NOT EXISTS (SELECT 1 FROM assistant.workspace_files f WHERE f.workspace_id = w.id AND f.written_by = ANY(sqlc.arg(custodians)::uuid[]))
    AND NOT EXISTS (SELECT 1 FROM assistant.held_workspace_files h WHERE h.workspace_id = w.id)
ORDER BY w.used_at LIMIT 100;

-- name: DeleteExpiredWorkspace :execrows
-- Deletes the workspace, its files with it (ON DELETE CASCADE), only
-- while it is still unused since before: a conversation that came back
-- since keeps it, and so does a legal hold on its channel or on a person
-- one of its files was written for. Its bytes go after the commit.
DELETE FROM assistant.workspaces w WHERE w.id = sqlc.arg(id)::uuid AND w.used_at < sqlc.arg(before)::timestamptz
    AND NOT (w.channel_id = ANY(sqlc.arg(held_channels)::uuid[]))
    AND NOT EXISTS (SELECT 1 FROM assistant.workspace_files f WHERE f.workspace_id = w.id AND f.written_by = ANY(sqlc.arg(custodians)::uuid[]))
    AND NOT EXISTS (SELECT 1 FROM assistant.held_workspace_files h WHERE h.workspace_id = w.id);

-- name: FilesWrittenBy :many
-- The files whose last write was for a person's run, for their export,
-- with the old versions of such files a legal hold keeps.
SELECT w.channel_id, w.thread_root_id, f.path, f.blob, f.size, f.updated_at
FROM assistant.workspace_files f JOIN assistant.workspaces w ON w.id = f.workspace_id
WHERE f.written_by = sqlc.arg(written_by)::uuid
UNION ALL
SELECT w.channel_id, w.thread_root_id, h.path, h.blob, h.size, h.updated_at
FROM assistant.held_workspace_files h JOIN assistant.workspaces w ON w.id = h.workspace_id
WHERE h.written_by = sqlc.arg(written_by)::uuid
ORDER BY updated_at, path;

-- name: DeleteFilesWrittenBy :many
-- A person's erasure: their files go, but those a legal hold keeps (on
-- the person or the channel); the caller deletes the bytes.
DELETE FROM assistant.workspace_files f USING assistant.workspaces w
WHERE f.workspace_id = w.id AND f.written_by = sqlc.arg(written_by)::uuid
    AND NOT (f.written_by = ANY(sqlc.arg(custodians)::uuid[]))
    AND NOT (w.channel_id = ANY(sqlc.arg(held_channels)::uuid[]))
RETURNING f.blob;

-- name: ExpireWorkspaceFiles :many
-- As chat expires messages: one channel's files written before, or
-- every channel's (channel zero), but those a legal hold keeps (on the
-- channel or the person they were written for); the caller deletes the
-- bytes.
DELETE FROM assistant.workspace_files f USING assistant.workspaces w
WHERE f.workspace_id = w.id AND f.updated_at < sqlc.arg(before)::timestamptz
    AND (w.channel_id = sqlc.arg(channel_id)::uuid OR sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000')
    AND NOT (w.channel_id = ANY(sqlc.arg(held_channels)::uuid[]))
    AND NOT (f.written_by = ANY(sqlc.arg(custodians)::uuid[]))
RETURNING f.blob;

-- name: NamedWorkspaceBlobs :many
-- Which of blobs a workspace file, or a version a hold keeps, names;
-- the others are left over.
SELECT blob FROM assistant.workspace_files WHERE blob = ANY(sqlc.arg(blobs)::text[])
UNION ALL
SELECT blob FROM assistant.held_workspace_files WHERE blob = ANY(sqlc.arg(blobs)::text[]);

-- name: KeepWorkspaceFile :exec
-- An old version a legal hold keeps, which a write or removal replaced.
INSERT INTO assistant.held_workspace_files (id, workspace_id, path, blob, size, written_by, updated_at, replaced_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ReleaseHeldWorkspaceFiles :execrows
-- Old versions no hold keeps any more, which a replace would have
-- deleted at once; their bytes go with the next purge.
DELETE FROM assistant.held_workspace_files h USING assistant.workspaces w
WHERE h.workspace_id = w.id
    AND NOT (w.channel_id = ANY(sqlc.arg(held_channels)::uuid[]))
    AND NOT (h.written_by = ANY(sqlc.arg(custodians)::uuid[]));
