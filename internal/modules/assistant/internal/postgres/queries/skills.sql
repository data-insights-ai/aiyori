-- name: InsertSkill :exec
INSERT INTO assistant.skills (id, scope, owner_id, name, description, license, compatibility, allowed_tools, network, scripts,
    digest, size, created_by, created_at, updated_by, updated_at, source_connector_id, source_uri, cpu_millis, memory_mib, timeout_seconds, api)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22);

-- name: InsertSkillFile :exec
INSERT INTO assistant.skill_files (skill_id, path, content) VALUES ($1, $2, $3);

-- name: SkillDigestForUpdate :one
SELECT digest FROM assistant.skills WHERE id = $1 FOR UPDATE;

-- name: ReplaceSkill :execrows
UPDATE assistant.skills SET name = $2, description = $3, license = $4, compatibility = $5, allowed_tools = $6, network = $7,
    scripts = $8, digest = $9, size = $10, updated_by = $11, updated_at = $12, cpu_millis = $13, memory_mib = $14,
    timeout_seconds = $15, api = $16
WHERE id = $1;

-- name: DeleteSkillFiles :exec
DELETE FROM assistant.skill_files WHERE skill_id = $1;

-- name: ApproveSkill :execrows
UPDATE assistant.skills SET approved_digest = @digest, approved_by = $2, approved_at = $3
WHERE id = $1 AND digest = @digest;

-- name: DeleteSkill :execrows
DELETE FROM assistant.skills WHERE id = $1;

-- name: Skill :one
SELECT id, scope, owner_id, name, description, license, compatibility, allowed_tools, network, scripts, digest, size,
    approved_digest, approved_by, approved_at, created_by, created_at, updated_by, updated_at, source_connector_id, source_uri, cpu_millis, memory_mib, timeout_seconds, api
FROM assistant.skills WHERE id = $1;

-- name: SkillsOfScope :many
SELECT id, scope, owner_id, name, description, license, compatibility, allowed_tools, network, scripts, digest, size,
    approved_digest, approved_by, approved_at, created_by, created_at, updated_by, updated_at, source_connector_id, source_uri, cpu_millis, memory_mib, timeout_seconds, api
FROM assistant.skills WHERE scope = $1 ORDER BY name, id;

-- name: SkillsOfOwners :many
SELECT id, scope, owner_id, name, description, license, compatibility, allowed_tools, network, scripts, digest, size,
    approved_digest, approved_by, approved_at, created_by, created_at, updated_by, updated_at, source_connector_id, source_uri, cpu_millis, memory_mib, timeout_seconds, api
FROM assistant.skills WHERE scope = $1 AND owner_id = ANY(@owners::uuid[]) ORDER BY name, id;

-- name: ApprovedSkills :many
SELECT id, scope, owner_id, name, description, license, compatibility, allowed_tools, network, scripts, digest, size,
    approved_digest, approved_by, approved_at, created_by, created_at, updated_by, updated_at, source_connector_id, source_uri, cpu_millis, memory_mib, timeout_seconds, api
FROM assistant.skills
WHERE approved_digest = digest
    AND (scope = 'organization'
        OR (scope = 'channel' AND owner_id = sqlc.narg(channel_id)::uuid)
        OR (scope = 'person' AND owner_id = sqlc.narg(person_id)::uuid)
        OR (scope = 'assistant' AND owner_id = sqlc.narg(assistant_id)::uuid))
ORDER BY name, id;

-- name: SkillFiles :many
SELECT path, content FROM assistant.skill_files WHERE skill_id = $1 ORDER BY path COLLATE "C";

-- name: SkillOfSource :one
SELECT id, scope, owner_id, name, description, license, compatibility, allowed_tools, network, scripts, digest, size,
    approved_digest, approved_by, approved_at, created_by, created_at, updated_by, updated_at, source_connector_id, source_uri, cpu_millis, memory_mib, timeout_seconds, api
FROM assistant.skills WHERE source_connector_id = $1 AND source_uri = $2;

-- name: DeleteSkillsOfSource :many
DELETE FROM assistant.skills WHERE source_connector_id = $1
RETURNING id, scope, owner_id, name, description, license, compatibility, allowed_tools, network, scripts, digest, size,
    approved_digest, approved_by, approved_at, created_by, created_at, updated_by, updated_at, source_connector_id, source_uri, cpu_millis, memory_mib, timeout_seconds, api;
