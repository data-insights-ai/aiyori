-- name: Group :one
SELECT * FROM encryption.groups WHERE channel_id = $1;

-- name: GroupForUpdate :one
-- Commits of one group wait for each other here, so one per epoch wins.
SELECT * FROM encryption.groups WHERE channel_id = $1 FOR UPDATE;

-- name: GroupForShare :one
-- A message admitted in the current epoch holds the group until it is
-- stored, so no commit moves the group on meanwhile.
SELECT * FROM encryption.groups WHERE channel_id = $1 FOR SHARE;

-- name: InsertGroup :exec
INSERT INTO encryption.groups (channel_id, generation, epoch, group_info, initial_group_info, started_by, started_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: SetGroup :exec
UPDATE encryption.groups
SET generation = $2, epoch = $3, group_info = $4, initial_group_info = $5, started_by = $6, started_at = $7, updated_at = $8
WHERE channel_id = $1;

-- name: Seats :many
SELECT s.device_id, d.user_id, (d.revoked_at IS NOT NULL)::boolean AS revoked
FROM encryption.seats s JOIN encryption.devices d ON d.id = s.device_id
WHERE s.channel_id = $1 ORDER BY s.device_id;

-- name: AddSeat :exec
INSERT INTO encryption.seats (channel_id, device_id) VALUES ($1, $2);

-- name: RemoveSeats :exec
DELETE FROM encryption.seats WHERE channel_id = $1 AND device_id = ANY(sqlc.arg(device_ids)::uuid[]);

-- name: InsertCommit :exec
INSERT INTO encryption.commits (channel_id, generation, epoch, user_id, device_id, data, group_info, added, removed, external, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: CommitsSince :many
-- A page of at most row_limit commits and max_bytes of what they carry,
-- but always the first, so a reader gets on. The lengths come from the
-- rows without reading the stored bytes.
SELECT c.* FROM encryption.commits c JOIN (
    SELECT p.epoch, row_number() OVER (ORDER BY p.epoch) AS place, sum(p.size) OVER (ORDER BY p.epoch) AS bytes
    FROM (SELECT o.epoch, octet_length(o.data)::bigint + octet_length(o.group_info) AS size FROM encryption.commits o
          WHERE o.channel_id = sqlc.arg(channel_id) AND o.generation = sqlc.arg(generation) AND o.epoch >= sqlc.arg(epoch)
          ORDER BY o.epoch LIMIT sqlc.arg(row_limit)) p
) page ON page.epoch = c.epoch AND (page.place = 1 OR page.bytes <= sqlc.arg(max_bytes)::bigint)
WHERE c.channel_id = sqlc.arg(channel_id) AND c.generation = sqlc.arg(generation)
ORDER BY c.epoch;

-- name: CommitChanges :many
-- Who made each commit and which devices it added and removed.
SELECT epoch, user_id, device_id, added, removed, external, created_at FROM encryption.commits
WHERE channel_id = $1 AND generation = $2 AND epoch >= $3 ORDER BY epoch;

-- name: DeleteCommitsFrom :exec
DELETE FROM encryption.commits WHERE channel_id = $1 AND generation = $2 AND epoch >= $3;

-- name: DeleteCommitsBefore :exec
-- The commits of the generations before generation.
DELETE FROM encryption.commits WHERE channel_id = $1 AND generation < $2;

-- name: InsertWelcome :exec
INSERT INTO encryption.welcomes (id, channel_id, device_id, epoch, data, created_at) VALUES ($1, $2, $3, $4, $5, $6);

-- name: WelcomesOf :many
SELECT * FROM encryption.welcomes WHERE device_id = $1 ORDER BY id;

-- name: DeleteWelcome :execrows
DELETE FROM encryption.welcomes WHERE device_id = $1 AND id = $2;

-- name: DeleteWelcomesAfter :exec
-- The welcomes of the commits made from epoch on, which lead past it.
DELETE FROM encryption.welcomes WHERE channel_id = $1 AND epoch > $2;

-- name: InsertSkip :exec
INSERT INTO encryption.skipped (id, channel_id, generation, epoch, user_id, device_id, reported_by, reported_by_device, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: Skips :many
SELECT * FROM encryption.skipped WHERE channel_id = $1 AND generation = $2 ORDER BY created_at DESC, id DESC LIMIT $3;

-- name: CountSkipsOf :one
SELECT count(*) FROM encryption.skipped WHERE channel_id = $1 AND user_id = $2 AND created_at >= $3;

-- name: InsertReport :exec
-- A member's second report of the same commit counts once.
INSERT INTO encryption.reports (channel_id, generation, epoch, user_id, device_id, reported_by, reported_by_device, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT DO NOTHING;

-- name: Reporters :many
SELECT reported_by FROM encryption.reports WHERE channel_id = $1 AND generation = $2 AND epoch = $3 ORDER BY reported_by;

-- name: DeleteReportsFrom :exec
DELETE FROM encryption.reports WHERE channel_id = $1 AND generation = $2 AND epoch >= $3;

-- name: HasReports :one
SELECT EXISTS (SELECT 1 FROM encryption.reports WHERE channel_id = $1 AND generation = $2);
