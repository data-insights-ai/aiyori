-- name: InsertPasskey :exec
INSERT INTO identity.passkeys (id, user_id, credential_id, credential, name, created_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: PasskeysOfUser :many
SELECT * FROM identity.passkeys WHERE user_id = $1 ORDER BY created_at, id;

-- name: UpdatePasskeyUse :execrows
UPDATE identity.passkeys SET credential = $2, last_used_at = $3 WHERE credential_id = $1;

-- name: DeletePasskey :execrows
DELETE FROM identity.passkeys WHERE id = $1 AND user_id = $2;

-- name: LockPasskey :one
-- Removing a passkey: a sign-in with it that is still running (it updates
-- the row) commits first, so its session is ended with the others; one
-- that starts later finds the row gone.
SELECT id FROM identity.passkeys WHERE id = $1 AND user_id = $2 FOR UPDATE;
