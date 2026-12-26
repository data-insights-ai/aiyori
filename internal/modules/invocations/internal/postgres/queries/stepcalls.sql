-- The calls a workflow's agent step made of an agent that runs outside:
-- those a message asked (a hosted agent's step asks without one).

-- name: StepCalls :many
-- By invocations_agent; an agent has few of them.
SELECT * FROM invocations.invocations
WHERE agent_id = sqlc.arg(agent) AND created_at >= sqlc.arg(since) AND trigger = 'workflow' AND message_id IS NOT NULL
ORDER BY created_at, id;

-- name: StepQuestions :many
SELECT id, message_id::uuid AS message_id FROM invocations.invocations
WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND trigger = 'workflow' AND message_id IS NOT NULL;

-- name: OpenStepCalls :many
SELECT * FROM invocations.invocations
WHERE message_id = sqlc.arg(message) AND closed_at IS NULL AND trigger = 'workflow'
ORDER BY created_at, id;

-- name: AnswerStepCall :execrows
UPDATE invocations.invocations SET answer_id = sqlc.arg(answer)::uuid, outcome = 'answered', closed_at = sqlc.arg(at)::timestamptz
WHERE id = sqlc.arg(id) AND closed_at IS NULL;

-- name: AnswerTo :one
-- By invocations_agent, as StepCalls.
SELECT answer_id::uuid AS answer_id FROM invocations.invocations
WHERE agent_id = sqlc.arg(agent) AND created_at >= sqlc.arg(since) AND channel_id = sqlc.arg(channel)::uuid
    AND reply_id = sqlc.arg(reply)::uuid AND answer_id IS NOT NULL;

-- name: LapseStepCalls :many
UPDATE invocations.invocations SET outcome = 'timedOut', closed_at = sqlc.arg(at)::timestamptz
WHERE closed_at IS NULL AND trigger = 'workflow' AND member AND message_id IS NOT NULL AND created_at < sqlc.arg(before)::timestamptz
RETURNING id;
