-- name: InsertProvisioningAccount :exec
INSERT INTO identity.provisioning_accounts (account_id, provider_id, created_at) VALUES ($1, $2, $3);

-- name: ProvisioningAccounts :many
SELECT a.account_id, a.provider_id, p.name AS provider_name, a.created_at, a.last_sync_at, a.last_error_at, a.last_error
FROM identity.provisioning_accounts a JOIN identity.sign_on_providers p ON p.id = a.provider_id
ORDER BY p.name, a.account_id;

-- name: ProvisioningAccountOf :one
SELECT a.account_id, a.provider_id, p.name AS provider_name, a.created_at, a.last_sync_at, a.last_error_at, a.last_error
FROM identity.provisioning_accounts a JOIN identity.sign_on_providers p ON p.id = a.provider_id
WHERE a.account_id = $1;

-- name: ProvisioningAccountsAmong :many
SELECT a.account_id, a.provider_id, p.name AS provider_name, a.created_at, a.last_sync_at, a.last_error_at, a.last_error
FROM identity.provisioning_accounts a JOIN identity.sign_on_providers p ON p.id = a.provider_id
WHERE a.account_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY a.account_id;

-- name: RecordProvisioningSync :exec
UPDATE identity.provisioning_accounts SET last_sync_at = @at,
    last_error_at = CASE WHEN sqlc.narg(error)::text IS NULL THEN last_error_at ELSE @at END,
    last_error = coalesce(sqlc.narg(error)::text, last_error)
WHERE account_id = @account_id;

-- name: DeleteProvisioningAccount :execrows
DELETE FROM identity.provisioning_accounts WHERE account_id = $1;

-- name: ProvisioningAccountsOfProvider :many
-- Deleting a provider: the accounts its provisioning calls with.
SELECT account_id FROM identity.provisioning_accounts WHERE provider_id = $1;

-- name: InsertManagedAccount :exec
INSERT INTO identity.managed_accounts (user_id, provider_id, external_id, disabled_by_provider, created_at, updated_at, title_managed)
VALUES ($1, $2, $3, $4, $5, $5, $6);

-- name: ManagedAccount :one
SELECT * FROM identity.managed_accounts WHERE user_id = $1;

-- name: DeleteManagedAccount :exec
-- An erasure takes the provider's id for the person with them (the
-- provider finds the account no more and may create it anew), and an
-- adoption releases one its provider removed.
DELETE FROM identity.managed_accounts WHERE user_id = $1;

-- name: ClearDisabledByProvider :exec
UPDATE identity.managed_accounts SET disabled_by_provider = false WHERE user_id = $1 AND disabled_by_provider;

-- name: UpdateManagedAccount :execrows
UPDATE identity.managed_accounts
SET external_id = $2, disabled_by_provider = $3, removed_at = $4, updated_at = $5, title_managed = $6
WHERE user_id = $1;

-- name: ManagedAccountsPage :many
-- A provider's accounts as SCIM lists them: by creation, filtered by
-- address or its id for them, a page at a time.
SELECT m.*, count(*) OVER () AS total
FROM identity.managed_accounts m JOIN identity.users u ON u.id = m.user_id
WHERE m.provider_id = @provider_id AND m.removed_at IS NULL AND u.deleted_at IS NULL
  AND (sqlc.narg(email)::text IS NULL OR u.email = sqlc.narg(email)::text)
  AND (sqlc.narg(external_id)::text IS NULL OR m.external_id = sqlc.narg(external_id)::text)
ORDER BY m.created_at, m.user_id
OFFSET @skip LIMIT @take;

-- name: ManagedOf :many
-- Which of the accounts the provider manages and has not removed: the
-- only ones its groups take.
SELECT user_id FROM identity.managed_accounts
WHERE provider_id = @provider_id AND user_id = ANY(@ids::uuid[]) AND removed_at IS NULL;

-- name: Managers :many
-- Which of the accounts a provider manages, with its name and whether it
-- manages the title, for the marks and for refusing a change of what it
-- manages.
SELECT m.user_id, p.name AS provider_name, m.title_managed
FROM identity.managed_accounts m JOIN identity.sign_on_providers p ON p.id = m.provider_id
WHERE m.user_id = ANY(@ids::uuid[]) AND m.removed_at IS NULL;
