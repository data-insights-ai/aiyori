-- name: SettingsOf :many
SELECT * FROM notify.settings WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: KeywordSettings :many
-- The settings of everyone who has keywords, by settings_keywords: few
-- people set any, so a message costs them, not its conversation's members.
SELECT * FROM notify.settings WHERE keywords <> '{}' ORDER BY user_id;

-- name: KeywordHolders :one
-- How many people have keywords, counted no further than most.
SELECT count(*) FROM (SELECT 1 FROM notify.settings WHERE keywords <> '{}' LIMIT sqlc.arg(most)) s;

-- name: PushAllCandidates :many
-- Everyone whose push level for the conversation may be all, by
-- settings_push_all and channel_settings_push_all: their own push level,
-- else level, is all, or their override's for the conversation is. Few
-- choose all, so a message costs them, not its conversation's members.
SELECT user_id FROM notify.settings WHERE push_level = 'all' OR (push_level IS NULL AND level = 'all')
UNION
SELECT user_id FROM notify.channel_settings
WHERE channel_id = $1 AND (push_level = 'all' OR (push_level IS NULL AND level = 'all'))
ORDER BY user_id;

-- name: PushAllCandidateCount :one
-- How many PushAllCandidates lists, counted no further than most.
SELECT count(*) FROM (
    SELECT user_id FROM notify.settings WHERE push_level = 'all' OR (push_level IS NULL AND level = 'all')
    UNION
    SELECT user_id FROM notify.channel_settings
    WHERE channel_id = sqlc.arg(channel_id) AND (push_level = 'all' OR (push_level IS NULL AND level = 'all'))
    LIMIT sqlc.arg(most)
) s;

-- name: SaveSettings :exec
INSERT INTO notify.settings (user_id, level, keywords, time_zone, schedule_enabled, schedule, dnd_until, appear_offline, updated_at, push_level, sound, reactions, assistant_reactions)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (user_id) DO UPDATE SET
    level = excluded.level, keywords = excluded.keywords, time_zone = excluded.time_zone,
    schedule_enabled = excluded.schedule_enabled, schedule = excluded.schedule,
    dnd_until = excluded.dnd_until, appear_offline = excluded.appear_offline, updated_at = excluded.updated_at,
    push_level = excluded.push_level, sound = excluded.sound, reactions = excluded.reactions,
    assistant_reactions = excluded.assistant_reactions;

-- name: SettingsChangingBetween :many
-- Who may have turned do not disturb on or off in (since, until]: everyone
-- with notification hours, and whose own pause ran out then.
SELECT * FROM notify.settings
WHERE schedule_enabled OR (dnd_until > sqlc.arg(since)::timestamptz AND dnd_until <= sqlc.arg(until)::timestamptz);

-- name: ChannelSettingsOfUser :many
SELECT * FROM notify.channel_settings WHERE user_id = $1 ORDER BY channel_id;

-- name: ChannelSettingsOf :many
SELECT * FROM notify.channel_settings
WHERE channel_id = $1 AND user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: SaveChannelSettings :exec
INSERT INTO notify.channel_settings (user_id, channel_id, level, muted, push_level, ignore_broadcasts)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id, channel_id) DO UPDATE SET level = excluded.level, muted = excluded.muted,
    push_level = excluded.push_level, ignore_broadcasts = excluded.ignore_broadcasts;

-- name: DeleteChannelSettings :exec
DELETE FROM notify.channel_settings WHERE user_id = $1 AND channel_id = $2;

-- name: AddDefaultSettings :exec
-- A person's row before their first change, so the change can lock it.
INSERT INTO notify.settings (user_id, level, keywords, time_zone, schedule_enabled, schedule, dnd_until, appear_offline, updated_at, push_level, sound, reactions, assistant_reactions)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (user_id) DO NOTHING;

-- name: SettingsForUpdate :one
SELECT * FROM notify.settings WHERE user_id = $1 FOR UPDATE;

-- name: DeleteSettingsOf :exec
DELETE FROM notify.settings WHERE user_id = $1;

-- name: DeleteChannelSettingsOf :exec
DELETE FROM notify.channel_settings WHERE user_id = $1;
