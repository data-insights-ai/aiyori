-- A person's export reads their messages in full (bounded by
-- MaxScheduled), and deleting the account deletes them
-- (docs/adr/0016-retention-and-personal-data.md).

-- name: AllScheduledOf :many
SELECT * FROM scheduledmessages.messages WHERE user_id = $1 ORDER BY id;

-- name: DeleteScheduledOf :exec
DELETE FROM scheduledmessages.messages WHERE user_id = $1;

-- name: CountScheduledOf :one
-- channels, when set, counts only a key's channels (ADR 0009).
SELECT count(*)::integer AS scheduled, (count(*) FILTER (WHERE state = 'failed'))::integer AS failed
FROM scheduledmessages.messages
WHERE user_id = sqlc.arg(user_id) AND (sqlc.narg(channels)::uuid[] IS NULL OR channel_id = ANY(sqlc.narg(channels)::uuid[]));

-- name: AllProposalsFor :many
-- The proposals waiting for a person (bounded by MaxProposals per
-- account), for their export.
SELECT * FROM scheduledmessages.proposals WHERE owner_id = $1 ORDER BY id;

-- name: DeleteProposalsOf :exec
-- Those waiting for the person and those they made as an account.
DELETE FROM scheduledmessages.proposals WHERE owner_id = $1 OR user_id = $1;
