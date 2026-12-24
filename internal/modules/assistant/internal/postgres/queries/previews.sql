-- name: PutAnswerPreview :exec
-- The work role keeps a held answer's finished text, once.
INSERT INTO assistant.answer_previews (reply_id, text, created_at) VALUES ($1, $2, $3)
ON CONFLICT (reply_id) DO NOTHING;

-- name: AnswerPreview :one
-- A held answer's text with the person its run's grant is for, whom the
-- api alone wrote.
SELECT p.reply_id, p.text, p.created_at, p.decision, p.decided_at, g.requested_by, g.assistant_id, g.channel_id
FROM assistant.answer_previews p JOIN assistant.run_tool_grants g ON g.run_id = p.reply_id
WHERE p.reply_id = $1;

-- name: DecideAnswerPreview :execrows
-- The person decides the text they saw, once.
UPDATE assistant.answer_previews SET decision = @decision, decided_at = @decided_at
WHERE reply_id = @reply_id AND decision IS NULL AND text = @text;

-- name: ForgetAnswerPreviewsOf :exec
-- A deleted account's previews go before its grants, which name it.
DELETE FROM assistant.answer_previews
WHERE reply_id IN (SELECT run_id FROM assistant.run_tool_grants WHERE requested_by = $1);

-- name: ForgetAnswerPreviewsBefore :exec
DELETE FROM assistant.answer_previews WHERE created_at < $1;

-- name: WakeGrant :one
-- What the api may grant the run a task wakes: the person and assistant
-- of the task, with the grant of the run that set it, or the task's own
-- key when the person set it through the API (person_set).
SELECT t.user_id, t.assistant_id, t.channel_id, t.key_id, t.person_set, t.set_by_run,
    g.requested_by AS grant_requested_by, g.assistant_id AS grant_assistant_id, g.channel_id AS grant_channel_id, g.key_id AS grant_key_id,
    g.contexts AS grant_contexts, g.workflow_id AS grant_workflow_id, g.run_depth AS grant_run_depth
FROM assistant.tasks t LEFT JOIN assistant.run_tool_grants g ON g.run_id = t.set_by_run
WHERE t.id = $1;
