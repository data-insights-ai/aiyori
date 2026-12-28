
-- name: LockRulesShared :exec
-- One of the rules' advisory locks (invocations.RuleLock), shared, as an
-- invocation reads the rules.
SELECT pg_advisory_xact_lock_shared(hashtextextended(sqlc.arg(key)::text, 0));

-- name: LockRulesExclusive :exec
-- One of the rules' advisory locks, exclusive, as a revocation changes
-- them and ends the handles they gave; or the lock of the steps that ask
-- an agent (LockStepCalls).
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(key)::text, 0));

-- name: SetWorkspace :exec
INSERT INTO invocations.settings (id, mention_without_membership, updated_at) VALUES (true, sqlc.arg(on_), sqlc.arg(at))
ON CONFLICT (id) DO UPDATE SET mention_without_membership = EXCLUDED.mention_without_membership, updated_at = EXCLUDED.updated_at;

-- name: TurnOff :exec
-- A conversation switched off stays as its first switcher left it.
INSERT INTO invocations.switches (channel_id, off_by, off_at) VALUES ($1, $2, $3)
ON CONFLICT (channel_id) DO NOTHING;

-- name: TurnOn :execrows
DELETE FROM invocations.switches WHERE channel_id = sqlc.arg(channel);

-- name: PutPolicy :exec
INSERT INTO invocations.policies (channel_id, agent_id, grant_reach, grant_documents, set_by, set_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (channel_id, agent_id) DO UPDATE SET grant_reach = EXCLUDED.grant_reach,
    grant_documents = EXCLUDED.grant_documents, set_by = EXCLUDED.set_by, set_at = EXCLUDED.set_at;

-- name: RemovePolicy :execrows
DELETE FROM invocations.policies WHERE channel_id = sqlc.arg(channel) AND agent_id = sqlc.arg(agent);

-- name: PoliciesIn :many
SELECT * FROM invocations.policies WHERE channel_id = sqlc.arg(channel) ORDER BY set_at, agent_id;

-- name: GiveYes :exec
-- A second yes keeps the first.
INSERT INTO invocations.consents (channel_id, agent_id, member_id, said_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (channel_id, agent_id, member_id) DO NOTHING;

-- name: Withdraw :execrows
-- A yes a hold keeps after its member's erasure is no yes any more and is
-- not the member's to withdraw.
DELETE FROM invocations.consents
WHERE channel_id = sqlc.arg(channel) AND agent_id = sqlc.arg(agent) AND member_id = sqlc.arg(member) AND erased_at IS NULL;

-- name: ConsentsIn :many
SELECT * FROM invocations.consents WHERE channel_id = sqlc.arg(channel) ORDER BY said_at, agent_id, member_id;

-- name: NoticeOf :many
SELECT * FROM invocations.notices WHERE person_id = sqlc.arg(person) AND agent_id = sqlc.arg(agent);

-- name: PutNotice :exec
INSERT INTO invocations.notices (person_id, agent_id, host, shown_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (person_id, agent_id) DO UPDATE SET host = EXCLUDED.host, shown_at = EXCLUDED.shown_at;

-- name: PutOptIn :exec
INSERT INTO invocations.envelopes (agent_id, version, askers, opted_in_by, opted_in_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (agent_id) DO UPDATE SET version = EXCLUDED.version, askers = EXCLUDED.askers,
    opted_in_by = EXCLUDED.opted_in_by, opted_in_at = EXCLUDED.opted_in_at;

-- name: OptOut :execrows
DELETE FROM invocations.envelopes WHERE agent_id = sqlc.arg(agent);

-- name: Log :many
-- The newest first, after the cursor's row; every agent's without a list
-- of agents, every conversation's without one.
SELECT * FROM invocations.invocations i
WHERE (NOT sqlc.arg(by_agents)::boolean OR i.agent_id = ANY(sqlc.arg(agents)::uuid[]))
    AND (sqlc.narg(channel)::uuid IS NULL OR i.channel_id = sqlc.narg(channel)::uuid)
    AND (sqlc.narg(after)::uuid IS NULL OR (i.created_at, i.id) < (
        SELECT a.created_at, a.id FROM invocations.invocations a WHERE a.id = sqlc.narg(after)::uuid))
ORDER BY i.created_at DESC, i.id DESC
LIMIT sqlc.arg(max);
