-- An erased account (deleted_at, erasure.sql) is a live account for no
-- query here: it is neither found nor changed, so its id resolves to
-- nothing and cannot be enabled, promoted or counted as an admin.

-- name: InsertUser :exec
INSERT INTO identity.users (id, kind, email, display_name, initials, role, webauthn_handle, owner_id, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: UserByID :one
SELECT * FROM identity.users WHERE id = $1 AND deleted_at IS NULL;

-- name: UsersByIDs :many
SELECT * FROM identity.users WHERE id = ANY(@ids::uuid[]) AND deleted_at IS NULL;

-- name: UserByHandle :one
SELECT * FROM identity.users WHERE webauthn_handle = $1 AND kind = 'person' AND deleted_at IS NULL;

-- name: UserByEmail :one
SELECT * FROM identity.users WHERE email = $1 AND deleted_at IS NULL;

-- name: ListUsers :many
SELECT * FROM identity.users WHERE deleted_at IS NULL ORDER BY display_name, id;

-- name: UsersPage :many
-- The accounts by name; kinds and pattern (LIKE wildcards escaped) narrow
-- them when set. With continues, the page goes on behind the cursor's key
-- (after_name, after_id), compared and never looked up. The pattern
-- matches as the trigram indexes are built (users_name_search on
-- lower(display_name), users_email_search on email), so they serve it.
SELECT * FROM identity.users
WHERE deleted_at IS NULL
    AND (cardinality(sqlc.arg(kinds)::text[]) = 0 OR kind = ANY(sqlc.arg(kinds)::text[]))
    AND (sqlc.arg(role)::text = '' OR role = sqlc.arg(role)::text)
    AND (sqlc.arg(pattern)::text = '' OR lower(display_name) LIKE lower(sqlc.arg(pattern)::text) OR email ILIKE sqlc.arg(pattern)::text)
    AND (NOT sqlc.arg(continues)::boolean OR (display_name, id) > (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid))
ORDER BY display_name, id
LIMIT sqlc.arg(row_limit);

-- name: SetUserDisabled :execrows
UPDATE identity.users SET disabled_at = $2 WHERE id = $1 AND deleted_at IS NULL;

-- name: SearchUsers :many
-- Enabled accounts whose name or a word of it starts with the prefix
-- (lowercase, LIKE wildcards escaped) or whose address is the text; with
-- email_prefix (callers acting as admin) also whose address starts with
-- the prefix; with only_some only the accounts in only_ids. Names that start
-- with it first.
SELECT * FROM identity.users
WHERE disabled_at IS NULL AND deleted_at IS NULL
    AND (lower(display_name) LIKE sqlc.arg(prefix)::text || '%'
        OR lower(display_name) LIKE '% ' || sqlc.arg(prefix)::text || '%'
        OR email = sqlc.arg(text)::text
        OR (sqlc.arg(email_prefix)::boolean AND email LIKE sqlc.arg(prefix)::text || '%'))
    -- A guest finds only those it shares a channel with (only_some).
    AND (NOT sqlc.arg(only_some)::boolean OR id = ANY(sqlc.arg(only_ids)::uuid[]))
ORDER BY lower(display_name) LIKE sqlc.arg(prefix)::text || '%' DESC, display_name, id
LIMIT sqlc.arg(max_rows);

-- name: DisableAccountsOwnedBy :many
UPDATE identity.users SET disabled_at = $2 WHERE owner_id = $1 AND disabled_at IS NULL AND deleted_at IS NULL RETURNING id;

-- name: SetAssistantProfile :execrows
UPDATE identity.users SET display_name = $2, initials = $3 WHERE id = $1 AND kind = 'assistant' AND deleted_at IS NULL;

-- name: SetUserRole :execrows
UPDATE identity.users SET role = $2 WHERE id = $1 AND kind = 'person' AND deleted_at IS NULL;

-- name: LockAdmins :many
-- The enabled admins, locked until the transaction ends, so concurrent
-- role changes see each other.
-- NO KEY UPDATE, as LockUser: whoever changes, disables or erases an admin
-- takes this lock too, while inserts that reference one (a group member)
-- go on; what those give an admin is checked against the role when used.
SELECT id FROM identity.users WHERE role = 'admin' AND kind = 'person' AND disabled_at IS NULL AND deleted_at IS NULL ORDER BY id FOR NO KEY UPDATE;

-- name: AccountByID :one
-- The work role's reads: accounts without their address and handle.
SELECT * FROM identity.accounts WHERE id = $1;

-- name: AccountsByIDs :many
SELECT * FROM identity.accounts WHERE id = ANY(@ids::uuid[]);

-- name: ListAccounts :many
SELECT * FROM identity.accounts ORDER BY display_name, id;

-- name: LockUser :one
-- Removing a way to sign in (a passkey, a sign-on link): every removal
-- for the account takes this lock before it counts what is left, so two
-- at once see each other and the last way in stays.
-- NO KEY UPDATE: it excludes the other removals but not the inserts
-- that reference the account (a session, a passkey).
SELECT id FROM identity.users WHERE id = $1 FOR NO KEY UPDATE;

-- name: SetUserEmail :execrows
-- A managed account's address, as its provider changed it: no longer
-- confirmed by mail, so no admin recovers the account to it.
UPDATE identity.users SET email = $2, email_confirmed_at = NULL
WHERE id = $1 AND kind = 'person' AND deleted_at IS NULL;

-- name: ConfirmEmail :exec
-- The person redeemed a link mailed to the account's address, and only
-- while the account still has it: a provider may have changed it since.
UPDATE identity.users SET email_confirmed_at = $2 WHERE id = $1 AND email = $3;

-- name: EmailConfirmed :one
-- Whether the account's address is confirmed by mail.
SELECT (email_confirmed_at IS NOT NULL)::boolean AS confirmed FROM identity.users WHERE id = $1;

-- name: EnabledWithRole :many
-- The enabled people of a role, from users_enabled_role: the admins a
-- change is told to, looked up on every run's end.
SELECT id FROM identity.users
WHERE kind = 'person' AND role = @role AND disabled_at IS NULL AND deleted_at IS NULL
ORDER BY id;

-- name: EnabledAccountsWithRole :many
-- EnabledWithRole for the work role, which reads the accounts view.
SELECT id FROM identity.accounts
WHERE kind = 'person' AND role = @role AND disabled_at IS NULL
ORDER BY id;

-- name: Admission :one
-- What a realtime connection stands on, in one read (ADR 0032): the
-- account, its guest term, and the key or session its token names, each
-- only when it is the account's. A key or session not asked for, or not
-- found, comes back empty; key_client_id names a grant (docs/explanation/mcp-oauth.md), which
-- no connection stands on.
SELECT sqlc.embed(u), g.expires_at AS guest_ends_at,
    k.id AS key_id, k.expires_at AS key_expires_at, k.revoked_at AS key_revoked_at, k.client_id AS key_client_id,
    s.id AS session_id, s.expires_at AS session_expires_at, s.last_seen_at AS session_last_seen_at, s.revoked_at AS session_revoked_at
FROM identity.users u
    LEFT JOIN identity.guests g ON g.user_id = u.id
    LEFT JOIN identity.api_keys k ON k.id = sqlc.narg(key)::uuid AND k.user_id = u.id
    LEFT JOIN identity.sessions s ON s.id = sqlc.narg(session)::uuid AND s.user_id = u.id
WHERE u.id = sqlc.arg(user_id) AND u.deleted_at IS NULL;

-- name: SetClaimable :exec
-- Every sign-in clears the mark: the row is written only when it changes.
UPDATE identity.users SET claimable = @claimable WHERE id = @id AND claimable <> @claimable;

-- name: Claimable :one
SELECT claimable FROM identity.users WHERE id = $1 AND deleted_at IS NULL;

-- name: MarkSignOnRefused :execrows
-- Takes the day's one telling of a refused sign-on for the account.
UPDATE identity.users SET sign_on_refused_at = @at
WHERE id = @id AND (sign_on_refused_at IS NULL OR sign_on_refused_at <= @since);

-- name: ServiceAccountsOwnedBy :many
-- People's own service accounts, disabled ones too, oldest first.
SELECT * FROM identity.users WHERE owner_id = ANY(sqlc.arg(owner_ids)::uuid[]) AND kind = 'service' AND deleted_at IS NULL ORDER BY created_at, id;

-- name: ServiceAccountsOwnedByForWork :many
-- ServiceAccountsOwnedBy for the work role, which reads the accounts view.
SELECT * FROM identity.accounts WHERE owner_id = ANY(sqlc.arg(owner_ids)::uuid[]) AND kind = 'service' ORDER BY created_at, id;
