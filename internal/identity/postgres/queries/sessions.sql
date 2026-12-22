-- name: InsertSession :exec
INSERT INTO identity.sessions (id, token_hash, user_id, user_agent, created_at, last_seen_at, expires_at, sign_on_provider_id, sign_on_link_id, sign_on_sid_hash, passkey_id, authenticated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: SessionByTokenHash :one
SELECT * FROM identity.sessions WHERE token_hash = $1;

-- name: TouchSession :exec
UPDATE identity.sessions SET last_seen_at = $2 WHERE id = $1;

-- name: SessionsOfUser :many
SELECT * FROM identity.sessions
WHERE user_id = @user_id AND revoked_at IS NULL AND expires_at > sqlc.arg(now)::timestamptz AND last_seen_at > sqlc.arg(live_since)::timestamptz
ORDER BY last_seen_at DESC, id;

-- name: RevokeSession :execrows
UPDATE identity.sessions SET revoked_at = $3
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: RevokeSessionsOfUser :execrows
UPDATE identity.sessions SET revoked_at = $2
WHERE user_id = $1 AND revoked_at IS NULL;

-- name: EndSignOnSessions :many
-- A provider's back-channel logout: the live sessions that provider
-- started through its links of subject, of provider session sid
-- (by its hash) only when one is given; an empty subject or hash matches any.
UPDATE identity.sessions s SET revoked_at = @revoked_at
FROM identity.sign_on_links l
WHERE s.sign_on_provider_id = @provider_id AND s.sign_on_link_id = l.id AND l.provider_id = @provider_id
  AND (@subject::text = '' OR l.subject = @subject::text)
  AND (@sid_hash::text = '' OR s.sign_on_sid_hash = @sid_hash::text)
  AND s.revoked_at IS NULL
RETURNING s.id, s.user_id;

-- name: EndLinkSessions :many
-- Removing a link: the live sessions it started end with it.
UPDATE identity.sessions SET revoked_at = @revoked_at
WHERE sign_on_link_id = @link_id AND revoked_at IS NULL
RETURNING id, user_id;

-- name: EndPasskeySessions :many
-- Removing a passkey: the live sessions it started end with it.
UPDATE identity.sessions SET revoked_at = @revoked_at
WHERE passkey_id = @passkey_id AND revoked_at IS NULL
RETURNING id, user_id;

-- name: SessionByID :one
SELECT * FROM identity.sessions WHERE id = $1;

-- name: EndProviderSessions :many
-- Removing a provider: the live sessions it started end with it.
UPDATE identity.sessions SET revoked_at = @revoked_at
WHERE sign_on_provider_id = @provider_id AND revoked_at IS NULL
RETURNING id, user_id;
