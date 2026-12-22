-- name: Erased :one
SELECT (deleted_at IS NOT NULL)::boolean AS erased FROM identity.users WHERE id = $1;

-- name: ErasedUserIDs :many
-- The deleted accounts, so clients name their messages a removed account.
SELECT id FROM identity.users WHERE deleted_at IS NOT NULL ORDER BY id;

-- name: ErasedUserIDsAfter :many
-- A page of the deleted accounts by id after a cursor, for the modules
-- that finish an erasure a legal hold held back.
SELECT id FROM identity.users WHERE deleted_at IS NOT NULL AND id > sqlc.arg(after)::uuid
ORDER BY id LIMIT sqlc.arg(row_limit)::int;

-- name: DeletePasskeysOf :exec
DELETE FROM identity.passkeys WHERE user_id = $1;

-- name: DeleteSessionsOf :exec
DELETE FROM identity.sessions WHERE user_id = $1;

-- name: DeleteAPIKeysOf :exec
DELETE FROM identity.api_keys WHERE user_id = $1;

-- name: DeleteProfileOf :exec
DELETE FROM identity.profiles WHERE user_id = $1;

-- name: DeletePreferencesOf :exec
DELETE FROM identity.preferences WHERE user_id = $1;

-- name: DeleteInvitesTo :exec
-- The invitations to the account's address: the address is its, and
-- an accepted one names the account.
DELETE FROM identity.invites
WHERE email = (SELECT u.email FROM identity.users u WHERE u.id = sqlc.arg(user_id)::uuid) OR accepted_by = sqlc.arg(user_id)::uuid;

-- name: ReleaseOwnedAccounts :many
-- The accounts a deleted account owned, disabled: its assistants become
-- the organization's; its own service accounts stay its, so no one
-- issues them a key again to read what people sent its tool.
UPDATE identity.users
SET owner_id = CASE WHEN kind = 'assistant' THEN NULL ELSE owner_id END,
    disabled_at = coalesce(disabled_at, sqlc.arg(at)::timestamptz)
WHERE owner_id = sqlc.arg(owner_id) RETURNING id;

-- name: TombstoneUser :execrows
UPDATE identity.users
SET email = NULL, display_name = 'Removed account', disabled_at = coalesce(disabled_at, sqlc.arg(at)::timestamptz),
    deleted_at = sqlc.arg(at)::timestamptz
WHERE id = sqlc.arg(id) AND kind = 'person' AND deleted_at IS NULL;

-- name: DeleteSignOnLinksOf :exec
-- The provider's subject names the person at their provider.
DELETE FROM identity.sign_on_links WHERE user_id = $1;

-- name: DeleteEmergencyAccountOf :exec
DELETE FROM identity.emergency_accounts WHERE user_id = $1;

-- name: DeleteEndedSessions :execrows
-- A batch of the sessions revoked, expired or idle too long since before.
DELETE FROM identity.sessions WHERE id IN (
    SELECT id FROM identity.sessions
    WHERE revoked_at <= sqlc.arg(before)::timestamptz OR expires_at <= sqlc.arg(before)::timestamptz
       OR last_seen_at <= sqlc.arg(idle_before)::timestamptz
    LIMIT sqlc.arg(row_limit));

-- name: DeleteEndedAPIKeys :execrows
-- A batch of the keys, grants among them, revoked or expired since before.
DELETE FROM identity.api_keys WHERE id IN (
    SELECT id FROM identity.api_keys
    WHERE revoked_at <= sqlc.arg(before)::timestamptz OR expires_at <= sqlc.arg(before)::timestamptz
    LIMIT sqlc.arg(row_limit));

-- name: DeleteEndedInvites :execrows
-- A batch of the invitations accepted, revoked or expired since before,
-- but those a guest accepted: GuestChannels reads the last of them.
DELETE FROM identity.invites WHERE id IN (
    SELECT i.id FROM identity.invites i
    WHERE (i.revoked_at <= sqlc.arg(before)::timestamptz OR i.accepted_at <= sqlc.arg(before)::timestamptz
           OR i.expires_at <= sqlc.arg(before)::timestamptz)
      AND NOT EXISTS (SELECT 1 FROM identity.guests g WHERE i.role = 'guest' AND g.user_id = i.accepted_by)
    LIMIT sqlc.arg(row_limit));
