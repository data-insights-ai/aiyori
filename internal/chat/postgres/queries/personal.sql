-- What chat keeps of a person besides their messages and reactions, for
-- their export (docs/adr/0016-retention-and-personal-data.md).

-- name: MembershipsOfUser :many
SELECT channel_id, role, joined_at FROM chat.members WHERE user_id = $1 ORDER BY joined_at, channel_id;

-- name: StatusOfUser :many
SELECT * FROM chat.statuses WHERE user_id = $1;

-- name: SavesOfUser :many
SELECT s.message_id, m.channel_id, s.saved_at
FROM chat.saved_messages s JOIN chat.messages m ON m.id = s.message_id
WHERE s.user_id = $1 ORDER BY s.id;

-- name: PinsByUser :many
SELECT message_id, channel_id, pinned_at FROM chat.pins WHERE pinned_by = $1 ORDER BY pinned_at, message_id;

-- name: FilesOfUploader :many
SELECT * FROM chat.attachments WHERE uploader_id = $1 AND deleted_at IS NULL ORDER BY id;
