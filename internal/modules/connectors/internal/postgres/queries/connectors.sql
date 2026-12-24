-- name: InsertConnectorServer :exec
INSERT INTO connectors.servers (id, name, title, description, url, kind, auth, client_id, scopes, channels_use_organization, created_by, created_at, accesses)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: SetChannelsUseOrganization :execrows
UPDATE connectors.servers SET channels_use_organization = $2 WHERE id = $1;

-- name: DeleteConnectorServer :execrows
DELETE FROM connectors.servers WHERE id = $1;

-- name: ConnectorServer :one
SELECT id, name, title, description, url, kind, auth, client_id, scopes, channels_use_organization, created_by, created_at, accesses, enabled, own_apps
FROM connectors.servers WHERE id = $1;

-- name: ConnectorServers :many
SELECT id, name, title, description, url, kind, auth, client_id, scopes, channels_use_organization, created_by, created_at, accesses, enabled, own_apps
FROM connectors.servers ORDER BY name;

-- name: InsertConnector :exec
INSERT INTO connectors.connectors (id, server_id, scope, owner_id, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6);

-- name: DeleteConnector :execrows
DELETE FROM connectors.connectors WHERE id = $1;

-- name: Connector :one
SELECT id, server_id, scope, owner_id, created_by, created_at, import_state, import_count, import_problem, imported_at
FROM connectors.connectors WHERE id = $1;

-- name: ConnectorsOfScope :many
SELECT id, server_id, scope, owner_id, created_by, created_at, import_state, import_count, import_problem, imported_at
FROM connectors.connectors WHERE scope = $1 ORDER BY created_at, id;

-- name: ConnectorsOfOwners :many
SELECT id, server_id, scope, owner_id, created_by, created_at, import_state, import_count, import_problem, imported_at
FROM connectors.connectors WHERE scope = $1 AND owner_id = ANY(@owners::uuid[]) ORDER BY created_at, id;

-- name: RunConnectors :many
SELECT id, server_id, scope, owner_id, created_by, created_at, import_state, import_count, import_problem, imported_at
FROM connectors.connectors
WHERE scope = 'organization'
    OR (scope = 'channel' AND owner_id = sqlc.narg(channel_id)::uuid)
    OR (scope = 'person' AND owner_id = sqlc.narg(person_id)::uuid)
    OR (scope = 'assistant' AND owner_id = sqlc.narg(assistant_id)::uuid)
ORDER BY created_at, id;

-- name: SetConnectorImport :execrows
UPDATE connectors.connectors SET import_state = $2, import_count = $3, import_problem = $4, imported_at = $5 WHERE id = $1;

-- name: UpsertConnection :one
INSERT INTO connectors.connections (id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id,
    resource, scopes, tokens, expires_at, version, connected_by, connected_at, account, app, accesses, subject)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 1, $13, $14, $15, $16, $17, $18)
ON CONFLICT (server_id, side, owner_id, account) DO UPDATE SET issuer = EXCLUDED.issuer, token_endpoint = EXCLUDED.token_endpoint,
    revocation_endpoint = EXCLUDED.revocation_endpoint,
    client_id = EXCLUDED.client_id, resource = EXCLUDED.resource, scopes = EXCLUDED.scopes, tokens = EXCLUDED.tokens,
    expires_at = EXCLUDED.expires_at, version = connectors.connections.version + 1, connected_by = EXCLUDED.connected_by,
    connected_at = EXCLUDED.connected_at, refreshed_at = NULL, app = EXCLUDED.app, accesses = EXCLUDED.accesses, subject = EXCLUDED.subject
RETURNING id;

-- name: DeleteConnection :execrows
DELETE FROM connectors.connections WHERE id = $1;

-- name: Connection :one
SELECT id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes, tokens, expires_at,
    version, connected_by, connected_at, refreshed_at, account, app, accesses, subject
FROM connectors.connections WHERE id = $1;

-- name: ConnectionOf :one
SELECT id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes, tokens, expires_at,
    version, connected_by, connected_at, refreshed_at, account, app, accesses, subject
FROM connectors.connections WHERE server_id = $1 AND side = $2 AND owner_id IS NOT DISTINCT FROM sqlc.narg(owner_id)::uuid AND account = $3;

-- name: ConnectionsOfSide :many
SELECT id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes, tokens, expires_at,
    version, connected_by, connected_at, refreshed_at, account, app, accesses, subject
FROM connectors.connections WHERE side = $1 ORDER BY connected_at, id;

-- name: ConnectionsOfOwners :many
SELECT id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes, tokens, expires_at,
    version, connected_by, connected_at, refreshed_at, account, app, accesses, subject
FROM connectors.connections WHERE side = $1 AND owner_id = ANY(@owners::uuid[]) ORDER BY connected_at, id;

-- name: LockConnection :one
SELECT id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes, tokens, expires_at,
    version, connected_by, connected_at, refreshed_at, account, app, accesses, subject
FROM connectors.connections WHERE id = $1 FOR UPDATE;

-- name: SetConnectionTokens :exec
UPDATE connectors.connections SET tokens = $2, expires_at = $3, version = version + 1, refreshed_at = $4 WHERE id = $1;

-- name: ConnectionsOfServer :many
SELECT id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes, tokens, expires_at,
    version, connected_by, connected_at, refreshed_at, account, app, accesses, subject
FROM connectors.connections WHERE server_id = $1 ORDER BY connected_at, id;

-- name: GrantHeld :one
SELECT EXISTS (SELECT 1 FROM connectors.connections
    WHERE subject = $1 AND issuer = $2 AND client_id = $3 AND id <> $4 AND subject <> '');

-- name: DeletePersonConnectors :exec
DELETE FROM connectors.connectors WHERE scope = 'person' AND owner_id = $1;

-- name: DeletePersonConnections :exec
DELETE FROM connectors.connections WHERE side = 'person' AND owner_id = $1;

-- name: ConnectorIDsOfServer :many
SELECT id FROM connectors.connectors WHERE server_id = $1;

-- name: PersonConnectorIDs :many
SELECT id FROM connectors.connectors WHERE scope = 'person' AND owner_id = $1;

-- name: SetServerEnabled :execrows
UPDATE connectors.servers SET enabled = $2 WHERE id = $1;

-- name: SetConnectionAccesses :execrows
UPDATE connectors.connections SET accesses = $2 WHERE id = $1;

-- name: SetServerOwnApps :execrows
UPDATE connectors.servers SET own_apps = $2 WHERE id = $1;

-- name: InsertApp :exec
INSERT INTO connectors.apps (id, server_id, owner_id, client_id, secret, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $6);

-- name: App :one
SELECT id, server_id, owner_id, client_id, secret, created_at, updated_at FROM connectors.apps WHERE id = $1;

-- name: AppOf :one
SELECT id, server_id, owner_id, client_id, secret, created_at, updated_at FROM connectors.apps
WHERE owner_id = $1 AND server_id = $2 AND client_id = $3;

-- name: AppsOfOwner :many
SELECT id, server_id, owner_id, client_id, secret, created_at, updated_at FROM connectors.apps WHERE owner_id = $1 ORDER BY created_at, id;

-- name: SetAppSecret :execrows
UPDATE connectors.apps SET secret = $2, updated_at = $3 WHERE id = $1;

-- Saving a connection with an own app and removing the app lock the app's
-- row first, in that order, so neither commits past the other: a sign-in
-- finishing while its app is removed fails, and the removal sees the
-- connection a sign-in committed.
-- name: LockAppOf :one
SELECT id FROM connectors.apps WHERE owner_id = $1 AND server_id = $2 AND client_id = $3 FOR UPDATE;

-- name: LockApp :one
SELECT id FROM connectors.apps WHERE id = $1 FOR UPDATE;

-- An app goes only while no connection of its owner signed in with it,
-- so no grant is left that nobody can refresh or revoke with its client.
-- name: DeleteUnusedApp :execrows
DELETE FROM connectors.apps a WHERE a.id = $1 AND NOT EXISTS (
    SELECT 1 FROM connectors.connections c
    WHERE c.side = 'person' AND c.owner_id = a.owner_id AND c.server_id = a.server_id AND c.app = 'own' AND c.client_id = a.client_id);

-- name: DeletePersonApps :exec
DELETE FROM connectors.apps WHERE owner_id = $1;

-- name: InstallationApp :one
SELECT server_id, client_id, secret, updated_by, updated_at FROM connectors.installation_apps WHERE server_id = $1;

-- name: PutInstallationApp :exec
INSERT INTO connectors.installation_apps (server_id, client_id, secret, updated_by, updated_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (server_id) DO UPDATE
SET client_id = EXCLUDED.client_id, secret = EXCLUDED.secret, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at;

-- name: DeleteInstallationApp :execrows
DELETE FROM connectors.installation_apps WHERE server_id = $1;

-- The connections signed in with the installation's app go with it, or
-- with its client when another replaces it (kept_client, empty for none):
-- nobody refreshes them without the client, and their grants are revoked.
-- name: DeleteInstallationConnections :many
DELETE FROM connectors.connections WHERE server_id = $1 AND app = 'organization' AND client_id <> sqlc.arg(kept_client)::text
RETURNING id, server_id, side, owner_id, issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes, tokens, expires_at,
    version, connected_by, connected_at, refreshed_at, account, app, accesses, subject;

-- A sign-in with a built-in connector's installation app locks the app's
-- row before it saves its connection, and its removal deletes that row
-- before the connections: whichever comes second sees the other's work.
-- name: LockInstallationAppOf :one
SELECT server_id FROM connectors.installation_apps WHERE server_id = $1 AND client_id = $2 FOR UPDATE;

-- name: ServerKind :one
SELECT kind FROM connectors.servers WHERE id = $1;

-- A built-in connector's catalog entry as its module says (00010): a new
-- one with the columns' defaults, an existing one keeping its id, an
-- admin's settings and its creation.
-- name: PutBuiltinServer :exec
INSERT INTO connectors.servers (id, name, title, description, url, kind, auth, client_id, scopes, created_by, created_at, accesses)
VALUES ($1, $2, $3, $4, '', 'builtin', 'oauth', '', '{}', $5, $6, $7)
ON CONFLICT (id) DO UPDATE SET name = excluded.name, title = excluded.title, description = excluded.description,
    accesses = excluded.accesses;

-- name: UnboundSeals :many
SELECT connection_id, issuer, token_endpoint, revocation_endpoint, client_id, resource
FROM connectors.unbound_seals ORDER BY connection_id;

-- name: DeleteUnboundSeal :exec
DELETE FROM connectors.unbound_seals WHERE connection_id = $1;

-- name: InsertCall :exec
INSERT INTO connectors.calls (id, workflow_id, server_id, tool, input, channel_id, person_id, guests, depth, people, filled, state, created_at, changed_at)
VALUES ($1, sqlc.arg(workflow_id), $2, $3, $4, sqlc.narg(channel_id), sqlc.narg(person_id), $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (id) DO NOTHING;

-- name: Call :one
SELECT * FROM connectors.calls WHERE id = $1;

-- name: AllowCall :execrows
-- Only what was asked: a yes to a question since replaced allows nothing.
UPDATE connectors.calls SET state = 'queued', allowed = true, guests = $2, changed_at = $3
WHERE id = $1 AND state = 'asks' AND digest = $4;

-- name: BeginCall :execrows
UPDATE connectors.calls SET state = 'running', changed_at = $2 WHERE id = $1 AND state = 'queued';

-- name: SettleCall :execrows
-- Only a call that asks keeps its input, which goes out once allowed. One
-- that ended meanwhile asks nobody and keeps no word.
UPDATE connectors.calls
SET state = CASE WHEN ended AND sqlc.arg(state)::text = 'asks' THEN 'failed' ELSE sqlc.arg(state)::text END,
    guarded = sqlc.arg(guarded), tool_group = sqlc.arg(tool_group), digest = sqlc.arg(digest), changed_at = sqlc.arg(changed_at),
    answer = CASE WHEN ended THEN '' ELSE sqlc.arg(answer)::text END,
    account = CASE WHEN ended THEN '' ELSE sqlc.arg(account)::text END,
    recipients = CASE WHEN ended THEN '{}' ELSE sqlc.arg(recipients)::text[] END,
    input = CASE WHEN sqlc.arg(state)::text = 'asks' AND NOT ended THEN input ELSE '{}'::jsonb END
WHERE id = $1 AND state IN ('queued', 'running');

-- name: EndCall :exec
UPDATE connectors.calls
SET ended = true, state = CASE WHEN state IN ('queued', 'asks') THEN 'failed' ELSE state END,
    input = '{}'::jsonb, answer = '', account = '', recipients = '{}', people = '{}', changed_at = $2
WHERE id = $1 AND NOT ended;

-- name: EndCalls :exec
UPDATE connectors.calls
SET ended = true, state = CASE WHEN state IN ('queued', 'asks') THEN 'failed' ELSE state END,
    input = '{}'::jsonb, answer = '', account = '', recipients = '{}', people = '{}', changed_at = $2
WHERE workflow_id = $1 AND NOT ended;

-- name: PurgeCalls :exec
DELETE FROM connectors.calls WHERE created_at < $1;

-- name: EmptyAnsweredCalls :exec
UPDATE connectors.calls
SET ended = true, input = '{}'::jsonb, answer = '', account = '', recipients = '{}', people = '{}'
WHERE state IN ('succeeded', 'failed') AND changed_at < $1 AND NOT ended;

-- name: OpenCallsOfPerson :many
-- The calls an erasure of a person gives up, in the order of their ids.
SELECT id FROM connectors.calls
WHERE state NOT IN ('succeeded', 'failed') AND (person_id = sqlc.arg(user_id)::uuid OR sqlc.arg(user_id)::uuid = ANY(people))
ORDER BY id FOR UPDATE;

-- name: EmptyCallsOfPerson :exec
UPDATE connectors.calls
SET input = '{}'::jsonb, answer = '', account = '', recipients = '{}', people = array_remove(people, sqlc.arg(user_id)::uuid),
    person_id = nullif(person_id, sqlc.arg(user_id)::uuid),
    state = CASE WHEN state = 'succeeded' THEN state ELSE 'failed' END
WHERE person_id = sqlc.arg(user_id)::uuid OR sqlc.arg(user_id)::uuid = ANY(people);
