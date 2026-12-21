-- name: WorkflowRow :one
-- A workflow's own row; for one the upgrade copied from a webhook, that
-- webhook's row, which has the workflow's id and keeps its token and salt:
-- it comes first, so a row made for the workflow before the copy was
-- marked never takes its secret's place.
SELECT * FROM integrations.integrations
WHERE (kind = 'workflow' AND workflow_id = $1) OR (id = $1 AND copied_at IS NOT NULL)
ORDER BY copied_at IS NOT NULL DESC LIMIT 1;

-- name: WorkflowEndpoint :one
-- A copied outgoing webhook's or command's row is its workflow's
-- endpoint for its URL.
SELECT * FROM integrations.integrations
WHERE ((kind = 'endpoint' AND workflow_id = $1) OR (id = $1 AND copied_at IS NOT NULL AND kind IN ('outgoing', 'command'))) AND url = $2
ORDER BY copied_at IS NOT NULL DESC LIMIT 1;

-- name: WorkflowEndpoints :many
SELECT * FROM integrations.integrations
WHERE (kind = 'endpoint' AND workflow_id = $1) OR (id = $1 AND copied_at IS NOT NULL AND kind IN ('outgoing', 'command'))
ORDER BY url;

-- name: InsertWorkflowRow :execrows
-- Two calls of one workflow may make its row or an endpoint at once; the
-- first stays.
INSERT INTO integrations.integrations
    (id, kind, name, account_id, url, token_hash, secret_salt, privileged, created_by, created_at, workflow_id, generation)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT DO NOTHING;

-- name: RotateWorkflowSecret :execrows
-- Its endpoints sign with the secret of the workflow's own row.
UPDATE integrations.integrations SET generation = $2, secret_salt = $3
WHERE workflow_id = $1 AND kind = 'workflow';

-- name: DeleteWorkflowRows :execrows
-- A copied webhook's row goes with its workflow, so the release before
-- honors it no more after a rollback; its deliveries go with it. Only a
-- copy has a webhook's id, marked copied or not yet.
DELETE FROM integrations.integrations
WHERE (workflow_id = sqlc.arg(workflow_id)::uuid AND kind IN ('workflow', 'endpoint'))
    OR (id = sqlc.arg(workflow_id)::uuid AND kind IN ('incoming', 'outgoing', 'command'));

-- name: InsertReceived :exec
INSERT INTO integrations.received (id, workflow_id, body, created_at) VALUES ($1, $2, $3, $4);

-- name: Received :one
SELECT * FROM integrations.received WHERE id = $1;

-- name: DeleteReceived :exec
DELETE FROM integrations.received WHERE id = $1;

-- name: DeleteWorkflowReceived :exec
DELETE FROM integrations.received WHERE workflow_id = $1;

-- name: DeleteReceivedBefore :execrows
DELETE FROM integrations.received WHERE created_at < $1;

-- name: InsertCall :execrows
-- A step's job may run twice; its delivery's id is the step's effect id,
-- so it is queued once.
INSERT INTO integrations.deliveries
    (id, integration_id, status, attempts, next_attempt_at, created_at, updated_at, body)
VALUES ($1, $2, 'pending', 0, $3, $3, $3, $4)
ON CONFLICT (id) DO NOTHING;

-- name: DeliveryByID :one
SELECT * FROM integrations.deliveries WHERE id = $1;
