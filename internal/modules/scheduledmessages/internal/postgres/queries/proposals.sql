-- name: InsertProposal :exec
INSERT INTO scheduledmessages.proposals (id, user_id, owner_id, key_id, channel_id, thread_root_id, markdown, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: Proposal :one
-- Its owner decides on it, its account may read it back.
SELECT * FROM scheduledmessages.proposals WHERE id = sqlc.arg(id) AND (owner_id = sqlc.arg(user_id) OR user_id = sqlc.arg(user_id));

-- name: ProposalForUpdate :one
SELECT * FROM scheduledmessages.proposals WHERE id = sqlc.arg(id) AND (owner_id = sqlc.arg(user_id) OR user_id = sqlc.arg(user_id)) FOR UPDATE;

-- name: DeleteProposal :exec
DELETE FROM scheduledmessages.proposals WHERE id = $1;

-- name: ProposalsOf :many
-- The owner's proposals; channels, when set, keeps a key limited to them
-- to its own (ADR 0009). By creation; with continues, behind the
-- cursor's key.
SELECT *
FROM scheduledmessages.proposals
WHERE owner_id = sqlc.arg(owner_id)
  AND (sqlc.narg(channels)::uuid[] IS NULL OR channel_id = ANY(sqlc.narg(channels)::uuid[]))
  AND (NOT sqlc.arg(continues)::boolean OR (created_at, id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY created_at, id LIMIT sqlc.arg(row_limit);

-- name: CountProposals :one
SELECT count(*)::integer FROM scheduledmessages.proposals WHERE user_id = $1;

-- name: ClaimProposal :one
-- A send's hold on the owner's proposal for the lease, by the database's
-- clock, so instances agree when a hold lapsed; none while another send
-- holds it. A first claim gets the id it posts with (new_id) and whether
-- its text is the owner's edit; a retry, of a claim that lapsed
-- unsettled, keeps both, so it can ask chat whether that send posted.
WITH open AS (
    SELECT q.id, (q.message_id IS NOT NULL)::boolean AS retry FROM scheduledmessages.proposals AS q
    WHERE q.id = sqlc.arg(proposal_id)::uuid AND q.owner_id = sqlc.arg(owner_id)::uuid AND (q.claimed_until IS NULL OR q.claimed_until <= now())
    FOR UPDATE
)
UPDATE scheduledmessages.proposals AS p
SET message_id = coalesce(p.message_id, sqlc.arg(new_id)::uuid),
    edited = CASE WHEN p.message_id IS NULL THEN sqlc.arg(edited)::boolean ELSE p.edited END,
    claimed_until = now() + make_interval(secs => sqlc.arg(lease_seconds)::double precision)
FROM open WHERE p.id = open.id
RETURNING p.*, open.retry::boolean;

-- name: RenewProposalID :exec
-- A new id for a retry whose earlier send posted nothing.
UPDATE scheduledmessages.proposals SET message_id = sqlc.arg(new_id), edited = sqlc.arg(edited)
WHERE id = sqlc.arg(id) AND message_id = sqlc.arg(old_id);

-- name: ReleaseProposal :exec
-- The proposal waits again, for a send with a new id.
UPDATE scheduledmessages.proposals SET message_id = NULL, claimed_until = NULL, edited = false WHERE id = $1;

-- name: LapsedProposals :many
-- The proposals whose send ended without settling them, by the
-- database's clock, oldest first.
SELECT * FROM scheduledmessages.proposals
WHERE claimed_until <= now()
ORDER BY claimed_until, id LIMIT sqlc.arg(row_limit);

-- name: ProposalAccounts :many
-- The accounts that have proposals waiting.
SELECT DISTINCT user_id FROM scheduledmessages.proposals ORDER BY user_id;

-- name: DropProposals :many
-- The proposals made before before, and those of accounts.
DELETE FROM scheduledmessages.proposals
WHERE created_at < sqlc.arg(before)::timestamptz OR user_id = ANY(sqlc.arg(accounts)::uuid[])
RETURNING *;
