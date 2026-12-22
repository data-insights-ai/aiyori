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
-- The first record of a deletion keeps what the parts read then.
INSERT INTO compliance.erasures (user_id, requested_at, kept, visitor) VALUES ($1, $2, $3, $4) ON CONFLICT (user_id) DO NOTHING;

-- name: PendingErasures :many
SELECT user_id, kept, visitor, requested_at FROM compliance.erasures ORDER BY requested_at, user_id;

-- name: FinishErasure :exec
DELETE FROM compliance.erasures WHERE user_id = $1;
