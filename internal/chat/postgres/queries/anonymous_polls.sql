-- Anonymous polls (ADR 0038): while a poll is open no row names a voter.
-- A vote is a row of chat.poll_choices under a key the api derives from
-- the voter and the poll's secret (HMAC-SHA256), which the database keeps
-- only sealed under SECRETS_KEK (schema.VoterKeys): a changeable vote with
-- its choice, a final one as a marker beside an increment of the
-- counters. Closing derives who voted from the conversation's members,
-- writes them to chat.poll_voters without a time, adds the choices to the
-- counters and deletes the keys and the secret (migration 00053). Only
-- people vote, so every count is people's (polls.Voter).

-- name: InsertAnonymousPoll :exec
INSERT INTO chat.anonymous_polls (message_id) VALUES ($1);

-- name: FilePollVote :execrows
-- A vote under its key: the choice of a changeable poll, a marker (NULL)
-- of a final one. One per key; a second insert changes nothing.
INSERT INTO chat.poll_choices (message_id, voter_key, selected)
VALUES (sqlc.arg(message_id)::uuid, sqlc.arg(voter_key)::bytea, sqlc.narg(selected)::text[])
ON CONFLICT (message_id, voter_key) DO NOTHING;

-- name: ReplacePollChoice :exec
-- A changeable choice in place of the voter's earlier one.
UPDATE chat.poll_choices SET selected = sqlc.arg(selected)::text[]
WHERE message_id = sqlc.arg(message_id)::uuid AND voter_key = sqlc.arg(voter_key)::bytea;

-- name: CountPollChoice :exec
-- A final choice: an increment of each chosen option's counter.
INSERT INTO chat.poll_counters (message_id, value, votes)
SELECT DISTINCT sqlc.arg(message_id)::uuid, v.value, 1 FROM unnest(sqlc.arg(selected)::text[]) AS v(value)
ON CONFLICT (message_id, value) DO UPDATE SET votes = chat.poll_counters.votes + 1;

-- name: PollSecret :one
-- The sealed secret of an anonymous poll and whether it closed.
SELECT secret, (voters IS NOT NULL)::boolean AS closed FROM chat.anonymous_polls WHERE message_id = $1;

-- name: LockPollSecret :one
-- PollSecret for a vote or the closing, which wait for an erasure that
-- locked the poll (LockOpenPollSecrets) before they read its keys.
SELECT secret, (voters IS NOT NULL)::boolean AS closed FROM chat.anonymous_polls WHERE message_id = $1
FOR UPDATE;

-- name: SetPollSecret :exec
UPDATE chat.anonymous_polls SET secret = sqlc.arg(secret)::bytea WHERE message_id = sqlc.arg(message_id)::uuid;

-- name: PollSecrets :many
-- The sealed secrets of the open anonymous polls among ids that have votes.
SELECT p.message_id, p.secret::bytea AS secret FROM chat.anonymous_polls p
WHERE p.message_id = ANY(sqlc.arg(ids)::uuid[]) AND p.voters IS NULL AND p.secret IS NOT NULL;

-- name: MarkedPolls :many
-- The votes among ids under any of the keys; the caller matches each
-- poll to its own key.
SELECT c.message_id, c.voter_key FROM chat.poll_choices c
WHERE c.message_id = ANY(sqlc.arg(ids)::uuid[]) AND c.voter_key = ANY(sqlc.arg(voter_keys)::bytea[]);

-- name: PollKeys :many
-- The keys of an open poll's votes.
SELECT voter_key FROM chat.poll_choices WHERE message_id = $1;

-- name: PollCandidates :many
-- Who may have voted on the poll of a message: the members of its
-- conversation, and those whose membership went while an anonymous poll
-- in it was open (chat.poll_leavers), however it went.
SELECT mb.user_id FROM chat.members mb
JOIN chat.messages p ON p.channel_id = mb.channel_id
WHERE p.id = sqlc.arg(message_id)::uuid
UNION
SELECT l.user_id FROM chat.poll_leavers l
JOIN chat.messages p ON p.channel_id = l.channel_id
WHERE p.id = sqlc.arg(message_id)::uuid;

-- name: EraseLeaverOf :exec
-- An erasure: that the person left a conversation goes, but where a hold
-- covers an open anonymous poll there, whose closing names them.
DELETE FROM chat.poll_leavers l
WHERE l.user_id = sqlc.arg(user_id)::uuid
  AND NOT EXISTS (SELECT FROM chat.anonymous_polls a JOIN chat.messages m ON m.id = a.message_id
      WHERE m.channel_id = l.channel_id AND a.voters IS NULL
        AND chat.held(m.channel_id, m.author_id, m.created_at,
            sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]));

-- name: ForgetLeaverOf :exec
-- A demo visitor forgotten: nothing notes that they left.
DELETE FROM chat.poll_leavers WHERE user_id = $1;

-- name: FoldPollChoices :exec
-- Closing: the filed choices join the counters and go, markers with them.
WITH taken AS (DELETE FROM chat.poll_choices c WHERE c.message_id = sqlc.arg(message_id)::uuid RETURNING c.selected)
INSERT INTO chat.poll_counters (message_id, value, votes)
SELECT sqlc.arg(message_id)::uuid, s.value, count(*)::integer FROM taken t CROSS JOIN unnest(t.selected) AS s(value)
GROUP BY s.value
ON CONFLICT (message_id, value) DO UPDATE SET votes = chat.poll_counters.votes + EXCLUDED.votes;

-- name: ErasePollVote :exec
-- An erased voter's vote on an open poll: its choice joins the counters,
-- its key goes, and the poll counts it as erased, so how many voted
-- still matches the counts at closing.
WITH taken AS (
    DELETE FROM chat.poll_choices c
    WHERE c.message_id = sqlc.arg(message_id)::uuid AND c.voter_key = sqlc.arg(voter_key)::bytea
    RETURNING c.selected
), counted AS (
    INSERT INTO chat.poll_counters (message_id, value, votes)
    SELECT sqlc.arg(message_id)::uuid, s.value, count(*)::integer FROM taken t CROSS JOIN unnest(t.selected) AS s(value)
    GROUP BY s.value
    ON CONFLICT (message_id, value) DO UPDATE SET votes = chat.poll_counters.votes + EXCLUDED.votes
)
UPDATE chat.anonymous_polls SET erased = erased + 1
WHERE message_id = sqlc.arg(message_id)::uuid AND EXISTS (SELECT FROM taken);

-- name: ForgetPollSecret :exec
-- Closing deletes the secret.
UPDATE chat.anonymous_polls SET secret = NULL WHERE message_id = $1;

-- name: RewritePollCounters :exec
-- Closing writes every counter anew: a final vote's transaction wrote
-- its key and the counter it raised, and the last writer of a row stays
-- readable in the database (xmin).
UPDATE chat.poll_counters SET votes = votes WHERE message_id = $1;

-- name: InsertPollVoters :exec
INSERT INTO chat.poll_voters (message_id, user_id)
SELECT sqlc.arg(message_id)::uuid, v.user_id FROM unnest(sqlc.arg(voters)::uuid[]) AS v(user_id) ORDER BY v.user_id;

-- name: PollVoterIDs :many
-- Who voted on a closed poll, as closing wrote them.
SELECT user_id FROM chat.poll_voters WHERE message_id = $1 ORDER BY user_id;

-- name: ClosePollVoters :exec
-- Closing keeps how many voted, those an erasure removed included, since
-- their choices count: what readers see from then on. Sealing a closed
-- poll again keeps it.
UPDATE chat.anonymous_polls SET voters = sqlc.arg(voters)::integer + erased
WHERE message_id = sqlc.arg(message_id)::uuid AND voters IS NULL;

-- name: SealedPollTallies :many
-- How many voted on the anonymous polls among ids that closed and the
-- votes of each option; an open one has no row. The work role reads it.
SELECT message_id, voters::integer AS voters, counts::jsonb AS counts
FROM chat.sealed_poll_tallies
WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: PollsVotedOn :many
-- The closed anonymous polls among ids the caller voted on; the api's.
SELECT message_id FROM chat.poll_voters
WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) AND user_id = sqlc.arg(caller)::uuid;

-- name: AnonymousPollHasVotes :one
-- Whether someone voted on the anonymous poll, not who.
SELECT EXISTS (SELECT FROM chat.voted_anonymous_polls WHERE message_id = $1)::boolean;

-- name: LockOpenPollSecrets :many
-- Every open anonymous poll with votes, locked before an erasure changes
-- them so a closing waits for it, with its sealed secret: who voted where
-- is known only by trying the person's key on each. held: a hold covers
-- it, and keeps the vote.
SELECT p.message_id, p.secret::bytea AS secret,
    chat.held(m.channel_id, m.author_id, m.created_at,
        sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])::boolean AS held
FROM chat.anonymous_polls p
JOIN chat.messages m ON m.id = p.message_id
WHERE p.voters IS NULL AND p.secret IS NOT NULL
ORDER BY p.message_id
FOR UPDATE OF p;

-- name: DeleteVotesBy :exec
-- That an erased person voted on a closed poll goes, but on a message a
-- hold covers.
DELETE FROM chat.poll_voters v USING chat.messages m
WHERE v.message_id = m.id AND v.user_id = sqlc.arg(user_id)::uuid
  AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]);

-- name: PollsVotedBy :many
-- The closed anonymous polls a person voted on, for their export; not
-- those of deleted messages, as AnswersByUser.
SELECT v.message_id, m.channel_id FROM chat.poll_voters v
JOIN chat.messages m ON m.id = v.message_id
WHERE v.user_id = $1 AND m.deleted_at IS NULL
ORDER BY v.message_id;

-- name: OpenPollsWithVotes :many
-- The open anonymous polls of messages not deleted that have votes, with
-- their sealed secrets, for a person's export.
SELECT p.message_id, m.channel_id, p.secret::bytea AS secret FROM chat.anonymous_polls p
JOIN chat.messages m ON m.id = p.message_id
WHERE p.voters IS NULL AND p.secret IS NOT NULL AND m.deleted_at IS NULL
ORDER BY p.message_id;

-- name: OpenAnonymousPolls :many
-- The anonymous polls not closed yet, for closing them all before a
-- rollback (polls.Service.CloseAnonymous).
SELECT message_id FROM chat.polls WHERE ballot = 'anonymous' AND closed_at IS NULL
ORDER BY message_id LIMIT sqlc.arg(row_limit);

-- name: HeldAnonymousPolls :many
-- What a hold's export shows of the anonymous polls among ids: how many
-- voted at closing, the votes of each option, and who voted; of an open
-- one its sealed secret, from which the api derives who voted.
SELECT p.message_id, p.voters, p.secret,
    coalesce((SELECT jsonb_object_agg(k.value, k.votes) FROM chat.poll_counters k
        WHERE k.message_id = p.message_id), '{}'::jsonb)::jsonb AS counts,
    coalesce((SELECT array_agg(v.user_id ORDER BY v.user_id) FROM chat.poll_voters v WHERE v.message_id = p.message_id), '{}')::uuid[] AS voter_ids
FROM chat.anonymous_polls p
WHERE p.message_id = ANY(sqlc.arg(ids)::uuid[]);
