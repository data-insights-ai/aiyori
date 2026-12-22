-- name: SignOnProviders :many
SELECT * FROM identity.sign_on_providers ORDER BY name, id;

-- name: SignOnProvider :one
SELECT * FROM identity.sign_on_providers WHERE id = $1;

-- name: InsertSignOnProvider :exec
INSERT INTO identity.sign_on_providers (id, name, kind, issuer, tenant_id, client_id, client_secret, sign_up_domains, created_at, updated_at,
    saml_sso_url, saml_certificates, saml_metadata_url, sp_key, sp_certificate, verifies_addresses)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16);

-- name: UpdateSignOnProvider :execrows
-- Only while the row is as it was read at read_at.
UPDATE identity.sign_on_providers
SET name = @name, kind = @kind, issuer = @issuer, tenant_id = @tenant_id, client_id = @client_id, client_secret = @client_secret,
    sign_up_domains = @sign_up_domains, updated_at = @updated_at, saml_sso_url = @saml_sso_url, saml_certificates = @saml_certificates,
    saml_metadata_url = @saml_metadata_url, sp_key = @sp_key, sp_certificate = @sp_certificate, verifies_addresses = @verifies_addresses
WHERE id = @id AND updated_at = @read_at;

-- name: UpdateSAMLMetadata :execrows
-- A refresh of a saml provider's identity provider, only while the row is
-- as it was read: a change made meanwhile wins and the refresh is dropped.
UPDATE identity.sign_on_providers
SET saml_sso_url = @saml_sso_url, saml_certificates = @saml_certificates, updated_at = @updated_at
WHERE id = @id AND kind = 'saml' AND updated_at = @read_at;

-- name: LockSignOnIssuers :exec
-- Serializes the changes of providers' issuers, so two cannot take the
-- same one at once (signon.distinctIssuer).
SELECT pg_advisory_xact_lock(hashtextextended('identity.sign_on_providers.issuer', 0));

-- name: SignOnProvidersOfIssuer :many
SELECT * FROM identity.sign_on_providers WHERE issuer = $1 ORDER BY id;

-- name: DeleteSignOnProvider :execrows
DELETE FROM identity.sign_on_providers WHERE id = $1;

-- name: DeleteSignOnLinksOfProvider :execrows
DELETE FROM identity.sign_on_links WHERE provider_id = $1;

-- name: InsertSignOnLink :exec
INSERT INTO identity.sign_on_links (id, user_id, provider_id, subject, created_at, last_used_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: CountSignOnLinksOfProvider :one
SELECT count(*) FROM identity.sign_on_links WHERE provider_id = $1;

-- name: SignOnLinkBySubject :one
-- A link names the issuer of its provider.
SELECT sqlc.embed(l), p.issuer FROM identity.sign_on_links l
JOIN identity.sign_on_providers p ON p.id = l.provider_id
WHERE l.provider_id = $1 AND l.subject = $2;

-- name: SignOnLinksOfUser :many
SELECT sqlc.embed(l), p.issuer FROM identity.sign_on_links l
JOIN identity.sign_on_providers p ON p.id = l.provider_id
WHERE l.user_id = $1 ORDER BY l.created_at, l.id;

-- name: UsableSignOnLinksOfUser :many
-- The links that still sign in: those of a provider that has its
-- identity provider (a saml provider waiting for its metadata has none).
-- The providers are locked for share, so deleting one waits until the
-- removal that counted on it commits.
SELECT sqlc.embed(l), p.issuer FROM identity.sign_on_links l
JOIN identity.sign_on_providers p ON p.id = l.provider_id AND p.issuer <> ''
WHERE l.user_id = $1
ORDER BY l.created_at, l.id
FOR SHARE OF p;

-- name: TouchSignOnLink :exec
UPDATE identity.sign_on_links SET last_used_at = $2 WHERE id = $1;

-- name: DeleteSignOnLink :execrows
DELETE FROM identity.sign_on_links WHERE id = $1 AND user_id = $2;

-- name: SignOnRules :one
SELECT sso_only FROM identity.workspace;

-- name: LockSignOnProvider :one
-- Deleting a provider: an unlinking that counted on it (it shares the
-- provider, UsableSignOnLinksOfUser) commits first.
SELECT id FROM identity.sign_on_providers WHERE id = $1 FOR UPDATE;

-- name: ShareSignOnRules :one
-- The rules, held until the transaction ends against a change of them,
-- the first step of the lock order (identity.Store.ShareSignOnRules).
SELECT sso_only FROM identity.workspace FOR SHARE;

-- name: LockSignOnRules :one
-- The rules, held until the transaction ends, for changing them.
SELECT sso_only FROM identity.workspace FOR UPDATE;

-- name: UpdateSignOnRules :exec
UPDATE identity.workspace SET sso_only = $1 WHERE id;

-- name: SignOnProviderRemoval :one
-- What removing a provider takes away: its links, and the enabled people
-- one of them is the only way in for (signon.ProviderRemoval): no other
-- provider's link that signs in, and no passkey they may sign in with
-- (under sso_only only a guest or an emergency account, an admin, may:
-- emergency.PasskeysAllowed).
SELECT
    (SELECT count(*) FROM identity.sign_on_links WHERE provider_id = sqlc.arg(provider)::uuid) AS links,
    (SELECT count(DISTINCT l.user_id) FROM identity.sign_on_links l
     JOIN identity.users u ON u.id = l.user_id
     WHERE l.provider_id = sqlc.arg(provider)::uuid AND u.disabled_at IS NULL AND u.deleted_at IS NULL
       AND NOT EXISTS (SELECT FROM identity.sign_on_links o
                       JOIN identity.sign_on_providers p ON p.id = o.provider_id AND p.issuer <> ''
                       WHERE o.user_id = l.user_id AND o.provider_id <> sqlc.arg(provider)::uuid)
       AND NOT (EXISTS (SELECT FROM identity.passkeys k WHERE k.user_id = l.user_id)
                AND (NOT (SELECT sso_only FROM identity.workspace) OR u.role = 'guest'
                     OR u.role = 'admin' AND EXISTS (SELECT FROM identity.emergency_accounts e WHERE e.user_id = u.id)))) AS people_without_way_in;
