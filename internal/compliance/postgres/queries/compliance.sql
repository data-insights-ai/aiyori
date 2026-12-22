-- name: Policy :one
SELECT * FROM compliance.policy;

-- name: SavePolicy :exec
INSERT INTO compliance.policy (id, message_days, notification_read_days, notification_days, updated_at)
VALUES (true, $1, $2, $3, $4)
ON CONFLICT (id) DO UPDATE SET message_days = $1, notification_read_days = $2, notification_days = $3, updated_at = $4;

-- name: ChannelPolicies :many
SELECT * FROM compliance.channel_policies ORDER BY channel_id;

-- name: ChannelPolicy :one
SELECT * FROM compliance.channel_policies WHERE channel_id = $1;

-- name: SaveChannelPolicy :exec
INSERT INTO compliance.channel_policies (channel_id, message_days, updated_at) VALUES ($1, $2, $3)
ON CONFLICT (channel_id) DO UPDATE SET message_days = $2, updated_at = $3;

-- name: DeleteChannelPolicy :exec
DELETE FROM compliance.channel_policies WHERE channel_id = $1;

-- name: AddErasure :exec
-- A second request renews who asked and when, until the deletion is
-- audited; what the parts read first stays.
INSERT INTO compliance.erasures (user_id, requested_at, kept, visitor, requested_by, requested_key) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id) DO UPDATE
SET requested_at = excluded.requested_at, requested_by = excluded.requested_by, requested_key = excluded.requested_key
WHERE erasures.audited_at IS NULL;

-- name: PendingErasures :many
SELECT user_id, kept, visitor, requested_at, requested_by, requested_key FROM compliance.erasures ORDER BY requested_at, user_id;

-- name: ErasureAudited :one
-- Held until the transaction ends, so of two who audit it one waits.
SELECT (audited_at IS NOT NULL)::boolean FROM compliance.erasures WHERE user_id = $1 FOR UPDATE;

-- name: MarkErasureAudited :one
UPDATE compliance.erasures SET audited_at = $2 WHERE user_id = $1 AND audited_at IS NULL
RETURNING requested_by, requested_key, requested_at;

-- name: DropErasure :execrows
-- Only the record of the request that was read, not one that renewed it.
DELETE FROM compliance.erasures WHERE user_id = $1 AND requested_at = $2;

-- name: FinishErasure :exec
DELETE FROM compliance.erasures WHERE user_id = $1;
