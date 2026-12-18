-- Anonymous polls (ADR 0038): who voted, without a time, and the choices
-- apart from it (migration 00053). A changeable choice is filed under
-- sha256(secret || voter id): only a statement that names the voter
-- finds it, and once closing deleted the secret nothing derives the key.
-- Only people vote, so every count is people's (polls.Vote).

-- name: InsertAnonymousPoll :exec
INSERT INTO chat.anonymous_polls (message_id, secret) VALUES ($1, sqlc.narg(secret)::bytea);

-- name: AddPollVoter :execrows
-- One vote per person; a second insert changes nothing.
INSERT INTO chat.poll_voters (message_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: CountPollChoice :exec
-- A final choice: an increment of each chosen option's counter.
INSERT INTO chat.poll_counters (message_id, value, votes)
SELECT DISTINCT sqlc.arg(message_id)::uuid, v.value, 1 FROM unnest(sqlc.arg(selected)::text[]) AS v(value)
ON CONFLICT (message_id, value) DO UPDATE SET votes = chat.poll_counters.votes + 1;

-- name: FilePollChoice :execrows
-- A changeable choice in place of the voter's earlier one; nothing once
-- the poll's secret is gone.
INSERT INTO chat.poll_choices (message_id, voter_key, selected)
SELECT p.message_id, sha256(p.secret || uuid_send(sqlc.arg(user_id)::uuid)), sqlc.arg(selected)::text[]
FROM chat.anonymous_polls p
WHERE p.message_id = sqlc.arg(message_id)::uuid AND p.secret IS NOT NULL
ON CONFLICT (message_id, voter_key) DO UPDATE SET selected = EXCLUDED.selected;

-- name: FoldPollChoices :exec
-- Closing: the filed choices join the counters and go.
WITH taken AS (DELETE FROM chat.poll_choices c WHERE c.message_id = sqlc.arg(message_id)::uuid RETURNING c.selected)
INSERT INTO chat.poll_counters (message_id, value, votes)
SELECT sqlc.arg(message_id)::uuid, s.value, count(*)::integer FROM taken t CROSS JOIN unnest(t.selected) AS s(value)
GROUP BY s.value
ON CONFLICT (message_id, value) DO UPDATE SET votes = chat.poll_counters.votes + EXCLUDED.votes;

-- name: ForgetPollSecret :execrows
-- Closing deletes the secret; no rows when it was gone already.
UPDATE chat.anonymous_polls SET secret = NULL WHERE message_id = $1 AND secret IS NOT NULL;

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
-- Closing keeps how many voted: what readers see from then on.
UPDATE chat.anonymous_polls SET voters = sqlc.arg(voters)::integer WHERE message_id = sqlc.arg(message_id)::uuid;

-- name: AnonymousTallies :many
-- How many voted on the anonymous polls among ids that closed (voters
-- NULL while open), the votes of each option, and whether the caller
-- voted.
SELECT p.message_id, p.voters,
    coalesce((SELECT jsonb_object_agg(k.value, k.votes) FROM chat.poll_counters k
        WHERE k.message_id = p.message_id), '{}'::jsonb)::jsonb AS counts,
    EXISTS (SELECT FROM chat.poll_voters v WHERE v.message_id = p.message_id AND v.user_id = sqlc.arg(caller)::uuid) AS voted
FROM chat.anonymous_polls p
WHERE p.message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: FoldChoicesOf :exec
-- An erased person's filed choices join their polls' counters, so they
-- still count and nothing names them.
WITH taken AS (
    DELETE FROM chat.poll_choices c USING chat.anonymous_polls p
    WHERE c.message_id = p.message_id AND p.secret IS NOT NULL
      AND c.voter_key = sha256(p.secret || uuid_send(sqlc.arg(user_id)::uuid))
    RETURNING c.message_id, c.selected
)
INSERT INTO chat.poll_counters (message_id, value, votes)
SELECT t.message_id, s.value, count(*)::integer FROM taken t CROSS JOIN unnest(t.selected) AS s(value)
GROUP BY t.message_id, s.value
ON CONFLICT (message_id, value) DO UPDATE SET votes = chat.poll_counters.votes + EXCLUDED.votes;

-- name: DeleteVotesBy :exec
-- That an erased person voted goes, but on a message a hold covers.
DELETE FROM chat.poll_voters v USING chat.messages m
WHERE v.message_id = m.id AND v.user_id = sqlc.arg(user_id)::uuid
  AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]);

-- name: PollsVotedBy :many
-- The anonymous polls a person voted on, for their export; not those of
-- deleted messages, as AnswersByUser.
SELECT v.message_id, m.channel_id FROM chat.poll_voters v
JOIN chat.messages m ON m.id = v.message_id
WHERE v.user_id = $1 AND m.deleted_at IS NULL
ORDER BY v.message_id;

-- name: HeldAnonymousPolls :many
-- What a hold's export shows of the anonymous polls among ids: how many
-- voted at closing, the votes of each option, and who voted.
SELECT p.message_id, p.voters,
    coalesce((SELECT jsonb_object_agg(k.value, k.votes) FROM chat.poll_counters k
        WHERE k.message_id = p.message_id), '{}'::jsonb)::jsonb AS counts,
    coalesce((SELECT array_agg(v.user_id ORDER BY v.user_id) FROM chat.poll_voters v WHERE v.message_id = p.message_id), '{}')::uuid[] AS voter_ids
FROM chat.anonymous_polls p
WHERE p.message_id = ANY(sqlc.arg(ids)::uuid[]);
