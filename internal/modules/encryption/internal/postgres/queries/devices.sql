-- name: InsertDevice :exec
INSERT INTO encryption.devices (id, user_id, name, signature_key, certificate, created_at) VALUES ($1, $2, $3, $4, $5, $6);

-- name: Device :one
SELECT * FROM encryption.devices WHERE id = $1;

-- name: DevicesOf :many
SELECT * FROM encryption.devices WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND revoked_at IS NULL ORDER BY id;

-- name: CountDevicesOf :one
SELECT count(*)::integer FROM encryption.devices WHERE user_id = $1;

-- name: RevokedDevicesOf :many
-- The devices of people their owner revoked with a signature.
SELECT * FROM encryption.devices WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND revocation IS NOT NULL ORDER BY id;

-- name: RevokeDevice :exec
UPDATE encryption.devices SET revoked_at = $2, revocation = $3 WHERE id = $1 AND revoked_at IS NULL;

-- name: DevicesByID :many
SELECT * FROM encryption.devices WHERE id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id;

-- name: ForgetDevicesOf :many
-- An erased person's devices: revoked and nameless; their seats stay
-- until the groups' members commit them out.
UPDATE encryption.devices SET revoked_at = coalesce(revoked_at, $2), name = '' WHERE user_id = $1 RETURNING id;

-- name: DeleteKeyPackagesOf :exec
DELETE FROM encryption.key_packages WHERE device_id = ANY(sqlc.arg(device_ids)::uuid[]);

-- name: DeleteWelcomesOf :exec
DELETE FROM encryption.welcomes WHERE device_id = ANY(sqlc.arg(device_ids)::uuid[]);

-- name: AddKeyPackage :exec
INSERT INTO encryption.key_packages (id, device_id, data, last_resort, created_at) VALUES ($1, $2, $3, $4, $5);

-- name: DeleteLastResort :exec
DELETE FROM encryption.key_packages WHERE device_id = $1 AND last_resort;

-- name: CountKeyPackages :one
SELECT count(*)::integer FROM encryption.key_packages WHERE device_id = $1 AND NOT last_resort;

-- name: ClaimOneTimeKeyPackage :many
-- Takes the oldest one handed out once; none when a claim at the same
-- time took it first.
DELETE FROM encryption.key_packages
WHERE id = (
  SELECT k.id FROM encryption.key_packages k WHERE k.device_id = $1 AND NOT k.last_resort
  ORDER BY k.id LIMIT 1
)
RETURNING data;

-- name: LastResortKeyPackage :many
SELECT data FROM encryption.key_packages WHERE device_id = $1 AND last_resort;

-- name: GroupsOf :many
SELECT DISTINCT s.channel_id FROM encryption.seats s JOIN encryption.devices d ON d.id = s.device_id
WHERE d.user_id = $1 ORDER BY s.channel_id;

-- name: RevokeDevicesOf :many
-- A reset of a person's keys revokes every device the old identity key
-- certified.
UPDATE encryption.devices SET revoked_at = $2 WHERE user_id = $1 AND revoked_at IS NULL RETURNING id;
