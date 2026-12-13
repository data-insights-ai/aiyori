-- name: InsertMentions :exec
INSERT INTO chat.mentions (message_id, channel_id, user_id)
SELECT sqlc.arg(message_id), sqlc.arg(channel_id), unnest(sqlc.arg(user_ids)::uuid[])
ON CONFLICT (message_id, user_id) DO NOTHING;

-- name: MentionsOfMessage :many
SELECT user_id FROM chat.mentions WHERE message_id = $1 ORDER BY user_id;

-- name: DeleteMentions :exec
DELETE FROM chat.mentions WHERE message_id = sqlc.arg(message_id) AND user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: DeleteBroadcast :exec
DELETE FROM chat.broadcasts WHERE message_id = $1;

-- name: InsertBroadcast :exec
INSERT INTO chat.broadcasts (message_id, channel_id, kind) VALUES ($1, $2, $3);

-- name: BroadcastOf :many
SELECT kind FROM chat.broadcasts WHERE message_id = $1;
