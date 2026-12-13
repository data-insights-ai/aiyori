-- name: InsertReaction :execrows
-- Reacting twice with the same emoji changes nothing.
INSERT INTO chat.reactions (message_id, emoji, user_id, created_at) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: DeleteReaction :execrows
DELETE FROM chat.reactions WHERE message_id = $1 AND emoji = $2 AND user_id = $3;

-- name: DeleteReactionsOfMessage :exec
DELETE FROM chat.reactions WHERE message_id = $1;

-- name: ReactionsOf :many
-- The reactions to those of the ids, oldest first.
SELECT * FROM chat.reactions WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY created_at, user_id;

-- name: ReactionEmoji :many
-- The different emoji on one message.
SELECT DISTINCT emoji FROM chat.reactions WHERE message_id = $1;
