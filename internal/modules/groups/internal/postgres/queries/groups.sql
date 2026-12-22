-- name: InsertGroup :exec
INSERT INTO groups.groups (id, handle, display_name, created_by, created_at, updated_at, managed_by, external_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GroupForUpdate :one
SELECT * FROM groups.groups WHERE id = $1 FOR UPDATE;

-- name: ListGroups :many
SELECT * FROM groups.groups ORDER BY handle;

-- name: UpdateGroup :exec
UPDATE groups.groups SET handle = $2, display_name = $3, external_id = $4, updated_at = $5 WHERE id = $1;

-- name: DeleteGroup :execrows
DELETE FROM groups.groups WHERE id = $1;

-- name: InsertGroupMember :execrows
INSERT INTO groups.members (group_id, user_id, added_at) VALUES ($1, $2, $3)
ON CONFLICT (group_id, user_id) DO NOTHING;

-- name: DeleteGroupMember :execrows
DELETE FROM groups.members WHERE group_id = $1 AND user_id = $2;

-- name: GroupMembers :many
-- Every account in the groups, in the order they were added; the service
-- leaves out who is disabled or no person, so one disabled comes back when
-- enabled.
SELECT group_id, user_id FROM groups.members
WHERE group_id = ANY(@group_ids::uuid[])
ORDER BY group_id, added_at, user_id;

-- name: GroupsByIDs :many
SELECT * FROM groups.groups WHERE id = ANY(@ids::uuid[]) ORDER BY handle;

-- name: GroupByID :one
SELECT * FROM groups.groups WHERE id = $1;

-- name: CountGroupMembers :one
SELECT count(*) FROM groups.members WHERE group_id = $1;

-- name: DeleteMembershipsOf :exec
DELETE FROM groups.members WHERE user_id = $1;

-- name: DeleteGroupsCreatedBy :exec
-- A demo visitor's groups, with their members (ON DELETE CASCADE).
DELETE FROM groups.groups WHERE created_by = $1;

-- name: ManagedGroupsPage :many
-- A provider's groups as SCIM lists them: by creation, filtered by name
-- or its id for them, a page at a time.
SELECT * FROM groups.groups
WHERE managed_by = @provider_id
  AND (sqlc.narg(display_name)::text IS NULL OR display_name = sqlc.narg(display_name)::text)
  AND (sqlc.narg(external_id)::text IS NULL OR external_id = sqlc.narg(external_id)::text)
ORDER BY created_at, id
OFFSET @skip LIMIT @take;

-- name: CountManagedGroups :one
-- How many of a provider's groups match, apart from the page: a count
-- over the page's rows has none to count on an empty page.
SELECT count(*) FROM groups.groups
WHERE managed_by = @provider_id
  AND (sqlc.narg(display_name)::text IS NULL OR display_name = sqlc.narg(display_name)::text)
  AND (sqlc.narg(external_id)::text IS NULL OR external_id = sqlc.narg(external_id)::text);

-- name: GroupForShare :one
-- Held while chat follows a member's change, so a later change of the
-- group waits for it.
SELECT * FROM groups.groups WHERE id = $1 FOR SHARE;

-- name: GroupMemberSince :one
SELECT added_at FROM groups.members WHERE group_id = $1 AND user_id = $2;

-- name: SetGroupClaim :execrows
UPDATE groups.groups SET claim_provider = $2, claim = $3, updated_at = $4 WHERE id = $1;

-- name: ClaimGroupsForUpdate :many
-- A provider's claim-managed groups, locked in id order for a sign-in's
-- claim.
SELECT * FROM groups.groups WHERE claim_provider = $1 ORDER BY id FOR UPDATE;

-- name: ManagedGroupsOfForUpdate :many
-- A provider's groups an account is in, locked in id order for its removal.
SELECT g.* FROM groups.groups g
WHERE g.managed_by = @provider_id AND EXISTS (SELECT FROM groups.members m WHERE m.group_id = g.id AND m.user_id = @user_id)
ORDER BY g.id FOR UPDATE OF g;
