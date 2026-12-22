-- name: InsertEntry :exec
INSERT INTO memory.entries (id, channel_id, kind, state, text, message_id, message_at, owner_id, due_at, reminder_id,
    proposed_by, requested_by, confirmed_by, confirmed_at, closed_at, created_at, updated_at, by_kind, by_run, acting, foreign_input)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21);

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
-- automation keeps the entries of an assistant, a workflow or a poll; a zero
-- message_id keeps every message's (memory.Filter).
SELECT *
FROM memory.entries
WHERE channel_id = sqlc.arg(channel_id) AND id > sqlc.arg(after)::uuid
  AND (sqlc.arg(state)::text = '' OR state = sqlc.arg(state)::text)
  AND (sqlc.arg(kind)::text = '' OR kind = sqlc.arg(kind)::text)
  AND (NOT sqlc.arg(automation)::boolean OR by_kind IN ('assistant', 'workflow', 'poll'))
  AND (sqlc.arg(message_id)::uuid = '00000000-0000-0000-0000-000000000000' OR message_id = sqlc.arg(message_id)::uuid)
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: EntriesOfNewest :many
-- As EntriesOf, newest first: before is the cursor, zero for the newest.
SELECT *
FROM memory.entries
WHERE channel_id = sqlc.arg(channel_id)
  AND (sqlc.arg(before)::uuid = '00000000-0000-0000-0000-000000000000' OR id < sqlc.arg(before)::uuid)
  AND (sqlc.arg(state)::text = '' OR state = sqlc.arg(state)::text)
  AND (sqlc.arg(kind)::text = '' OR kind = sqlc.arg(kind)::text)
  AND (NOT sqlc.arg(automation)::boolean OR by_kind IN ('assistant', 'workflow', 'poll'))
  AND (sqlc.arg(message_id)::uuid = '00000000-0000-0000-0000-000000000000' OR message_id = sqlc.arg(message_id)::uuid)
ORDER BY id DESC LIMIT sqlc.arg(row_limit);

-- name: CountEntries :one
-- An entry in effect (acting) waits for nobody: it is no proposal.
SELECT count(*)::integer AS all_entries, (count(*) FILTER (WHERE state = 'proposed' AND NOT acting))::integer AS proposed
FROM memory.entries WHERE channel_id = $1;

-- name: Remembered :many
-- The entries in effect: confirmed, or automation's in a channel that acts.
SELECT *
FROM memory.entries
WHERE channel_id = $1 AND (state = 'confirmed' OR acting) AND closed_at IS NULL
ORDER BY id DESC LIMIT $2;

-- name: FollowUpsDue :many
-- A channel's open entries in effect (confirmed, or acting) of a kind that
-- name a person, whose time came in [from, to): a question's
-- confirmation, or its creation when automation's took effect at once;
-- an action item's due date. Event rules remind that person of them.
SELECT *
FROM memory.entries
WHERE channel_id = @channel_id AND kind = @kind AND (state = 'confirmed' OR acting) AND closed_at IS NULL AND owner_id IS NOT NULL
    AND CASE WHEN kind = 'question' THEN coalesce(confirmed_at, created_at) ELSE due_at END >= @from_at::timestamptz
    AND CASE WHEN kind = 'question' THEN coalesce(confirmed_at, created_at) ELSE due_at END < @to_at::timestamptz
    AND id > @after::uuid
ORDER BY id LIMIT @lim;

-- name: EntriesOfPerson :many
SELECT *
FROM memory.entries
WHERE owner_id = sqlc.arg(user_id)::uuid OR proposed_by = sqlc.arg(user_id)::uuid
   OR requested_by = sqlc.arg(user_id)::uuid OR confirmed_by = sqlc.arg(user_id)::uuid
ORDER BY id;

-- name: NamingMessages :many
-- The messages of the entries that name any of the people, for chat to
-- say which a legal hold keeps before their names go. One branch per
-- name column, so each reads its own index.
SELECT message_id::uuid AS message_id FROM memory.entries WHERE owner_id = ANY(sqlc.arg(user_ids)::uuid[]) AND message_id IS NOT NULL
UNION SELECT message_id FROM memory.entries WHERE proposed_by = ANY(sqlc.arg(user_ids)::uuid[]) AND message_id IS NOT NULL
UNION SELECT message_id FROM memory.entries WHERE requested_by = ANY(sqlc.arg(user_ids)::uuid[]) AND message_id IS NOT NULL
UNION SELECT message_id FROM memory.entries WHERE confirmed_by = ANY(sqlc.arg(user_ids)::uuid[]) AND message_id IS NOT NULL;

-- The Forget queries make the entries name deleted accounts no more,
-- but those of a message a legal hold keeps (keep) or chat was not asked
-- about (checked), as ExpireEntries: they keep the name (docs/explanation/legal-holds.md).

-- name: ForgetOwner :exec
-- A deleted owner's action items keep their text without an owner; their
-- reminders went with the person's, so a held item loses its reminder too.
-- Only a row that changes is written: the hourly sweep meets the held
-- items again and again.
UPDATE memory.entries SET reminder_id = NULL,
    owner_id = CASE WHEN message_id IS NULL OR (message_id = ANY(sqlc.arg(checked)::uuid[]) AND message_id <> ALL(coalesce(sqlc.arg(keep)::uuid[], '{}')))
        THEN NULL ELSE owner_id END
WHERE owner_id = ANY(sqlc.arg(user_ids)::uuid[])
    AND (reminder_id IS NOT NULL OR message_id IS NULL
        OR (message_id = ANY(sqlc.arg(checked)::uuid[]) AND message_id <> ALL(coalesce(sqlc.arg(keep)::uuid[], '{}'))));

-- name: ForgetProposer :exec
UPDATE memory.entries SET proposed_by = NULL WHERE proposed_by = ANY(sqlc.arg(user_ids)::uuid[])
    AND (message_id IS NULL OR (message_id = ANY(sqlc.arg(checked)::uuid[]) AND message_id <> ALL(coalesce(sqlc.arg(keep)::uuid[], '{}'))));

-- name: ForgetRequester :exec
UPDATE memory.entries SET requested_by = NULL WHERE requested_by = ANY(sqlc.arg(user_ids)::uuid[])
    AND (message_id IS NULL OR (message_id = ANY(sqlc.arg(checked)::uuid[]) AND message_id <> ALL(coalesce(sqlc.arg(keep)::uuid[], '{}'))));

-- name: ForgetConfirmer :exec
UPDATE memory.entries SET confirmed_by = NULL WHERE confirmed_by = ANY(sqlc.arg(user_ids)::uuid[])
    AND (message_id IS NULL OR (message_id = ANY(sqlc.arg(checked)::uuid[]) AND message_id <> ALL(coalesce(sqlc.arg(keep)::uuid[], '{}'))));

-- name: NamedPeople :many
-- The accounts the entries still name, by id after a cursor, for a demo
-- instance's sweep, which looks for the visitors identity deleted.
SELECT DISTINCT person::uuid AS person FROM memory.entries,
    unnest(ARRAY[owner_id, proposed_by, requested_by, confirmed_by]) AS person
WHERE person > sqlc.arg(after)::uuid
ORDER BY person LIMIT sqlc.arg(row_limit)::int;

-- name: CountEntriesNaming :one
-- The entries that still name a person after their erasure: those a
-- legal hold keeps, which the erasure names.
SELECT count(*) FROM memory.entries WHERE sqlc.arg(user_id)::uuid IN (owner_id, proposed_by, requested_by, confirmed_by);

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
-- A deleted message takes the proposals linked to it that are not in
-- effect.
DELETE FROM memory.entries WHERE message_id = $1 AND state = 'proposed' AND NOT acting RETURNING *;

-- name: UnlinkMessage :many
-- A deleted message leaves the entries in effect linked to it without the
-- link: people confirmed them, or automation wrote them where the channel
-- acts, as the channel's record.
UPDATE memory.entries SET message_id = NULL, updated_at = $2 WHERE message_id = $1 AND (state = 'confirmed' OR acting) RETURNING *;

-- name: DeleteVisitorEntries :many
-- A demo visitor's erasure: the entries proposed by or for the visitor,
-- those of its messages and every entry of the channels it created.
-- Others' entries it confirmed or owns stay; ErasePerson drops its id.
DELETE FROM memory.entries
WHERE proposed_by = sqlc.arg(visitor)::uuid OR requested_by = sqlc.arg(visitor)::uuid
   OR message_id = ANY(sqlc.arg(messages)::uuid[]) OR channel_id = ANY(sqlc.arg(channels)::uuid[])
RETURNING *;

-- name: ProposalsIn :many
-- The proposals that wait for a person in the channels, oldest first,
-- behind the cursor (its creation, then id); an entry in effect (acting)
-- waits for nobody. A channel holds at most 200, read through its index.
SELECT *
FROM memory.entries
WHERE channel_id = ANY(sqlc.arg(channel_ids)::uuid[]) AND state = 'proposed' AND NOT acting
  AND (created_at, id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY created_at, id LIMIT sqlc.arg(row_limit);
