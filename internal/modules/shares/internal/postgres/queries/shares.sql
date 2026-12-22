-- name: InsertShare :exec
INSERT INTO shares.shares (id, channel_id, state, account_id, code_hash, expires_at, secret_salt, sealed_secret,
    peer_url, peer_share_id, peer_name, peer_protocol_version, created_by, created_at, connected_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15);

-- name: ShareByID :one
SELECT * FROM shares.shares WHERE id = $1;

-- name: ShareOfChannel :one
SELECT * FROM shares.shares WHERE channel_id = $1;

-- name: Shares :many
SELECT * FROM shares.shares ORDER BY id;

-- name: ActivateShare :execrows
-- The other side connected with the code: the code is spent.
UPDATE shares.shares
SET state = 'active', account_id = $2, peer_url = $3, peer_share_id = $4, peer_name = $5, connected_at = $6,
    peer_protocol_version = $7, code_hash = NULL, expires_at = NULL
WHERE id = $1 AND state = 'invited';

-- name: RaisePeerProtocolVersion :exec
-- The other side answered an event with a newer protocolVersion: what
-- waited for its update is due now.
WITH raised AS (
    UPDATE shares.shares s SET peer_protocol_version = sqlc.arg(version)
    WHERE s.id = sqlc.arg(share_id) AND COALESCE(s.peer_protocol_version, 1) < sqlc.arg(version)
    RETURNING s.id AS raised_id
)
UPDATE shares.deliveries SET next_attempt_at = sqlc.arg(now)
WHERE share_id IN (SELECT raised_id FROM raised) AND status = 'pending' AND error = sqlc.arg(waiting);

-- name: DeleteShare :execrows
DELETE FROM shares.shares WHERE id = $1;

-- name: QueueShareDelivery :exec
-- A change while one is pending makes that one due now, which also ends
-- a lease in flight: the newest state is sent once more.
INSERT INTO shares.deliveries (id, share_id, kind, subject_id, status, next_attempt_at, created_at, updated_at)
VALUES ($1, $2, $3, $4, 'pending', $5, $5, $5)
ON CONFLICT (share_id, kind, subject_id) WHERE status = 'pending'
DO UPDATE SET next_attempt_at = EXCLUDED.next_attempt_at, updated_at = EXCLUDED.updated_at;

-- name: ClaimShareDelivery :one
-- The lease drops the mark of waiting for an update, so a rise of the
-- other side's version does not wake a delivery in flight.
UPDATE shares.deliveries u
SET next_attempt_at = sqlc.arg(lease_until), attempts = u.attempts + 1, error = NULLIF(u.error, sqlc.arg(waiting))
WHERE id = (
    SELECT d.id FROM shares.deliveries d
    WHERE d.status = 'pending' AND d.next_attempt_at <= sqlc.arg(now)
    ORDER BY d.next_attempt_at, d.id LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: FinishShareDelivery :execrows
UPDATE shares.deliveries
SET status = sqlc.arg(status), attempts = sqlc.arg(attempts), status_code = sqlc.arg(status_code), error = sqlc.arg(error),
    next_attempt_at = sqlc.narg(next_attempt_at), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND status = 'pending' AND next_attempt_at = sqlc.arg(lease);

-- name: ShareDeliveryCounts :one
-- How many deliveries of the share failed for good in the log, and how
-- many wait for the other side to update, so its managers see both.
SELECT count(*) FILTER (WHERE status = 'failed')::integer AS failed,
    count(*) FILTER (WHERE status = 'pending' AND error = sqlc.arg(waiting))::integer AS waiting
FROM shares.deliveries WHERE share_id = sqlc.arg(share_id);

-- name: ShareMessageSent :one
SELECT EXISTS (
    SELECT 1 FROM shares.deliveries WHERE share_id = $1 AND kind = 'message' AND subject_id = $2 AND status = 'delivered'
);

-- name: DeleteShareDeliveriesBefore :execrows
-- Except the messages the other side took although they are older than the
-- share: only the log tells that their deletion has to reach it. A
-- message's age is the time in its id (UUIDv7, its first 48 bits).
DELETE FROM shares.deliveries d
WHERE d.status <> 'pending' AND d.created_at < sqlc.arg(before)
    AND NOT (d.kind = 'message' AND d.status = 'delivered' AND EXISTS (
        SELECT 1 FROM shares.shares s
        WHERE s.id = d.share_id
            AND ('x' || left(replace(d.subject_id::text, '-', ''), 12))::bit(48)::bigint < floor(extract(epoch FROM s.connected_at) * 1000)
    ));

-- name: ShareDeliveryExists :one
SELECT EXISTS (SELECT 1 FROM shares.deliveries WHERE id = $1);

-- name: InsertShareReceipt :execrows
-- An event id the other side sent; a second time it inserts nothing.
INSERT INTO shares.receipts (share_id, event_id, received_at) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: DeleteShareReceiptsBefore :execrows
DELETE FROM shares.receipts WHERE received_at < $1;
