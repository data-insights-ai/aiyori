-- Sealed polls (docs/explanation/documents-and-polls.md, "Polls, sealed"): a poll of an end-to-end
-- encrypted channel and its ballots as the voters' devices sealed them.

-- name: InsertSealedPoll :exec
INSERT INTO chat.sealed_polls (message_id, votes, ballot, closes_at) VALUES ($1, $2, $3, $4);

-- name: SealedPollsOf :many
SELECT * FROM chat.sealed_polls WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: SealedPollForUpdate :one
SELECT * FROM chat.sealed_polls WHERE message_id = $1 FOR UPDATE;

-- name: MarkSealedPollClosed :exec
UPDATE chat.sealed_polls SET closed_at = $2 WHERE message_id = $1 AND closed_at IS NULL;

-- name: DeleteSealedPoll :exec
-- Its ballots go with it (ON DELETE CASCADE).
DELETE FROM chat.sealed_polls WHERE message_id = $1;

-- name: DeleteSealedPollsOf :exec
DELETE FROM chat.sealed_polls WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: SealedBallotCounts :many
-- How many voted on each poll, and whether caller did.
SELECT b.message_id, count(*)::integer AS voters, bool_or(b.user_id = sqlc.arg(caller)::uuid)::boolean AS voted
FROM chat.sealed_ballots b
WHERE b.message_id = ANY(sqlc.arg(ids)::uuid[])
GROUP BY b.message_id;

-- name: InsertSealedBallot :execrows
INSERT INTO chat.sealed_ballots (message_id, user_id, ciphertext, cast_at) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: WithholdReplacedSealedBallot :exec
-- A ballot a later one replaces on a poll a hold covers leaves the chat
-- for the hold (ReplaceSealedBallot overwrites it).
INSERT INTO chat.held_sealed_ballots (message_id, user_id, ciphertext, cast_at, replaced_at)
SELECT b.message_id, b.user_id, b.ciphertext, b.cast_at, sqlc.arg(replaced_at)::timestamptz
FROM chat.sealed_ballots b
WHERE b.message_id = sqlc.arg(message_id)::uuid AND b.user_id = sqlc.arg(user_id)::uuid
ON CONFLICT DO NOTHING;

-- name: ReplaceSealedBallot :execrows
UPDATE chat.sealed_ballots SET ciphertext = $3, cast_at = $4 WHERE message_id = $1 AND user_id = $2;

-- name: SealedBallotsAfter :many
-- One page of a poll's ballots, by voter.
SELECT * FROM chat.sealed_ballots
WHERE message_id = sqlc.arg(message_id)::uuid AND user_id > sqlc.arg(after)::uuid
ORDER BY user_id
LIMIT sqlc.arg(row_limit);

-- name: KeepDeletedSealedBallots :exec
-- The ballots of a deleted poll a hold covers leave the chat for the hold;
-- the poll's row stays until the hold is released.
WITH taken AS (DELETE FROM chat.sealed_ballots b WHERE b.message_id = $1 RETURNING b.*)
INSERT INTO chat.held_sealed_ballots (message_id, user_id, ciphertext, cast_at)
SELECT t.message_id, t.user_id, t.ciphertext, t.cast_at FROM taken t
ON CONFLICT DO NOTHING;

-- name: DeleteSealedBallotsBy :exec
-- A person's ballots go; those on a poll a hold covers leave the chat for
-- the hold, as a deleted poll's do (KeepDeletedSealedBallots).
WITH taken AS (
    DELETE FROM chat.sealed_ballots b USING chat.messages m
    WHERE b.user_id = sqlc.arg(user_id)::uuid AND m.id = b.message_id
    RETURNING b.*, chat.held(m.channel_id, m.author_id, m.created_at,
        sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]) AS held
)
INSERT INTO chat.held_sealed_ballots (message_id, user_id, ciphertext, cast_at)
SELECT t.message_id, t.user_id, t.ciphertext, t.cast_at FROM taken t WHERE t.held
ON CONFLICT DO NOTHING;

-- name: ReleaseHeldSealedBallots :exec
DELETE FROM chat.held_sealed_ballots h USING chat.messages m
WHERE h.message_id = m.id
  AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]);

-- name: SealedBallotsOfMessages :many
-- The current ballots of the polls, for a hold's export.
SELECT * FROM chat.sealed_ballots WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY cast_at, user_id;

-- name: HeldSealedBallotsOf :many
SELECT * FROM chat.held_sealed_ballots WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY cast_at, user_id;

-- name: SealedBallotsByUser :many
-- A person's ballots, for their export; not those of deleted polls, as
-- AnswersByUser.
SELECT b.message_id, m.channel_id, b.ciphertext, b.cast_at FROM chat.sealed_ballots b
JOIN chat.messages m ON m.id = b.message_id
WHERE b.user_id = $1 AND m.deleted_at IS NULL
ORDER BY b.cast_at, b.message_id;
