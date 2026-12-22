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

-- name: DropMemberGroup :execrows
DELETE FROM chat.member_groups WHERE channel_id = $1 AND user_id = $2 AND group_id = $3;

-- name: MemberGroups :many
SELECT group_id FROM chat.member_groups WHERE channel_id = $1 AND user_id = $2 ORDER BY group_id;

-- name: MemberGroupsOfChannel :many
SELECT user_id, group_id FROM chat.member_groups WHERE channel_id = $1 ORDER BY user_id, group_id;

-- name: MembersThroughGroup :many
-- The members of a channel who came through the group.
SELECT user_id FROM chat.member_groups WHERE channel_id = $1 AND group_id = $2 ORDER BY user_id;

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
