-- name: AdmitGuest :exec
-- A guest's access from its invitation; a second invitation it accepts
-- (a passkey for a lost device) sets its end anew.
INSERT INTO identity.guests (user_id, expires_at, invited_by, created_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id) DO UPDATE SET expires_at = EXCLUDED.expires_at, invited_by = EXCLUDED.invited_by;

-- name: GuestsOf :many
SELECT * FROM identity.guests WHERE user_id = ANY(@ids::uuid[]);

-- name: GuestTermsOf :many
-- GuestsOf for the work role, which reads only when a guest's term ends.
SELECT user_id, expires_at FROM identity.guests WHERE user_id = ANY(@ids::uuid[]);

-- name: SetGuestExpiry :execrows
UPDATE identity.guests SET expires_at = $2 WHERE user_id = $1;

-- name: DeleteGuest :exec
-- A guest made a member keeps no end of its access.
DELETE FROM identity.guests WHERE user_id = $1;

-- name: ExpiredGuests :many
-- The enabled guests whose access has ended at the given time.
SELECT g.user_id FROM identity.guests g
JOIN identity.users u ON u.id = g.user_id
WHERE g.expires_at <= $1 AND u.role = 'guest' AND u.disabled_at IS NULL AND u.deleted_at IS NULL
ORDER BY g.expires_at, g.user_id
LIMIT 100;

-- name: GuestChannels :one
-- The channels of the invitation a guest accepted last: chat adds the
-- memberships from them (guest.admitted).
SELECT channel_ids FROM identity.invites
WHERE accepted_by = $1 AND role = 'guest'
ORDER BY accepted_at DESC
LIMIT 1;
