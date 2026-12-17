-- name: Workspace :one
SELECT name, default_language, time_zone, channel_creation, group_creation, invitations, emoji_creation, notify_all_members, edit_window_minutes,
       delete_window_minutes, max_upload_size, max_attachments, link_previews, encrypted_channels, service_account_creation, mcp_oauth, mcp_oauth_hosts, mcp_owner_reading,
       default_autonomy, autonomy_held, poll_options, poll_creation, logo_updated_at, updated_at
FROM identity.workspace;

-- name: WorkspaceForUpdate :one
SELECT name, default_language, time_zone, channel_creation, group_creation, invitations, emoji_creation, notify_all_members, edit_window_minutes,
       delete_window_minutes, max_upload_size, max_attachments, link_previews, encrypted_channels, service_account_creation, mcp_oauth, mcp_oauth_hosts, mcp_owner_reading,
       default_autonomy, autonomy_held, poll_options, poll_creation, logo_updated_at, updated_at
FROM identity.workspace FOR UPDATE;

-- name: UpdateWorkspace :exec
UPDATE identity.workspace
SET name = $1, default_language = $2, time_zone = $3, channel_creation = $4, invitations = $5, group_creation = $12, emoji_creation = $13,
    edit_window_minutes = $6, delete_window_minutes = $7, max_upload_size = $8, max_attachments = $9,
    notify_all_members = $10, updated_at = $11, link_previews = $14, encrypted_channels = $15, service_account_creation = $16,
    mcp_oauth = $17, mcp_oauth_hosts = $18, mcp_owner_reading = $19, default_autonomy = $20, autonomy_held = $21,
    poll_options = $22, poll_creation = $23
WHERE id;

-- name: WorkspaceLogo :one
SELECT logo, logo_updated_at FROM identity.workspace WHERE logo IS NOT NULL;

-- name: SetWorkspaceLogo :exec
UPDATE identity.workspace SET logo = $1, logo_updated_at = $2 WHERE id;

-- name: MembersAt :many
-- How many people had an enabled account at each instant.
SELECT t.at::timestamptz AS at,
       (SELECT count(*) FROM identity.users u
        WHERE u.kind = 'person' AND u.created_at < t.at
          AND (u.disabled_at IS NULL OR u.disabled_at >= t.at))::integer AS members
FROM unnest(@ats::timestamptz[]) AS t(at)
ORDER BY t.at;
