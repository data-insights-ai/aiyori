-- name: SharedChannels :many
-- The channels, neither direct nor archived, that both accounts are members
-- of; reach, when set, limits the list to those channels (a key limited to
-- channels).
SELECT c.* FROM chat.channels c
JOIN chat.members a ON a.channel_id = c.id AND a.user_id = sqlc.arg(user_id)
JOIN chat.members b ON b.channel_id = c.id AND b.user_id = sqlc.arg(other_id)
WHERE c.kind <> 'direct' AND c.archived_at IS NULL AND c.id > sqlc.arg(after)
    AND (sqlc.narg(reach)::uuid[] IS NULL OR c.id = ANY(sqlc.narg(reach)::uuid[]))
ORDER BY c.id
LIMIT sqlc.arg(row_limit);
