-- name: InsertRejection :exec
-- A second rejection of one proposal keeps the first.
INSERT INTO memory.rejected_proposals (entry_id, workflow_run, channel_id, rejected_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (entry_id) DO NOTHING;

-- name: Rejection :one
SELECT * FROM memory.rejected_proposals WHERE entry_id = $1;

-- name: ForgetRejections :exec
DELETE FROM memory.rejected_proposals WHERE rejected_at < $1;
