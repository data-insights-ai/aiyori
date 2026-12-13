-- name: InsertSkillProposal :exec
INSERT INTO assistant.skill_proposals (id, skill_id, scope, owner_id, name, base_digest, digest, size, reason, assistant_id,
    requested_by, run_id, recipients, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: InsertSkillProposalFile :exec
INSERT INTO assistant.skill_proposal_files (proposal_id, path, content) VALUES ($1, $2, $3);

-- name: PendingSkillProposals :one
SELECT count(*) FROM assistant.skill_proposals
WHERE (sqlc.narg(skill_id)::uuid IS NOT NULL AND skill_id = sqlc.narg(skill_id)::uuid)
    OR (sqlc.narg(skill_id)::uuid IS NULL AND skill_id IS NULL AND scope = @scope AND owner_id IS NOT DISTINCT FROM sqlc.narg(owner_id)::uuid);

-- name: SkillProposal :one
SELECT id, skill_id, scope, owner_id, name, base_digest, digest, size, reason, assistant_id, requested_by, run_id, recipients, created_at
FROM assistant.skill_proposals WHERE id = $1;

-- name: SkillProposalsFor :many
SELECT id, skill_id, scope, owner_id, name, base_digest, digest, size, reason, assistant_id, requested_by, run_id, recipients, created_at
FROM assistant.skill_proposals
WHERE recipients @> ARRAY[@person::uuid] OR (@admin::boolean AND scope <> 'person')
ORDER BY created_at DESC, id DESC LIMIT @max;

-- name: SkillProposalsOfPerson :many
SELECT id, skill_id, scope, owner_id, name, base_digest, digest, size, reason, assistant_id, requested_by, run_id, recipients, created_at
FROM assistant.skill_proposals
WHERE requested_by = @person::uuid OR (scope = 'person' AND owner_id = @person::uuid)
ORDER BY created_at, id;

-- name: SkillProposalFiles :many
SELECT path, content FROM assistant.skill_proposal_files WHERE proposal_id = $1 ORDER BY path COLLATE "C";

-- name: DeleteSkillProposal :many
DELETE FROM assistant.skill_proposals WHERE id = $1 RETURNING id, recipients;

-- name: DeleteSkillProposalsOfSkills :many
DELETE FROM assistant.skill_proposals WHERE skill_id = ANY(@skills::uuid[]) RETURNING id, recipients;

-- name: DeleteSkillProposalsOfPerson :many
DELETE FROM assistant.skill_proposals
WHERE requested_by = @person::uuid OR (scope = 'person' AND owner_id = @person::uuid)
RETURNING id, recipients;
