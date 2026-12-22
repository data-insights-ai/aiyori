-- name: ProfileOf :one
SELECT * FROM identity.profiles WHERE user_id = $1;

-- name: ProfilesOf :many
SELECT * FROM identity.profiles WHERE user_id = ANY(@ids::uuid[]);

-- name: ChangeProfile :exec
-- Writes the fields given (NULL leaves one as it is), so two changes at
-- once both hold.
INSERT INTO identity.profiles AS p (user_id, title, pronouns, time_zone, time_zone_hidden, phone, email_visible, updated_at)
VALUES (
    @user_id, coalesce(sqlc.narg(title)::text, ''), coalesce(sqlc.narg(pronouns)::text, ''),
    coalesce(sqlc.narg(time_zone)::text, ''), coalesce(sqlc.narg(time_zone_hidden)::boolean, false), coalesce(sqlc.narg(phone)::text, ''),
    coalesce(sqlc.narg(email_visible)::boolean, false), @updated_at
)
ON CONFLICT (user_id) DO UPDATE SET
    title = coalesce(sqlc.narg(title)::text, p.title),
    pronouns = coalesce(sqlc.narg(pronouns)::text, p.pronouns),
    time_zone = coalesce(sqlc.narg(time_zone)::text, p.time_zone),
    time_zone_hidden = coalesce(sqlc.narg(time_zone_hidden)::boolean, p.time_zone_hidden),
    phone = coalesce(sqlc.narg(phone)::text, p.phone),
    email_visible = coalesce(sqlc.narg(email_visible)::boolean, p.email_visible),
    updated_at = excluded.updated_at;

-- name: SetAvatar :exec
-- Sets the version of the picture shown: an upload's.
INSERT INTO identity.profiles (user_id, avatar_version, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO UPDATE SET avatar_version = excluded.avatar_version, updated_at = excluded.updated_at;

-- name: SetSignOnAvatar :one
-- Stores a sign-on picture; it is shown, under its version, unless an
-- upload is. Returns whether it is shown.
INSERT INTO identity.profiles AS p (user_id, avatar_version, avatar_picture, avatar_picture_version, updated_at)
VALUES (@user_id, @avatar_version, @avatar_picture, @avatar_version, @updated_at)
ON CONFLICT (user_id) DO UPDATE SET
    avatar_picture = excluded.avatar_picture,
    avatar_picture_version = excluded.avatar_picture_version,
    avatar_version = CASE
        WHEN p.avatar_version IS NULL OR p.avatar_version = p.avatar_picture_version THEN excluded.avatar_version
        ELSE p.avatar_version END,
    updated_at = excluded.updated_at
RETURNING avatar_version = avatar_picture_version;

-- name: RemoveAvatar :one
-- Removes the picture shown: an upload, after which the sign-on picture,
-- if stored, is shown under its version again; else the sign-on picture.
-- Returns whether it removed an upload; no row when none is shown.
WITH shown AS (
    SELECT user_id AS id, avatar_version IS DISTINCT FROM avatar_picture_version AS uploaded
    FROM identity.profiles WHERE identity.profiles.user_id = @user_id AND avatar_version IS NOT NULL FOR UPDATE
)
UPDATE identity.profiles AS p SET
    avatar_version = CASE WHEN shown.uploaded THEN p.avatar_picture_version END,
    avatar_picture = CASE WHEN shown.uploaded THEN p.avatar_picture END,
    avatar_picture_version = CASE WHEN shown.uploaded THEN p.avatar_picture_version END,
    updated_at = @updated_at
FROM shown WHERE p.user_id = shown.id
RETURNING shown.uploaded;

-- name: SetDisplayName :execrows
UPDATE identity.users SET display_name = $2 WHERE id = $1 AND deleted_at IS NULL;
