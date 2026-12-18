-- Anonymous polls (ADR 0038): who voted, without a time, and the choices
-- apart from it (migration 00053). A changeable choice is filed under a
-- key the api derives from the voter and the poll's secret, which the
-- database keeps only sealed (schema.VoterKeys); once closing deleted the
-- secret nothing derives the key. Only people vote, so every count is
-- people's (polls.Vote).

-- name: InsertAnonymousPoll :exec
INSERT INTO chat.anonymous_polls (message_id) VALUES ($1);

-- name: AddPollVoter :execrows
-- One vote per person; a second insert changes nothing.
INSERT INTO chat.poll_voters (message_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: CountPollChoice :exec
-- A final choice: an increment of each chosen option's counter.
INSERT INTO chat.poll_counters (message_id, value, votes)
SELECT DISTINCT sqlc.arg(message_id)::uuid, v.value, 1 FROM unnest(sqlc.arg(selected)::text[]) AS v(value)
ON CONFLICT (message_id, value) DO UPDATE SET votes = chat.poll_counters.votes + 1;

-- name: PollSecret :one
-- The sealed secret of an anonymous poll and whether it closed; the vote
-- that reads it holds the poll's lock.
SELECT secret, (voters IS NOT NULL)::boolean AS closed FROM chat.anonymous_polls WHERE message_id = $1;

-- name: SetPollSecret :exec
UPDATE chat.anonymous_polls SET secret = sqlc.arg(secret)::bytea WHERE message_id = sqlc.arg(message_id)::uuid;

-- name: FilePollChoice :exec
-- A changeable choice in place of the voter's earlier one.
INSERT INTO chat.poll_choices (message_id, voter_key, selected)
VALUES (sqlc.arg(message_id)::uuid, sqlc.arg(voter_key)::bytea, sqlc.arg(selected)::text[])
ON CONFLICT (message_id, voter_key) DO UPDATE SET selected = EXCLUDED.selected;

-- name: FoldPollChoices :exec
-- Closing: the filed choices join the counters and go.
WITH taken AS (DELETE FROM chat.poll_choices c WHERE c.message_id = sqlc.arg(message_id)::uuid RETURNING c.selected)
INSERT INTO chat.poll_counters (message_id, value, votes)
SELECT sqlc.arg(message_id)::uuid, s.value, count(*)::integer FROM taken t CROSS JOIN unnest(t.selected) AS s(value)
GROUP BY s.value
ON CONFLICT (message_id, value) DO UPDATE SET votes = chat.poll_counters.votes + EXCLUDED.votes;

-- name: FoldPollChoice :exec
-- An erased voter's filed choice joins the counters and goes.
WITH taken AS (
    DELETE FROM chat.poll_choices c
    WHERE c.message_id = sqlc.arg(message_id)::uuid AND c.voter_key = sqlc.arg(voter_key)::bytea
    RETURNING c.selected
)
INSERT INTO chat.poll_counters (message_id, value, votes)
SELECT sqlc.arg(message_id)::uuid, s.value, count(*)::integer FROM taken t CROSS JOIN unnest(t.selected) AS s(value)
GROUP BY s.value
ON CONFLICT (message_id, value) DO UPDATE SET votes = chat.poll_counters.votes + EXCLUDED.votes;

-- name: ForgetPollSecret :exec
-- Closing deletes the secret.
UPDATE chat.anonymous_polls SET secret = NULL WHERE message_id = $1;

-- name: RewritePollCounters :exec
-- Closing writes every counter anew: a final vote's transaction wrote
-- its voter's row and the counter it raised, and the last writer of a
-- row stays readable in the database (xmin) beside who voted.
UPDATE chat.poll_counters SET votes = votes WHERE message_id = $1;

-- name: TakePollVoters :many
-- Closing writes the voters anew for the same reason, by account.
DELETE FROM chat.poll_voters WHERE message_id = $1 RETURNING user_id;

-- name: InsertPollVoters :exec
INSERT INTO chat.poll_voters (message_id, user_id)
SELECT sqlc.arg(message_id)::uuid, v.user_id FROM unnest(sqlc.arg(voters)::uuid[]) AS v(user_id) ORDER BY v.user_id;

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
-- The anonymous polls among ids the caller voted on; the api's alone.
SELECT message_id FROM chat.poll_voters
WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) AND user_id = sqlc.arg(caller)::uuid;

-- name: AnonymousPollHasVotes :one
-- Whether someone voted on the anonymous poll, not who.
SELECT EXISTS (SELECT FROM chat.voted_anonymous_polls WHERE message_id = $1)::boolean;

-- name: LockPollsVotedBy :many
-- The anonymous polls a person voted on, locked before an erasure changes
-- them so a closing waits for it, with the sealed secret of those open.
SELECT p.message_id, p.secret FROM chat.anonymous_polls p
JOIN chat.poll_voters v ON v.message_id = p.message_id
WHERE v.user_id = $1
ORDER BY p.message_id
FOR UPDATE OF p;

-- name: DeleteVotesBy :exec
-- That an erased person voted goes, but on a message a hold covers; an
-- open poll counts them as erased, so its voters still match its counts.
WITH gone AS (
    DELETE FROM chat.poll_voters v USING chat.messages m
    WHERE v.message_id = m.id AND v.user_id = sqlc.arg(user_id)::uuid
      AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
          sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])
    RETURNING v.message_id
)
UPDATE chat.anonymous_polls p SET erased = p.erased + 1
FROM gone WHERE p.message_id = gone.message_id AND p.voters IS NULL;

-- name: PollsVotedBy :many
-- The anonymous polls a person voted on, for their export; not those of
-- deleted messages, as AnswersByUser.
SELECT v.message_id, m.channel_id FROM chat.poll_voters v
JOIN chat.messages m ON m.id = v.message_id
WHERE v.user_id = $1 AND m.deleted_at IS NULL
ORDER BY v.message_id;

-- name: OpenAnonymousPolls :many
-- The anonymous polls not closed yet, for closing them all before a
-- rollback (polls.Service.CloseAnonymous).
SELECT message_id FROM chat.polls WHERE ballot = 'anonymous' AND closed_at IS NULL
ORDER BY message_id LIMIT sqlc.arg(row_limit);

-- name: HeldAnonymousPolls :many
-- What a hold's export shows of the anonymous polls among ids: how many
-- voted at closing, the votes of each option, and who voted.
SELECT p.message_id, p.voters,
    coalesce((SELECT jsonb_object_agg(k.value, k.votes) FROM chat.poll_counters k
        WHERE k.message_id = p.message_id), '{}'::jsonb)::jsonb AS counts,
    coalesce((SELECT array_agg(v.user_id ORDER BY v.user_id) FROM chat.poll_voters v WHERE v.message_id = p.message_id), '{}')::uuid[] AS voter_ids
FROM chat.anonymous_polls p
WHERE p.message_id = ANY(sqlc.arg(ids)::uuid[]);
