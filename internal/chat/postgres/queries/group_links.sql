-- name: LinkGroup :one
-- Links a group to a channel, or changes whether the link is a default
-- one and who holds it under which right; reports whether the link is
-- new.
INSERT INTO chat.channel_groups (channel_id, group_id, is_default, linked_by, linked_as, linked_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (channel_id, group_id) DO UPDATE
SET is_default = EXCLUDED.is_default, linked_by = EXCLUDED.linked_by, linked_as = EXCLUDED.linked_as
RETURNING (xmax = 0)::boolean AS created;

-- name: UnlinkGroup :execrows
DELETE FROM chat.channel_groups WHERE channel_id = $1 AND group_id = $2;

-- name: GroupLink :one
SELECT * FROM chat.channel_groups WHERE channel_id = $1 AND group_id = $2;

-- name: GroupLinksOfChannel :many
SELECT * FROM chat.channel_groups WHERE channel_id = $1 ORDER BY linked_at, group_id;

-- name: GroupLinksOfGroup :many
SELECT * FROM chat.channel_groups WHERE group_id = $1 ORDER BY channel_id;

-- name: AddMemberGroup :exec
INSERT INTO chat.member_groups (channel_id, user_id, group_id) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: LeaveGroup :many
-- Forgets that people (NULL for everyone) came to the channel through the
-- group, and says of each whether they leave it: they came through no
-- other group and do not own the channel.
WITH dropped AS (
    DELETE FROM chat.member_groups d
    WHERE d.channel_id = sqlc.arg(channel_id) AND d.group_id = sqlc.arg(group_id)
        AND (sqlc.narg(people)::uuid[] IS NULL OR d.user_id = ANY(sqlc.narg(people)::uuid[]))
    RETURNING d.user_id
)
SELECT m.user_id, (m.role <> 'owner' AND NOT EXISTS (
    SELECT 1 FROM chat.member_groups o
    WHERE o.channel_id = m.channel_id AND o.user_id = m.user_id AND o.group_id <> sqlc.arg(group_id)
))::boolean AS leaves
FROM dropped JOIN chat.members m ON m.channel_id = sqlc.arg(channel_id) AND m.user_id = dropped.user_id
ORDER BY m.user_id;

-- name: Unfollowed :many
-- The channels with members who came through a group not linked there.
SELECT DISTINCT m.channel_id, m.group_id FROM chat.member_groups m
WHERE NOT EXISTS (SELECT 1 FROM chat.channel_groups l WHERE l.channel_id = m.channel_id AND l.group_id = m.group_id)
ORDER BY m.channel_id, m.group_id;

-- name: MemberGroups :many
SELECT group_id FROM chat.member_groups WHERE channel_id = $1 AND user_id = $2 ORDER BY group_id;

-- name: MemberGroupsOfChannel :many
SELECT user_id, group_id FROM chat.member_groups WHERE channel_id = $1 ORDER BY user_id, group_id;

-- name: ChannelsThroughGroup :many
-- The channels a person came to through the group, linked still or not.
SELECT channel_id FROM chat.member_groups WHERE group_id = $1 AND user_id = $2 ORDER BY channel_id;

-- name: ForgetHandRemovals :exec
DELETE FROM chat.hand_removals WHERE channel_id = $1 AND user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: MarkRemovedByHand :exec
INSERT INTO chat.hand_removals (channel_id, user_id, removed_at) VALUES ($1, $2, $3)
ON CONFLICT (channel_id, user_id) DO UPDATE SET removed_at = excluded.removed_at;

-- name: ForgetHandRemoval :exec
DELETE FROM chat.hand_removals WHERE channel_id = $1 AND user_id = $2;

-- name: ForgetMemberGroups :execrows
DELETE FROM chat.member_groups WHERE channel_id = $1 AND user_id = $2;

-- name: RemovedByHand :one
SELECT removed_at FROM chat.hand_removals WHERE channel_id = $1 AND user_id = $2;

-- name: DeleteHandRemovalsOf :exec
DELETE FROM chat.hand_removals WHERE user_id = $1;

-- name: DeleteMemberGroupsOf :exec
DELETE FROM chat.member_groups WHERE user_id = $1;

-- name: HandRemovalsOf :many
SELECT channel_id, removed_at FROM chat.hand_removals WHERE user_id = $1 ORDER BY removed_at, channel_id;

-- name: MemberGroupsOfUser :many
SELECT channel_id, group_id FROM chat.member_groups WHERE user_id = $1 ORDER BY channel_id, group_id;

-- name: LinkedGroupIDs :many
SELECT group_id FROM chat.channel_groups WHERE channel_id = $1 ORDER BY group_id;

-- name: GroupLinksByLinker :many
SELECT * FROM chat.channel_groups WHERE linked_by = $1 ORDER BY channel_id, group_id;

-- name: HoldLinksAsManager :exec
-- A channel's owner made it private: the owners' links they keep are
-- theirs as the groups' manager now.
UPDATE chat.channel_groups SET linked_as = 'manager', linked_by = $2
WHERE channel_id = $1 AND linked_as = 'owner';
