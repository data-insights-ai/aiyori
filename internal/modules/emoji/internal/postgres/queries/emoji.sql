-- name: InsertCustomEmoji :exec
INSERT INTO emoji.custom_emoji (id, name, content_type, animated, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6);

-- name: CustomEmojiByName :one
SELECT * FROM emoji.custom_emoji WHERE name = $1;

-- name: CustomEmojiList :many
SELECT * FROM emoji.custom_emoji ORDER BY name;

-- name: CustomEmojiBy :many
SELECT * FROM emoji.custom_emoji WHERE created_by = $1 ORDER BY name;

-- name: DeleteCustomEmoji :execrows
DELETE FROM emoji.custom_emoji WHERE id = ANY(@ids::uuid[]);

-- name: LockCustomEmojiInserts :exec
-- Inserts wait for each other until commit, so the caps they count hold.
SELECT pg_advisory_xact_lock(hashtextextended('emoji.custom_emoji', 0));

-- name: CountCustomEmoji :one
SELECT count(*) AS total, count(*) FILTER (WHERE created_by = $1) AS by_creator FROM emoji.custom_emoji;
