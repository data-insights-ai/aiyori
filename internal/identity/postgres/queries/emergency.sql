-- name: EmergencyAccounts :many
SELECT user_id FROM identity.emergency_accounts ORDER BY created_at, user_id;

-- name: ClearEmergencyAccounts :exec
DELETE FROM identity.emergency_accounts;

-- name: InsertEmergencyAccount :exec
INSERT INTO identity.emergency_accounts (user_id, created_at) VALUES ($1, $2);

-- name: LockPasskeys :many
-- The first step of the lock order for a change of who keeps a passkey
-- under "SSO only": a sign-in still running (it updates its passkey's
-- row) commits first.
SELECT id FROM identity.passkeys ORDER BY id FOR UPDATE;

-- name: LockPasskeysOf :many
-- An erasure's passkeys, in the order LockPasskeys takes them.
SELECT id FROM identity.passkeys WHERE user_id = $1 ORDER BY id FOR UPDATE;

-- name: EndPasskeySessionsOutside :many
-- The live sessions of the passkeys of everyone but guests and the
-- emergency accounts.
UPDATE identity.sessions s SET revoked_at = @revoked_at
FROM identity.passkeys p JOIN identity.users u ON u.id = p.user_id
WHERE s.passkey_id = p.id AND s.revoked_at IS NULL AND s.expires_at > @revoked_at AND u.role <> 'guest'
  AND NOT EXISTS (SELECT 1 FROM identity.emergency_accounts e WHERE e.user_id = p.user_id)
RETURNING s.id, s.user_id;

-- name: DeletePasskeysOutside :many
DELETE FROM identity.passkeys p USING identity.users u
WHERE u.id = p.user_id AND u.role <> 'guest'
  AND NOT EXISTS (SELECT 1 FROM identity.emergency_accounts e WHERE e.user_id = p.user_id)
RETURNING p.user_id;

-- name: RevokeInvitesUnderSSOOnly :execrows
-- Turning "SSO only" on: the pending invitations but guests' and the
-- operator's (created by nobody).
UPDATE identity.invites SET revoked_at = $1
WHERE accepted_at IS NULL AND revoked_at IS NULL AND role <> 'guest' AND created_by IS NOT NULL;

-- name: SSOOnlyEffect :one
-- What turning "SSO only" on would end now, as TurnOn's statements count.
-- unlinked_members are the members it leaves with no way in: a passkey it
-- deletes and no link. An admin sends each a recovery invitation, which
-- they accept through the provider.
SELECT
    (SELECT count(*) FROM identity.sessions s
     JOIN identity.passkeys p ON p.id = s.passkey_id JOIN identity.users u ON u.id = p.user_id
     WHERE s.revoked_at IS NULL AND s.expires_at > @now AND u.role <> 'guest'
       AND NOT EXISTS (SELECT 1 FROM identity.emergency_accounts e WHERE e.user_id = p.user_id))::integer AS sessions,
    (SELECT count(*) FROM identity.passkeys p JOIN identity.users u ON u.id = p.user_id
     WHERE u.role <> 'guest'
       AND NOT EXISTS (SELECT 1 FROM identity.emergency_accounts e WHERE e.user_id = p.user_id))::integer AS passkeys,
    (SELECT count(*) FROM identity.invites
     WHERE accepted_at IS NULL AND revoked_at IS NULL AND role <> 'guest' AND created_by IS NOT NULL)::integer AS invitations,
    (SELECT count(*) FROM identity.users u
     WHERE u.kind = 'person' AND u.role = 'member' AND u.deleted_at IS NULL AND u.disabled_at IS NULL
       AND EXISTS (SELECT 1 FROM identity.passkeys p WHERE p.user_id = u.id)
       AND NOT EXISTS (SELECT 1 FROM identity.emergency_accounts e WHERE e.user_id = u.id)
       AND NOT EXISTS (SELECT 1 FROM identity.sign_on_links l WHERE l.user_id = u.id))::integer AS unlinked_members;
