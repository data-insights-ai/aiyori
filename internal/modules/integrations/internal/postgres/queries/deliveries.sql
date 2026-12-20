-- name: InsertDelivery :execrows
-- An outbox event may come twice; a message is delivered once per webhook.
INSERT INTO integrations.deliveries
    (id, integration_id, channel_id, message_id, status, attempts, status_code, error, next_attempt_at, created_at, updated_at, invocation_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10, $11)
ON CONFLICT (integration_id, message_id) WHERE message_id IS NOT NULL DO NOTHING;

-- name: ClaimDueDeliveries :many
-- Takes due deliveries, counts an attempt and leases them until
-- lease_until, so another node, or this one after a crash, takes them
-- again only once the lease ran out; a crash counts as an attempt. None
-- of the busy integrations, whose attempt this node runs: one slow
-- receiver holds one of the worker's lanes, never all.
UPDATE integrations.deliveries SET next_attempt_at = sqlc.arg(lease_until), attempts = attempts + 1
WHERE id IN (
    SELECT d.id FROM integrations.deliveries d
    WHERE d.status = 'pending' AND d.next_attempt_at <= sqlc.arg(now)
      AND NOT (d.integration_id = ANY(coalesce(sqlc.arg(busy)::uuid[], '{}')))
    ORDER BY d.next_attempt_at LIMIT sqlc.arg(max_rows)
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: FinishDelivery :execrows
-- Only under the lease this worker holds: when it ran out and another
-- worker claimed the delivery, that worker's outcome counts.
UPDATE integrations.deliveries
-- attempts is the outcome's: a delivery a receiver's pause held back
-- gives back the attempt its claim counted (egress.Outcome).
SET status = sqlc.arg(status), attempts = sqlc.arg(attempts), status_code = sqlc.arg(status_code), error = sqlc.arg(error),
    next_attempt_at = sqlc.narg(next_attempt_at), updated_at = sqlc.arg(updated_at),
    -- A call keeps the answer it got, for the step that waits on it.
    answer = coalesce(sqlc.narg(answer), answer)
WHERE id = sqlc.arg(id) AND status = 'pending' AND next_attempt_at = sqlc.arg(lease);

-- name: PendingDeliveries :one
SELECT count(*) FROM integrations.deliveries WHERE integration_id = $1 AND status = 'pending';

-- name: DeliveryExists :one
SELECT EXISTS (SELECT 1 FROM integrations.deliveries WHERE id = $1);

-- name: DeliveriesOf :many
-- The log, newest first, older than the cursor id.
SELECT * FROM integrations.deliveries WHERE integration_id = $1 AND id < $2 ORDER BY id DESC LIMIT $3;

-- name: DeleteDeliveriesBefore :execrows
DELETE FROM integrations.deliveries WHERE created_at < $1 AND status <> 'pending';

-- name: InsertAnswerDelivery :execrows
-- An outbox event may come twice; an answer is delivered once.
INSERT INTO integrations.deliveries
    (id, integration_id, channel_id, answer_message_id, answered_by, status, attempts, next_attempt_at, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, 'pending', 0, $6, $6, $6)
ON CONFLICT (integration_id, answer_message_id, answered_by) WHERE answered_by IS NOT NULL DO NOTHING;
