-- Messages with buttons and forms: a message's interaction and the
-- answers to it, one per person.

-- name: InsertInteraction :exec
INSERT INTO chat.interactions (message_id, ui, people, per_person, closed_at, updated_at, wake_asked, wake_for, wake_key_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: InteractionForUpdate :one
SELECT * FROM chat.interactions WHERE message_id = $1 FOR UPDATE;

-- name: UpdateInteraction :exec
UPDATE chat.interactions
SET ui = $2, people = $3, closed_at = $4, updated_at = $5, wake_asked = $6, wake_for = $7, wake_key_id = $8
WHERE message_id = $1;

-- name: InteractionsOf :many
SELECT * FROM chat.interactions WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: InsertInteractionAnswer :execrows
-- A person answers once; the second answer changes nothing.
INSERT INTO chat.interaction_answers (message_id, user_id, action, "values", answered_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT DO NOTHING;

-- name: AnswerCounts :many
SELECT message_id, count(*) AS answers FROM chat.interaction_answers
WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) GROUP BY message_id;

-- name: LastAnswers :many
-- The newest answer of each message, without its values.
SELECT DISTINCT ON (message_id) message_id, user_id, action, answered_at FROM chat.interaction_answers
WHERE message_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY message_id, answered_at DESC, user_id;

-- name: AnswersOfUser :many
-- The caller's own answers to those of the ids.
SELECT * FROM chat.interaction_answers WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) AND user_id = sqlc.arg(user_id);

-- name: InteractionAnswerOf :one
SELECT * FROM chat.interaction_answers WHERE message_id = $1 AND user_id = $2;

-- name: InteractionAnswers :many
SELECT * FROM chat.interaction_answers WHERE message_id = $1 AND user_id > $2 ORDER BY user_id LIMIT $3;

-- name: DeleteInteractionAnswers :exec
DELETE FROM chat.interaction_answers WHERE message_id = $1;

-- name: DeleteInteraction :exec
DELETE FROM chat.interactions WHERE message_id = $1;

-- name: DeleteInteractionAnswersOf :exec
DELETE FROM chat.interaction_answers WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteInteractionsOf :exec
DELETE FROM chat.interactions WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: AnswersByUser :many
-- Not those of deleted messages, as ReactionsByUser.
SELECT a.* FROM chat.interaction_answers a JOIN chat.messages m ON m.id = a.message_id
WHERE a.user_id = $1 AND m.deleted_at IS NULL ORDER BY a.answered_at, a.message_id;

-- name: DeleteAnswersBy :exec
-- A person's answers go; those on a message a hold covers leave the chat
-- for the hold, as a deleted message's do (KeepDeletedAnswers).
WITH taken AS (
    DELETE FROM chat.interaction_answers a USING chat.messages m
    WHERE a.user_id = sqlc.arg(user_id)::uuid AND m.id = a.message_id
    RETURNING a.*, chat.held(m.channel_id, m.author_id, m.created_at,
        sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]) AS held
)
INSERT INTO chat.held_answers (message_id, user_id, action, "values", answered_at)
SELECT t.message_id, t.user_id, t.action, t."values", t.answered_at FROM taken t WHERE t.held
ON CONFLICT DO NOTHING;
