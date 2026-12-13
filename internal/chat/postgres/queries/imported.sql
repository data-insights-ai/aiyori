-- name: NewestImportedBefore :one
-- The newest imported message of a channel's list before the cursor id.
SELECT id FROM chat.messages
WHERE channel_id = $1 AND id < $2 AND imported AND (thread_root_id IS NULL OR also_in_channel)
ORDER BY id DESC LIMIT 1;

-- name: FirstNotImportedAfter :one
-- The oldest message of a channel's list after the cursor id that no
-- import brought, deleted ones aside.
SELECT id FROM chat.messages
WHERE channel_id = $1 AND id > $2 AND NOT imported AND deleted_at IS NULL AND (thread_root_id IS NULL OR also_in_channel)
ORDER BY id LIMIT 1;
