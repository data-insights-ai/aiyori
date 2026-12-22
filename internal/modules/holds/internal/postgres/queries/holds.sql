-- name: LockHoldsExclusive :exec
-- A change of the holds waits for chat's removals in flight and keeps new
-- ones waiting until it commits (chat.HoldsLock).
SELECT pg_advisory_xact_lock(hashtextextended('chat.holds', 0));

-- name: InsertHold :exec
INSERT INTO holds.holds (id, matter, description, from_at, to_at, created_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: UpdateHold :execrows
-- Only the version it was read at: a change made meanwhile wins.
UPDATE holds.holds SET matter = $2, description = $3, from_at = $4, to_at = $5, updated_at = $6, version = version + 1
WHERE id = $1 AND version = sqlc.arg(read_version) AND released_at IS NULL;

-- name: ReleaseHold :execrows
UPDATE holds.holds SET released_by = $2, released_at = $3, updated_at = $3, version = version + 1
WHERE id = $1 AND released_at IS NULL;

-- name: Hold :one
SELECT * FROM holds.holds WHERE id = $1;

-- name: HoldForUpdate :one
SELECT * FROM holds.holds WHERE id = $1 FOR UPDATE;

-- name: Holds :many
-- Newest first, older than before.
SELECT * FROM holds.holds WHERE id < sqlc.arg(before)::uuid ORDER BY id DESC LIMIT sqlc.arg(row_limit);

-- name: ActiveHolds :many
SELECT * FROM holds.holds WHERE released_at IS NULL ORDER BY id;

-- name: CustodiansOf :many
SELECT * FROM holds.custodians WHERE hold_id = ANY(sqlc.arg(hold_ids)::uuid[]) ORDER BY hold_id, name, person_id;

-- name: ChannelsOf :many
SELECT * FROM holds.channels WHERE hold_id = ANY(sqlc.arg(hold_ids)::uuid[]) ORDER BY hold_id, channel_id;

-- name: DeleteCustodians :exec
DELETE FROM holds.custodians WHERE hold_id = $1;

-- name: DeleteChannels :exec
DELETE FROM holds.channels WHERE hold_id = $1;

-- name: InsertCustodian :exec
INSERT INTO holds.custodians (hold_id, person_id, name, email) VALUES ($1, $2, $3, $4);

-- name: InsertChannel :exec
INSERT INTO holds.channels (hold_id, channel_id) VALUES ($1, $2);

-- name: HoldsOfCustodian :many
SELECT h.* FROM holds.holds h JOIN holds.custodians c ON c.hold_id = h.id
WHERE c.person_id = $1 ORDER BY h.id;

-- name: EraseCustodian :exec
-- What released holds recorded of an erased person; active ones keep it
-- (GDPR Art. 17(3)(e)).
UPDATE holds.custodians c SET name = '', email = ''
FROM holds.holds h WHERE h.id = c.hold_id AND c.person_id = $1 AND h.released_at IS NOT NULL;

-- name: ForgetActor :exec
UPDATE holds.holds SET
    created_by = CASE WHEN created_by = $1 THEN NULL ELSE created_by END,
    released_by = CASE WHEN released_by = $1 THEN NULL ELSE released_by END
WHERE created_by = $1 OR released_by = $1;

-- name: ForgetExportActor :exec
UPDATE holds.exports SET
    requested_by = CASE WHEN requested_by = $1 THEN NULL ELSE requested_by END,
    downloaded_by = CASE WHEN downloaded_by = $1 THEN NULL ELSE downloaded_by END
WHERE requested_by = $1 OR downloaded_by = $1;

-- name: Settings :one
SELECT * FROM holds.settings WHERE id;

-- name: SaveSettings :exec
INSERT INTO holds.settings (id, encrypted_channels_forbidden, updated_by, updated_at) VALUES (true, $1, $2, $3)
ON CONFLICT (id) DO UPDATE SET encrypted_channels_forbidden = $1, updated_by = $2, updated_at = $3;

-- name: ForgetSettingsActor :exec
UPDATE holds.settings SET updated_by = NULL WHERE updated_by = $1;

-- name: InsertExport :exec
INSERT INTO holds.exports (id, hold_id, state, requested_by, requested_at) VALUES ($1, $2, $3, $4, $5);

-- name: Export :one
SELECT * FROM holds.exports WHERE id = $1;

-- name: ExportForUpdate :one
SELECT * FROM holds.exports WHERE id = $1 FOR UPDATE;

-- name: ExportsOf :many
SELECT * FROM holds.exports WHERE hold_id = $1 ORDER BY id DESC LIMIT sqlc.arg(row_limit);

-- name: SaveExport :exec
UPDATE holds.exports SET state = $2, failure = $3, finished_at = $4, size = $5, parts = $6, sha256 = $7, key_id = $8,
    messages = $9, files = $10, conversations = $11, downloaded_by = $12, downloaded_at = $13,
    steps = $14, failures = $15, progressed_at = $16
WHERE id = $1;

-- name: ExportsOfPerson :many
SELECT * FROM holds.exports WHERE requested_by = $1 OR downloaded_by = $1 ORDER BY id;

-- name: StaleExports :many
-- Exports ready since before the cut and never downloaded, those whose
-- job began no step since, downloaded ones whose file is still there and ended
-- ones whose file a failed deletion left.
SELECT * FROM holds.exports
WHERE (state = 'ready' AND finished_at < $1)
   OR (state IN ('queued', 'running') AND coalesce(progressed_at, requested_at) < $1)
   OR (state = 'downloaded' AND parts > 0 AND downloaded_at < $1)
   OR (state IN ('expired', 'failed') AND parts > 0)
ORDER BY id;

-- name: StalledExports :many
SELECT id FROM holds.exports
WHERE state IN ('queued', 'running') AND coalesce(progressed_at, requested_at) < sqlc.arg(before)::timestamptz
ORDER BY id;

-- name: SaveMemberChange :exec
INSERT INTO holds.member_changes (audit_id, channel_id, user_id, added, at, by_id)
VALUES (@audit_id, @channel_id, @user_id, @added, @at, sqlc.narg(by_id))
ON CONFLICT (audit_id) DO NOTHING;

-- name: MemberChanges :many
SELECT * FROM holds.member_changes WHERE channel_id = @channel_id ORDER BY at, audit_id;

-- name: DropMemberChangesExcept :execrows
-- A nil keep, no hold in force, keeps nothing: <> ALL of an empty array
-- is true, where NOT (= ANY(NULL)) would be NULL and keep everything.
DELETE FROM holds.member_changes WHERE channel_id <> ALL(coalesce(@keep::uuid[], '{}'));

-- name: InsertStep :exec
INSERT INTO holds.steps (id, hold_id, action, actor_id, reason, export_id, at) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: StepsOfHold :many
SELECT * FROM holds.steps WHERE hold_id = $1 ORDER BY id DESC LIMIT $2;

-- name: SettingsSteps :many
SELECT * FROM holds.steps WHERE hold_id IS NULL ORDER BY id DESC LIMIT $1;

-- name: ForgetStepActor :exec
UPDATE holds.steps SET actor_id = NULL WHERE actor_id = $1;
