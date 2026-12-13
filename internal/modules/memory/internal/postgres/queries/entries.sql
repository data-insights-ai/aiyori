-- name: InsertEntry :exec
INSERT INTO memory.entries (id, channel_id, kind, state, text, message_id, message_at, owner_id, due_at, reminder_id,
    proposed_by, requested_by, confirmed_by, confirmed_at, closed_at, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17);

-- name: Entry :one
SELECT * FROM memory.entries WHERE id = $1;

-- name: EntryForUpdate :one
SELECT * FROM memory.entries WHERE id = $1 FOR UPDATE;

-- name: UpdateEntry :execrows
UPDATE memory.entries
SET state = $2, text = $3, owner_id = $4, due_at = $5, reminder_id = $6, confirmed_by = $7, confirmed_at = $8,
    closed_at = $9, updated_at = $10
WHERE id = $1;

-- name: DeleteEntry :exec
DELETE FROM memory.entries WHERE id = $1;

-- name: EntriesOf :many
SELECT *
FROM memory.entries
WHERE channel_id = sqlc.arg(channel_id) AND id > sqlc.arg(after)::uuid
  AND (sqlc.arg(state)::text = '' OR state = sqlc.arg(state)::text)
  AND (sqlc.arg(kind)::text = '' OR kind = sqlc.arg(kind)::text)
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: CountEntries :one
SELECT count(*)::integer AS all_entries, (count(*) FILTER (WHERE state = 'proposed'))::integer AS proposed
FROM memory.entries WHERE channel_id = $1;

-- name: Remembered :many
SELECT *
FROM memory.entries
WHERE channel_id = $1 AND state = 'confirmed' AND closed_at IS NULL
ORDER BY id DESC LIMIT $2;

-- name: FollowUpsDue :many
-- A channel's confirmed, open entries of a kind that name a person, whose
-- time came in [from, to): a question's confirmation, an action item's
-- due date. Event rules remind that person of them.
SELECT *
FROM memory.entries
WHERE channel_id = @channel_id AND kind = @kind AND state = 'confirmed' AND closed_at IS NULL AND owner_id IS NOT NULL
    AND CASE WHEN kind = 'question' THEN confirmed_at ELSE due_at END >= @from_at::timestamptz
    AND CASE WHEN kind = 'question' THEN confirmed_at ELSE due_at END < @to_at::timestamptz
ORDER BY id LIMIT @lim;

-- name: EntriesOfPerson :many
SELECT *
FROM memory.entries
WHERE owner_id = sqlc.arg(user_id)::uuid OR proposed_by = sqlc.arg(user_id)::uuid
   OR requested_by = sqlc.arg(user_id)::uuid OR confirmed_by = sqlc.arg(user_id)::uuid
ORDER BY id;

-- name: ForgetOwner :exec
-- A deleted owner's action items keep their text without an owner; their
-- reminders went with the person's.
UPDATE memory.entries SET owner_id = NULL, reminder_id = NULL WHERE owner_id = sqlc.arg(user_id)::uuid;

-- name: ForgetProposer :exec
UPDATE memory.entries SET proposed_by = NULL WHERE proposed_by = sqlc.arg(user_id)::uuid;

-- name: ForgetRequester :exec
UPDATE memory.entries SET requested_by = NULL WHERE requested_by = sqlc.arg(user_id)::uuid;

-- name: ForgetConfirmer :exec
UPDATE memory.entries SET confirmed_by = NULL WHERE confirmed_by = sqlc.arg(user_id)::uuid;

-- name: LockHolds :exec
-- Shared, around a removal that keeps what legal holds cover (chat.HoldsLock).
SELECT pg_advisory_xact_lock_shared(hashtextextended('chat.holds', 0));

-- name: ExpiringMessages :many
-- The messages of the entries ExpireEntries would consider, for chat to
-- say which a hold keeps.
SELECT DISTINCT x.message_id::uuid AS message_id FROM memory.entries x
WHERE x.message_at < sqlc.arg(before)::timestamptz AND x.message_id IS NOT NULL
  AND (sqlc.narg(in_channel)::uuid IS NULL OR x.channel_id = sqlc.narg(in_channel)::uuid);

-- name: ExpireEntries :many
-- An entry follows its channel's retention from when its message was
-- written, which is never after the entry was proposed.
-- The entries of messages a legal hold keeps stay (keep), and so does
-- one of a message chat was not asked about (checked): written after
-- ExpiringMessages read, it waits for the next sweep.
DELETE FROM memory.entries
WHERE id IN (
    SELECT x.id FROM memory.entries x
    WHERE x.message_at < sqlc.arg(before)::timestamptz
      AND (sqlc.narg(in_channel)::uuid IS NULL OR x.channel_id = sqlc.narg(in_channel)::uuid)
      AND (x.message_id IS NULL OR (x.message_id = ANY(sqlc.arg(checked)::uuid[]) AND x.message_id <> ALL(coalesce(sqlc.arg(keep)::uuid[], '{}'))))
    ORDER BY x.message_at LIMIT sqlc.arg(row_limit)
)
RETURNING *;

-- name: DropProposalsOf :many
-- A deleted message takes the proposals linked to it.
DELETE FROM memory.entries WHERE message_id = $1 AND state = 'proposed' RETURNING *;

-- name: UnlinkMessage :many
-- A deleted message leaves the confirmed entries linked to it without the
-- link: people confirmed them as the channel's record.
UPDATE memory.entries SET message_id = NULL, updated_at = $2 WHERE message_id = $1 AND state = 'confirmed' RETURNING *;

-- name: DeleteVisitorEntries :many
-- A demo visitor's erasure: the entries proposed by or for the visitor,
-- those of its messages and every entry of the channels it created.
-- Others' entries it confirmed or owns stay; ErasePerson drops its id.
DELETE FROM memory.entries
WHERE proposed_by = sqlc.arg(visitor)::uuid OR requested_by = sqlc.arg(visitor)::uuid
   OR message_id = ANY(sqlc.arg(messages)::uuid[]) OR channel_id = ANY(sqlc.arg(channels)::uuid[])
RETURNING *;
