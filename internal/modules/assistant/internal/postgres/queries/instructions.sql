-- name: OrganizationInstructions :one
SELECT instructions FROM assistant.organization_instructions;

-- name: SetOrganizationInstructions :exec
INSERT INTO assistant.organization_instructions (instructions, updated_by, updated_at) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET instructions = excluded.instructions, updated_by = excluded.updated_by, updated_at = excluded.updated_at;
