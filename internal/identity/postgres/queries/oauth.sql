-- name: SaveOAuthClient :exec
-- A client read from its metadata document or registered by itself; a
-- metadata client read again gets its document's name and redirect URIs,
-- and nothing else is ever changed here.
INSERT INTO identity.oauth_clients (id, source, name, redirect_uris, secret_hash, created_at, fetched_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, redirect_uris = EXCLUDED.redirect_uris, fetched_at = EXCLUDED.fetched_at
WHERE identity.oauth_clients.source = 'metadata' AND EXCLUDED.source = 'metadata';

-- name: InsertOAuthClient :exec
-- A client an admin registered in advance.
INSERT INTO identity.oauth_clients (id, source, name, redirect_uris, secret_hash, created_at, fetched_at)
VALUES ($1, 'registered', $2, $3, $4, $5, $5);

-- name: UpdateRegisteredOAuthClient :execrows
UPDATE identity.oauth_clients SET name = $2, redirect_uris = $3
WHERE id = $1 AND source = 'registered' AND deleted_at IS NULL;

-- name: DeleteRegisteredOAuthClient :execrows
UPDATE identity.oauth_clients SET deleted_at = $2 WHERE id = $1 AND source = 'registered' AND deleted_at IS NULL;

-- name: RegisteredOAuthClients :many
SELECT * FROM identity.oauth_clients WHERE source = 'registered' AND deleted_at IS NULL ORDER BY created_at, id;

-- name: RevokeGrantsOfClient :many
-- The grants of a deleted client end with it.
UPDATE identity.api_keys SET revoked_at = $2 WHERE client_id = $1 AND revoked_at IS NULL RETURNING id, user_id;

-- name: OAuthClientByID :one
SELECT * FROM identity.oauth_clients WHERE id = $1;

-- name: OAuthClientsByIDs :many
SELECT * FROM identity.oauth_clients WHERE id = ANY(@ids::text[]);

-- name: MarkOAuthClientGranted :exec
UPDATE identity.oauth_clients SET granted_at = $2 WHERE id = $1 AND granted_at IS NULL;

-- name: DeleteUnclaimedOAuthClients :execrows
-- Clients not registered in advance that nobody granted by the time given.
DELETE FROM identity.oauth_clients WHERE source <> 'registered' AND granted_at IS NULL AND created_at <= $1;

-- name: InsertOAuthRequest :exec
INSERT INTO identity.oauth_requests (id, client_id, user_id, redirect_uri, scopes, state, code_challenge, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: OAuthRequestByID :one
SELECT * FROM identity.oauth_requests WHERE id = $1;

-- name: ApproveOAuthRequest :execrows
-- The code of an approved request, once.
UPDATE identity.oauth_requests SET key_id = @key_id, code_hash = @code_hash, expires_at = @code_expires_at
WHERE id = @id AND code_hash IS NULL AND used_at IS NULL AND expires_at > @now;

-- name: DeleteOAuthRequest :execrows
DELETE FROM identity.oauth_requests WHERE id = $1 AND code_hash IS NULL;

-- name: OAuthRequestByCode :one
SELECT * FROM identity.oauth_requests WHERE code_hash = $1 FOR UPDATE;

-- name: UseOAuthRequest :execrows
UPDATE identity.oauth_requests SET used_at = $2 WHERE id = $1 AND used_at IS NULL;

-- name: DeleteExpiredOAuthRequests :execrows
DELETE FROM identity.oauth_requests WHERE expires_at <= $1;

-- name: InsertOAuthToken :exec
INSERT INTO identity.oauth_tokens (hash, key_id, client_id, created_at, expires_at) VALUES ($1, $2, $3, $4, $5);

-- name: OAuthTokenByHash :one
SELECT * FROM identity.oauth_tokens WHERE hash = $1;

-- name: InsertOAuthRefreshFamily :exec
INSERT INTO identity.oauth_refresh_families (hash, key_id, client_id, created_at, expires_at, current_hash)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: OAuthRefreshFamilyByHash :one
SELECT * FROM identity.oauth_refresh_families WHERE hash = $1;

-- name: RotateOAuthRefreshFamily :execrows
-- A compare-and-set on the current token: of two rotations at once one
-- moves the family on.
UPDATE identity.oauth_refresh_families
SET previous_hash = current_hash, previous_used_at = @used_at, successor = @successor, current_hash = @next_hash
WHERE hash = @hash AND current_hash = @current_hash;

-- name: ClearOAuthRefreshPrevious :execrows
-- The previous token and its sealed answer are kept only for the retry;
-- past it the previous token ends the grant like any other copy.
UPDATE identity.oauth_refresh_families SET previous_hash = NULL, previous_used_at = NULL, successor = NULL
WHERE previous_used_at < $1;

-- name: DeleteOAuthTokensOfKey :exec
-- A grant's access tokens and refresh families, in one statement.
WITH families AS (DELETE FROM identity.oauth_refresh_families f WHERE f.key_id = $1)
DELETE FROM identity.oauth_tokens t WHERE t.key_id = $1;

-- name: DeleteExpiredOAuthRefreshFamilies :many
-- Families end with their grant.
DELETE FROM identity.oauth_refresh_families WHERE expires_at <= $1 RETURNING key_id;

-- name: DeleteExpiredOAuthTokens :execrows
DELETE FROM identity.oauth_tokens WHERE expires_at <= $1;

-- name: GrantsOfClientByOwner :many
-- The live grants of a client to the service accounts a person owns.
SELECT k.* FROM identity.api_keys k JOIN identity.users u ON u.id = k.user_id
WHERE k.client_id = $1 AND u.owner_id = $2 AND k.revoked_at IS NULL AND k.expires_at > $3
ORDER BY k.created_at, k.id;

-- name: SetGrantScopes :execrows
UPDATE identity.api_keys SET scopes = $2 WHERE id = $1 AND client_id IS NOT NULL AND revoked_at IS NULL;

-- name: RevokeGrant :one
-- A grant ended by its client or by a refresh token used twice.
UPDATE identity.api_keys SET revoked_at = $2 WHERE id = $1 AND client_id IS NOT NULL AND revoked_at IS NULL
RETURNING id, user_id, client_id;

-- name: SetGrantOwnerMessageYes :execrows
UPDATE identity.api_keys SET owner_message_yes = $2 WHERE id = $1 AND client_id IS NOT NULL AND revoked_at IS NULL;

-- name: LiveGrantsOfUser :many
SELECT id, client_id FROM identity.api_keys
WHERE user_id = $1 AND client_id IS NOT NULL AND revoked_at IS NULL AND expires_at > $2;

-- name: InsertOwnerAccess :exec
INSERT INTO identity.oauth_owner_access (id, key_id, owner_id, kind, scopes, channel_ids, reason, channel_id, message_id, state, created_at, decided_at, until)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: OwnerAccessByID :one
SELECT * FROM identity.oauth_owner_access WHERE id = $1;

-- name: MoveOwnerAccess :execrows
-- An owner access in state from, made after after, moves on.
UPDATE identity.oauth_owner_access
SET state = $2, scopes = $3, channel_ids = $4, reason = $5, decided_at = $6, until = $7
WHERE id = $1 AND state = @from_state AND created_at > @after;

-- name: OfferedOwnerAccess :one
-- What the owner's message offered a grant, made after the time given.
SELECT * FROM identity.oauth_owner_access
WHERE key_id = $1 AND message_id = $2 AND state = 'offered' AND created_at > $3;

-- name: GrantedOwnerAccess :one
-- The owner access of a handle that lets a grant read for its owner now.
SELECT * FROM identity.oauth_owner_access
WHERE key_id = $1 AND (id = $2 OR message_id = $2) AND state = 'granted' AND until > $3
ORDER BY created_at DESC LIMIT 1;

-- name: WaitingOwnerAccess :one
SELECT count(*) FROM identity.oauth_owner_access WHERE key_id = $1 AND state = 'waiting' AND created_at > $2;

-- name: EndOwnerAccessOfKey :many
UPDATE identity.oauth_owner_access SET state = 'ended', until = $2
WHERE key_id = $1 AND (state IN ('offered', 'waiting') OR (state = 'granted' AND until > $2))
RETURNING owner_id;

-- name: EndMentionAccess :execrows
-- The tool answered in the conversation that asked it.
UPDATE identity.oauth_owner_access SET state = 'ended', until = $3
WHERE key_id = ANY(@keys::uuid[]) AND kind = 'mention' AND channel_id = $1 AND (state IN ('offered', 'waiting') OR (state = 'granted' AND until > $3))
  AND owner_id = $2;

-- name: EndAllOwnerAccess :exec
UPDATE identity.oauth_owner_access SET state = 'ended', until = $1 WHERE (state IN ('offered', 'waiting') OR (state = 'granted' AND until > $1));

-- name: StandingOwnerAccessOf :many
-- The standing delegations of grants, for their listing.
SELECT key_id, max(until)::timestamptz AS until FROM identity.oauth_owner_access
WHERE key_id = ANY(@keys::uuid[]) AND state = 'granted' AND kind = 'asked' AND until > $1
GROUP BY key_id;

-- name: WaitingOwnerAccessOf :many
-- The requests waiting for an owner since the time given, newest first.
SELECT * FROM identity.oauth_owner_access
WHERE owner_id = $1 AND state = 'waiting' AND created_at > $2
ORDER BY created_at DESC, id;

-- name: DeleteOverOwnerAccess :execrows
-- What lets no tool read for its owner since before: an offer or request
-- made then (both are over by then), one refused, ended or granted until
-- then.
DELETE FROM identity.oauth_owner_access
WHERE (state IN ('offered', 'waiting') AND created_at <= $1)
   OR (state = 'refused' AND decided_at <= $1)
   OR (state IN ('ended', 'granted') AND until <= $1);
