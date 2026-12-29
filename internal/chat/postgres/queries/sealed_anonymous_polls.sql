-- Anonymous polls of end-to-end encrypted channels
-- (docs/explanation/documents-and-polls.md, "Anonymous ballots"): who took
-- a ballot token, and the ballots, which name nobody.

-- name: BallotKeyOf :one
SELECT id, public_key FROM chat.ballot_keys WHERE user_id = $1 AND created_at > sqlc.arg(since)::timestamptz;

-- name: InsertBallotKey :exec
INSERT INTO chat.ballot_keys (user_id, id, public_key, private_key, created_at) VALUES ($1, $2, $3, $4, $5);

-- name: DeleteBallotKeysBefore :exec
DELETE FROM chat.ballot_keys WHERE created_at <= sqlc.arg(before)::timestamptz;

-- name: DeleteBallotKeyOf :exec
DELETE FROM chat.ballot_keys WHERE user_id = $1;

-- name: InsertSealedAnonymousPoll :execrows
-- The author's key leaves for the poll; no row when it is used or too old.
WITH taken AS (
    DELETE FROM chat.ballot_keys
    WHERE user_id = sqlc.arg(user_id)::uuid AND id = sqlc.arg(key_id)::uuid AND created_at > sqlc.arg(since)::timestamptz
    RETURNING id, public_key, private_key
)
INSERT INTO chat.sealed_anonymous_polls (message_id, votes, closes_at, key_id, public_key, private_key, digest)
SELECT sqlc.arg(message_id)::uuid, sqlc.arg(votes)::text, sqlc.arg(closes_at)::timestamptz, t.id, t.public_key, t.private_key, sqlc.arg(digest)::bytea FROM taken t;

-- name: SealedAnonymousPollsOf :many
SELECT message_id, votes, closes_at, closed_at FROM chat.sealed_anonymous_polls WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: AnonymousBallotCounts :many
-- How many voted on each closed poll (none on an open one), and whether
-- caller took a token.
SELECT p.message_id,
    CASE WHEN p.closed_at IS NULL THEN 0
         ELSE (SELECT count(*) FROM chat.anonymous_ballots b WHERE b.message_id = p.message_id) END::integer AS voters,
    EXISTS (SELECT FROM chat.ballot_tokens t WHERE t.message_id = p.message_id AND t.user_id = sqlc.arg(caller)::uuid) AS voted
FROM chat.sealed_anonymous_polls p
WHERE p.message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: SealedAnonymousPollForUpdate :one
SELECT * FROM chat.sealed_anonymous_polls WHERE message_id = $1 FOR UPDATE;

-- name: SealedAnonymousPollOf :one
-- What a ballot is checked against, without a lock: none of it changes.
SELECT p.public_key, p.digest, m.channel_id
FROM chat.sealed_anonymous_polls p JOIN chat.messages m ON m.id = p.message_id
WHERE p.message_id = $1 AND m.deleted_at IS NULL;

-- name: SealedAnonymousPollForBallot :one
-- For a ballot that was checked: shared, so ballots do not wait for each
-- other and the closing waits for them. Not of a deleted message.
SELECT p.message_id, p.votes, p.closes_at, p.closed_at
FROM chat.sealed_anonymous_polls p JOIN chat.messages m ON m.id = p.message_id
WHERE p.message_id = $1 AND m.deleted_at IS NULL
FOR SHARE OF p;

-- name: BallotTokenOf :one
SELECT * FROM chat.ballot_tokens WHERE message_id = $1 AND user_id = $2;

-- name: InsertBallotToken :exec
INSERT INTO chat.ballot_tokens (message_id, user_id, generation, epoch, digest, blinded, signature) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: CastAnonymousBallot :execrows
-- One ballot per key; a higher revision takes its place where votes are
-- changeable.
INSERT INTO chat.anonymous_ballots AS b (message_id, key, randomizer, token, revision, nonce, ciphertext, signature)
VALUES (sqlc.arg(message_id), sqlc.arg(key), sqlc.arg(randomizer), sqlc.arg(token), sqlc.arg(revision), sqlc.arg(nonce), sqlc.arg(ciphertext), sqlc.arg(signature))
ON CONFLICT (message_id, key) DO UPDATE
SET randomizer = excluded.randomizer, token = excluded.token, revision = excluded.revision,
    nonce = excluded.nonce, ciphertext = excluded.ciphertext, signature = excluded.signature
WHERE sqlc.arg(changeable)::boolean AND excluded.revision > b.revision;

-- name: SameAnonymousBallot :one
-- Whether the ballot of the key is this very one: a retry.
SELECT EXISTS (
    SELECT FROM chat.anonymous_ballots
    WHERE message_id = $1 AND key = $2 AND revision = $3 AND signature = $4
);

-- name: DueSealedAnonymousPolls :many
SELECT message_id FROM chat.sealed_anonymous_polls
WHERE closed_at IS NULL AND closes_at <= sqlc.arg(now)::timestamptz
ORDER BY closes_at LIMIT sqlc.arg(row_limit);

-- name: CloseSealedAnonymousPoll :exec
UPDATE chat.sealed_anonymous_polls SET closed_at = sqlc.arg(closed_at)::timestamptz, private_key = NULL WHERE message_id = $1;

-- name: TakeBallotTokens :many
DELETE FROM chat.ballot_tokens WHERE message_id = $1 RETURNING *;

-- name: TakeAnonymousBallots :many
DELETE FROM chat.anonymous_ballots WHERE message_id = $1 RETURNING *;

-- name: BallotTokensAfter :many
SELECT * FROM chat.ballot_tokens
WHERE message_id = sqlc.arg(message_id)::uuid AND user_id > sqlc.arg(after)::uuid
ORDER BY user_id LIMIT sqlc.arg(row_limit);

-- name: ErasedBallotTokens :one
SELECT erased FROM chat.sealed_anonymous_polls WHERE message_id = $1;

-- name: AnonymousBallotsAfter :many
SELECT * FROM chat.anonymous_ballots
WHERE message_id = sqlc.arg(message_id)::uuid AND key > sqlc.arg(after)::bytea
ORDER BY key LIMIT sqlc.arg(row_limit);

-- name: DeleteSealedAnonymousPollsOf :exec
-- Their tokens and ballots go with them (ON DELETE CASCADE).
DELETE FROM chat.sealed_anonymous_polls WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: BallotTokensByUser :many
-- The polls a person took a token of, for their export; not those of
-- deleted messages, as PollsVotedBy.
SELECT t.message_id, m.channel_id FROM chat.ballot_tokens t
JOIN chat.messages m ON m.id = t.message_id
WHERE t.user_id = $1 AND m.deleted_at IS NULL
ORDER BY t.message_id;

-- name: LockAnonymousPollsVotedBy :exec
-- Every poll a person took a token of, locked in one order before an
-- erasure deletes the tokens: a closing, which locks the poll and writes
-- its tokens anew, is over or waits, so none it writes is missed.
SELECT p.message_id FROM chat.sealed_anonymous_polls p
WHERE p.message_id IN (SELECT t.message_id FROM chat.ballot_tokens t WHERE t.user_id = $1)
ORDER BY p.message_id
FOR UPDATE;

-- name: EraseBallotTokensOf :exec
-- That an erased person took a token goes, but where a hold keeps it, and
-- is counted, so devices know why a ballot has no request.
WITH gone AS (
    DELETE FROM chat.ballot_tokens t USING chat.messages m
    WHERE t.user_id = sqlc.arg(user_id)::uuid AND m.id = t.message_id
      AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
          sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])
    RETURNING t.message_id
)
UPDATE chat.sealed_anonymous_polls p SET erased = p.erased + 1 FROM gone WHERE p.message_id = gone.message_id;

-- name: HeldBallotTokens :many
-- Who took a token of the closed polls, for a hold's export: two exports
-- of an open one would tell who voted between them.
SELECT t.message_id, t.user_id FROM chat.ballot_tokens t
JOIN chat.sealed_anonymous_polls p ON p.message_id = t.message_id
WHERE t.message_id = ANY(sqlc.arg(ids)::uuid[]) AND p.closed_at IS NOT NULL
ORDER BY t.message_id, t.user_id;

-- name: HeldAnonymousBallots :many
-- The closed polls' ballots, as ciphertext and without a voter.
SELECT b.message_id, b.ciphertext FROM chat.anonymous_ballots b
JOIN chat.sealed_anonymous_polls p ON p.message_id = b.message_id
WHERE b.message_id = ANY(sqlc.arg(ids)::uuid[]) AND p.closed_at IS NOT NULL
ORDER BY b.message_id, b.key;
