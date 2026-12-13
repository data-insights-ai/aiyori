-- name: InsertAcknowledgement :execrows
-- Acknowledging twice changes nothing.
INSERT INTO chat.acknowledgements (message_id, user_id, created_at) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: DeleteAcknowledgement :execrows
DELETE FROM chat.acknowledgements WHERE message_id = $1 AND user_id = $2;

-- name: AcknowledgementsOf :many
-- Who acknowledged those of the ids, the first first.
SELECT * FROM chat.acknowledgements WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY created_at, user_id;

-- name: AcknowledgementsOfUser :many
-- A person's acknowledgements with their channels, for their export.
SELECT a.message_id, m.channel_id, a.created_at
FROM chat.acknowledgements a JOIN chat.messages m ON m.id = a.message_id
WHERE a.user_id = $1 AND m.deleted_at IS NULL ORDER BY a.created_at, a.message_id;

-- name: DeleteAcknowledgementsOfMessage :exec
DELETE FROM chat.acknowledgements WHERE message_id = $1;
