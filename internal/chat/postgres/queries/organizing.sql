-- name: UpsertStatus :exec
INSERT INTO chat.statuses (user_id, emoji, text, expires_at, updated_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id) DO UPDATE
SET emoji = EXCLUDED.emoji, text = EXCLUDED.text, expires_at = EXCLUDED.expires_at, updated_at = EXCLUDED.updated_at;

-- name: SetStatusIfNone :execrows
-- A status for a person who has none that has not ended at now.
INSERT INTO chat.statuses (user_id, emoji, text, expires_at, updated_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id) DO UPDATE
SET emoji = EXCLUDED.emoji, text = EXCLUDED.text, expires_at = EXCLUDED.expires_at, updated_at = EXCLUDED.updated_at
WHERE chat.statuses.expires_at IS NOT NULL AND chat.statuses.expires_at <= EXCLUDED.updated_at;

-- name: DeleteStatus :exec
DELETE FROM chat.statuses WHERE user_id = $1;

-- name: StatusesOf :many
-- The statuses of the named people that have not ended at now.
SELECT * FROM chat.statuses
WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND (expires_at IS NULL OR expires_at > sqlc.arg(now)::timestamptz)
ORDER BY user_id;

-- name: InsertPin :execrows
INSERT INTO chat.pins (message_id, channel_id, pinned_by, pinned_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (message_id) DO NOTHING;

-- name: DeletePin :execrows
DELETE FROM chat.pins WHERE message_id = $1;

-- name: CountPins :one
SELECT count(*)::integer FROM chat.pins WHERE channel_id = $1;

-- name: PinsOfChannel :many
-- Last pinned first, without deleted messages.
SELECT sqlc.embed(m), p.pinned_by, p.pinned_at
FROM chat.pins p JOIN chat.messages m ON m.id = p.message_id
WHERE p.channel_id = $1 AND m.deleted_at IS NULL
ORDER BY p.pinned_at DESC, p.message_id DESC LIMIT $2;

-- name: InsertSaved :execrows
INSERT INTO chat.saved_messages (id, user_id, message_id, saved_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, message_id) DO NOTHING;

-- name: DeleteSaved :execrows
DELETE FROM chat.saved_messages WHERE user_id = $1 AND message_id = $2;

-- name: SavedOfUser :many
-- Newest save first, older than the cursor id, without deleted messages.
SELECT s.id AS saved_id, s.saved_at, sqlc.embed(m)
FROM chat.saved_messages s JOIN chat.messages m ON m.id = s.message_id
WHERE s.user_id = $1 AND s.id < $2 AND m.deleted_at IS NULL
ORDER BY s.id DESC LIMIT $3;

-- name: SavedAmong :many
-- Which of the messages the user saved.
SELECT message_id FROM chat.saved_messages
WHERE user_id = sqlc.arg(user_id) AND message_id = ANY(sqlc.arg(message_ids)::uuid[]);

-- name: CoMembers :many
-- Everyone who shares a conversation with the user, the user included.
SELECT DISTINCT o.user_id FROM chat.members o
WHERE o.channel_id IN (SELECT mine.channel_id FROM chat.members mine WHERE mine.user_id = $1);

-- name: SharingWith :many
-- Those of the named people who share a conversation with the user, among
-- the conversations within when limited (a key limited to channels; no
-- channels, or NULL, share nothing): a
-- look per named person into the conversations they are in, not a read of
-- everyone the user shares one with.
SELECT DISTINCT o.user_id FROM chat.members o
WHERE o.user_id = ANY(sqlc.arg(user_ids)::uuid[])
  AND (NOT sqlc.arg(limited)::boolean OR o.channel_id = ANY(sqlc.arg(within)::uuid[]))
  AND EXISTS (SELECT 1 FROM chat.members mine WHERE mine.channel_id = o.channel_id AND mine.user_id = sqlc.arg(user_id));
