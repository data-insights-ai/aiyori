-- contract: v0.2.0 the one admin scope becomes an admin read and change scope per area (ADR 0009); a key that had admin keeps every admin right it had, as every area's admin scopes, and the release before, which knows only admin, reads such a key as one without admin rights until it is issued again
-- The scopes are the areas' as the contract lists them at this release
-- (listApiKeyScopes); only an admin account's key carried admin.

-- +goose Up
UPDATE identity.api_keys
SET scopes = array_remove(scopes, 'admin') || ARRAY[
        'identity:admin-read', 'identity:admin-write',
        'workspace:admin-read', 'workspace:admin-write',
        'chat:admin-write',
        'audit:admin-read',
        'integrations:admin-read', 'integrations:admin-write',
        'compliance:admin-write',
        'assistant:admin-read', 'assistant:admin-write',
        'billing:admin-read', 'billing:admin-write',
        'skill:admin-read', 'skill:admin-write',
        'connector:admin-read', 'connector:admin-write',
        'scim:admin-read', 'scim:admin-write'
    ]::text[]
WHERE 'admin' = ANY (scopes);
