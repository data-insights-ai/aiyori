-- name: InsertNote :exec
INSERT INTO memory.notes (id, user_id, assistant_id, text, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6);

-- name: Note :one
SELECT * FROM memory.notes WHERE user_id = $1 AND id = $2;

-- name: UpdateNote :execrows
UPDATE memory.notes SET text = $3, updated_at = $4 WHERE user_id = $1 AND id = $2;

-- name: DeleteNote :exec
DELETE FROM memory.notes WHERE user_id = $1 AND id = $2;

-- name: NotesOf :many
SELECT * FROM memory.notes WHERE user_id = $1 AND assistant_id = $2 ORDER BY id;

-- name: AllNotesOf :many
SELECT * FROM memory.notes WHERE user_id = $1 ORDER BY id;

-- name: EraseNotes :exec
DELETE FROM memory.notes WHERE user_id = $1;
