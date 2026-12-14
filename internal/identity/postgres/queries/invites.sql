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

-- name: SetInviteMail :execrows
-- Queues the mail again (resend): a new state, no attempts, due now and a
-- token hash nobody holds, so the link sent before stops working.
UPDATE identity.invites SET mail_state = $2, mail_attempts = $3, token_hash = $4, mail_next_at = NULL
WHERE id = $1;

-- name: PendingInvites :many
-- The invitations that can still be accepted, newest first.
SELECT * FROM identity.invites
WHERE accepted_at IS NULL AND revoked_at IS NULL AND expires_at > $1
ORDER BY created_at DESC
LIMIT $2;

-- name: LeaseInviteMail :one
-- The oldest invitation whose mail is due at $1, leased until $2 with the
-- hash of the token its mail carries; another worker skips it while the
-- lease lasts. A row another transaction holds is left out.
UPDATE identity.invites SET mail_next_at = $2, token_hash = $3
WHERE id = (SELECT i.id FROM identity.invites i
            WHERE i.mail_state = 'sending' AND i.accepted_at IS NULL AND i.revoked_at IS NULL
              AND i.expires_at > $1 AND (i.mail_next_at IS NULL OR i.mail_next_at <= $1)
            ORDER BY i.created_at
            LIMIT 1
            FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: SettleInviteMail :execrows
-- The outcome of a leased send, only while the invitation still carries
-- the token that went (a resend or a newer invitation voided it).
UPDATE identity.invites SET mail_state = $3, mail_attempts = $4, mail_next_at = $5
WHERE id = $1 AND token_hash = $2 AND mail_state = 'sending' AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: ExpireInviteMails :many
-- The invitations whose mail was still to go when they expired: failed,
-- as no link of theirs works any more.
UPDATE identity.invites SET mail_state = 'failed', mail_next_at = NULL
WHERE mail_state = 'sending' AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at <= $1
RETURNING id;

-- name: FailInviteMails :many
-- Every invitation whose mail is still to go, failed: the server sends no
-- mail any more.
UPDATE identity.invites SET mail_state = 'failed', mail_next_at = NULL
WHERE mail_state = 'sending' AND accepted_at IS NULL AND revoked_at IS NULL
RETURNING id;

-- name: LockInvite :one
SELECT * FROM identity.invites WHERE id = $1 FOR UPDATE;
