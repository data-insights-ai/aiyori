-- name: ChannelPosters :many
-- A channel's posters, in the order they were named.
SELECT poster_id, kind FROM chat.channel_posters WHERE channel_id = $1 ORDER BY added_at, poster_id;

-- name: KeepChannelPosters :exec
-- Drops the channel's posters that are not among keep.
DELETE FROM chat.channel_posters WHERE channel_id = $1 AND NOT poster_id = ANY(sqlc.arg(keep)::uuid[]);

-- name: AddChannelPoster :exec
INSERT INTO chat.channel_posters (channel_id, poster_id, kind, added_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (channel_id, poster_id) DO NOTHING;

-- name: ForgetPoster :many
-- Drops an account or a group from every poster list, when the account's
-- personal data is erased or the group is deleted; returns the channels.
DELETE FROM chat.channel_posters WHERE poster_id = $1 AND kind = $2 RETURNING channel_id;

-- name: PosterChannelsOf :many
-- The channels whose poster list names the account, for its export.
SELECT channel_id, added_at FROM chat.channel_posters WHERE poster_id = $1 AND kind = 'account' ORDER BY added_at, channel_id;
