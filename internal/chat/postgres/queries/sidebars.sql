-- name: Sidebar :one
SELECT * FROM chat.sidebars WHERE user_id = $1;

-- name: InsertSidebar :execrows
-- The first sidebar of a person; none when another write stored one first.
INSERT INTO chat.sidebars (user_id, sections, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO NOTHING;

-- name: UpdateSidebar :execrows
-- Replaces the sidebar only if it is still the version the change was made on.
UPDATE chat.sidebars SET sections = $2, updated_at = $3
WHERE user_id = $1 AND updated_at = sqlc.arg(was)::timestamptz;

-- name: MemberChannelsAmong :many
-- The channels of ids the person is a member of.
SELECT channel_id FROM chat.members WHERE user_id = $1 AND channel_id = ANY(sqlc.arg(ids)::uuid[]);
