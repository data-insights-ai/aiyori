-- name: PreferencesOf :one
SELECT * FROM identity.preferences WHERE user_id = $1;

-- name: UpdatePreferences :one
-- Inserts the defaults with the change applied, or sets each field the
-- change names on the row that is there, so concurrent changes to
-- different fields both hold.
INSERT INTO identity.preferences AS p (user_id, theme, density, language, time_format, send_key, link_previews, unread_section, join_leave, preview_my_links, updated_at)
VALUES (@user_id, @theme, @density, @language, @time_format, @send_key, @link_previews, @unread_section, @join_leave, @preview_my_links, @updated_at)
ON CONFLICT (user_id) DO UPDATE SET
    theme       = COALESCE(sqlc.narg('set_theme'), p.theme),
    density     = COALESCE(sqlc.narg('set_density'), p.density),
    language    = COALESCE(sqlc.narg('set_language'), p.language),
    time_format = COALESCE(sqlc.narg('set_time_format'), p.time_format),
    send_key    = COALESCE(sqlc.narg('set_send_key'), p.send_key),
    link_previews  = COALESCE(sqlc.narg('set_link_previews'), p.link_previews),
    unread_section = COALESCE(sqlc.narg('set_unread_section'), p.unread_section),
    join_leave     = COALESCE(sqlc.narg('set_join_leave'), p.join_leave),
    preview_my_links = COALESCE(sqlc.narg('set_preview_my_links'), p.preview_my_links),
    updated_at  = @updated_at
RETURNING *;
