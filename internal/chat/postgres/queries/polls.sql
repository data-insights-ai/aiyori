-- Polls (docs/explanation/documents-and-polls.md): what a poll adds to its message's form, and the
-- poll round's reads.

-- name: InsertPoll :exec
INSERT INTO chat.polls (message_id, multiple, votes, ballot, closes_at, remind_at, records_decision)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: PollsOf :many
SELECT * FROM chat.polls WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: PollForUpdate :one
SELECT * FROM chat.polls WHERE message_id = $1 FOR UPDATE;

-- name: PollCounts :many
-- The votes of each option value: the values a vote selected in the
-- form's field choice (chat.PollField).
SELECT a.message_id, v.value::text AS value, count(*)::integer AS votes
FROM chat.interaction_answers a
CROSS JOIN LATERAL jsonb_array_elements_text(coalesce(a."values" -> 'choice' -> 'selected', '[]'::jsonb)) AS v(value)
WHERE a.message_id = ANY(sqlc.arg(ids)::uuid[])
GROUP BY a.message_id, v.value;

-- name: MarkPollClosed :exec
UPDATE chat.polls SET closed_at = $2 WHERE message_id = $1;

-- name: MarkPollReminded :exec
UPDATE chat.polls SET reminded_at = $2 WHERE message_id = $1;

-- name: DuePolls :many
-- Polls not told closed whose closing or reminder is due, each along its
-- partial index (polls_closing, polls_reminding).
SELECT due.message_id FROM (
    SELECT p.message_id FROM chat.polls p
    WHERE p.closed_at IS NULL AND p.closes_at <= sqlc.arg(now)::timestamptz
    UNION
    SELECT p.message_id FROM chat.polls p
    WHERE p.closed_at IS NULL AND p.reminded_at IS NULL AND p.remind_at <= sqlc.arg(now)::timestamptz
) due
ORDER BY due.message_id
LIMIT sqlc.arg(row_limit);

-- name: PollsClosedAsForms :many
-- Polls not told closed whose form a release before polls closed; it
-- reads every open poll, so the round runs it seldom.
SELECT p.message_id FROM chat.polls p
JOIN chat.interactions i ON i.message_id = p.message_id
WHERE p.closed_at IS NULL AND i.closed_at IS NOT NULL
ORDER BY p.message_id
LIMIT sqlc.arg(row_limit);

-- name: PollAbstainers :many
-- The members of the poll's conversation who have not voted: no answer,
-- and on a closed anonymous poll no row in its voters. Of an open one
-- the api takes out those whose key is among its votes.
SELECT mb.user_id FROM chat.members mb
JOIN chat.messages m ON m.channel_id = mb.channel_id
WHERE m.id = sqlc.arg(message_id)::uuid
  AND NOT EXISTS (SELECT FROM chat.interaction_answers a WHERE a.message_id = m.id AND a.user_id = mb.user_id)
  AND NOT EXISTS (SELECT FROM chat.poll_voters v WHERE v.message_id = m.id AND v.user_id = mb.user_id)
ORDER BY mb.user_id;

-- name: WithholdReplacedAnswer :exec
-- A vote a later one replaces on a poll a hold covers leaves the chat for
-- the hold (ReplaceInteractionAnswer deletes it).
INSERT INTO chat.held_replaced_answers (message_id, user_id, action, "values", answered_at, replaced_at)
SELECT a.message_id, a.user_id, a.action, a."values", a.answered_at, sqlc.arg(replaced_at)::timestamptz
FROM chat.interaction_answers a
WHERE a.message_id = sqlc.arg(message_id)::uuid AND a.user_id = sqlc.arg(user_id)::uuid
ON CONFLICT DO NOTHING;

-- name: DeleteInteractionAnswer :exec
DELETE FROM chat.interaction_answers WHERE message_id = $1 AND user_id = $2;

-- name: ReplacedAnswersOf :many
SELECT * FROM chat.held_replaced_answers WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY answered_at, user_id;

-- name: ReleaseReplacedAnswers :exec
DELETE FROM chat.held_replaced_answers h USING chat.messages m
WHERE h.message_id = m.id
  AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]);
