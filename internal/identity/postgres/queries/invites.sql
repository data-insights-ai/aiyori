-- name: InsertInvite :exec
INSERT INTO identity.invites (id, email, role, token_hash, created_by, created_at, expires_at, admin_only, channel_ids, guest_until, mailed, mail_state)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: InviteByTokenHash :one
SELECT * FROM identity.invites WHERE token_hash = $1;

-- name: AcceptInvite :execrows
UPDATE identity.invites SET accepted_at = $2, accepted_by = $3
WHERE id = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > $2;

-- name: InviteByID :one
SELECT * FROM identity.invites WHERE id = $1;

-- name: RevokePendingInvites :exec
UPDATE identity.invites SET revoked_at = $2
WHERE email = $1 AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: RevokeExpiredInvites :exec
UPDATE identity.invites SET revoked_at = $2
WHERE email = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at <= $2;

-- name: RevokeInvitesIssuedBy :exec
UPDATE identity.invites SET revoked_at = $2
WHERE created_by = $1 AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: RevokeOpenInvites :exec
-- The pending invitations whose issuing needed no admin, but those of
-- issuers who are admins now.
UPDATE identity.invites i SET revoked_at = $1
WHERE NOT i.admin_only AND i.accepted_at IS NULL AND i.revoked_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM identity.users u
                  WHERE u.id = i.created_by AND u.role = 'admin' AND u.disabled_at IS NULL);

-- name: ClaimInviteMails :many
-- The pending invitations whose mail is to send, oldest first, locked
-- until the transaction ends; those another transaction holds are left
-- out, so two workers never send one.
SELECT * FROM identity.invites
WHERE mail_state = 'sending' AND accepted_at IS NULL AND revoked_at IS NULL
ORDER BY created_at
FOR UPDATE SKIP LOCKED;

-- name: SetInviteMail :execrows
UPDATE identity.invites SET mail_state = $2, mail_attempts = $3, token_hash = $4
WHERE id = $1;

-- name: PendingInvites :many
-- The invitations that can still be accepted, newest first.
SELECT * FROM identity.invites
WHERE accepted_at IS NULL AND revoked_at IS NULL AND expires_at > $1
ORDER BY created_at DESC
LIMIT $2;
