-- name: InsertSettings :exec
-- The first version is kept with the settings (feedback compares versions).
WITH a AS (
    INSERT INTO assistant.assistants (user_id, provider, model, instructions, updated_at, browser, workspace, web, connectors) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, sqlc.narg(connectors)::uuid[])
    RETURNING user_id, version, provider, model, instructions, browser, workspace, web, updated_at
)
INSERT INTO assistant.versions (assistant_id, version, provider, model, instructions, browser, workspace, web, created_at)
SELECT user_id, version, provider, model, instructions, browser, workspace, web, updated_at FROM a;

-- name: DeleteSettings :exec
DELETE FROM assistant.assistants WHERE user_id = $1;

-- name: Settings :one
SELECT a.*, (d.assistant_id IS NOT NULL)::boolean AS is_default
FROM assistant.assistants a LEFT JOIN assistant.defaults d ON d.assistant_id = a.user_id WHERE a.user_id = $1;

-- name: AllSettings :many
SELECT a.*, (d.assistant_id IS NOT NULL)::boolean AS is_default
FROM assistant.assistants a LEFT JOIN assistant.defaults d ON d.assistant_id = a.user_id;

-- name: UpdateSettings :execrows
-- Each saved version is kept with the settings (feedback compares versions).
WITH a AS (
    UPDATE assistant.assistants SET provider = $2, model = $3, instructions = $4, updated_at = $5, browser = $6, workspace = $7, web = $8, version = version + 1
    WHERE user_id = $1 AND version = @version::bigint
    RETURNING user_id, version, provider, model, instructions, browser, workspace, web, updated_at
)
INSERT INTO assistant.versions (assistant_id, version, provider, model, instructions, browser, workspace, web, created_at)
SELECT user_id, version, provider, model, instructions, browser, workspace, web, updated_at FROM a;

-- name: SetConnectorLimit :exec
-- The connectors the assistant may use, NULL for every one; not counted
-- in its version.
UPDATE assistant.assistants SET connectors = sqlc.narg(connectors)::uuid[] WHERE user_id = @user_id;

-- name: ClearDefault :exec
-- Removes the assistant's mark.
DELETE FROM assistant.defaults WHERE assistant_id = $1;

-- name: ClearOwnerDefault :exec
-- Removes the default of an owner, NULL for the organization.
DELETE FROM assistant.defaults WHERE owner_id IS NOT DISTINCT FROM sqlc.narg(owner_id)::uuid;

-- name: InsertDefault :exec
INSERT INTO assistant.defaults (assistant_id, owner_id) VALUES (@assistant_id, sqlc.narg(owner_id)::uuid);
