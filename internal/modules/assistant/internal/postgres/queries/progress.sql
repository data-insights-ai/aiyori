-- name: KeepProgress :exec
INSERT INTO assistant.answer_progress (reply_id, requested_by, confirmation_id, turns, text, usage, began, kept_at)
VALUES (@reply_id, @requested_by, sqlc.narg(confirmation_id)::uuid, @turns, @text, @usage, @began, @kept_at)
ON CONFLICT (reply_id) DO UPDATE SET requested_by = excluded.requested_by, confirmation_id = excluded.confirmation_id,
    turns = excluded.turns, text = excluded.text, usage = excluded.usage, began = excluded.began, kept_at = excluded.kept_at;

-- name: Progress :one
SELECT * FROM assistant.answer_progress WHERE reply_id = $1;

-- name: SettleProgress :exec
-- The run's row holds what the calls so far used, in the transaction that
-- adds it: a job that goes on adds only its own.
UPDATE assistant.answer_progress SET usage = NULL WHERE reply_id = $1;

-- name: TakeProgressUsage :execrows
-- Whoever ends or goes on with a run records what was kept of it: one does.
UPDATE assistant.answer_progress SET usage = NULL WHERE reply_id = @reply_id AND kept_at = @kept_at AND usage IS NOT NULL;

-- name: KeepDecided :exec
-- The usage stays: what the run that asked used, if a crash kept it from
-- the run's row.
INSERT INTO assistant.answer_progress (reply_id, requested_by, confirmation_id, turns, text, began, kept_at)
VALUES (@reply_id, @requested_by, sqlc.arg(confirmation_id)::uuid, @turns, @text, false, @kept_at)
ON CONFLICT (reply_id) DO UPDATE SET confirmation_id = excluded.confirmation_id, turns = excluded.turns, text = excluded.text,
    began = false, kept_at = excluded.kept_at;

-- name: DropProgress :exec
-- Only what the attempt after that confirmation kept: a decision's job may
-- have replaced it with its own.
DELETE FROM assistant.answer_progress
WHERE reply_id = @reply_id AND confirmation_id IS NOT DISTINCT FROM sqlc.narg(confirmation_id)::uuid;

-- name: LeftProgress :many
SELECT p.reply_id, p.requested_by, r.assistant_id
FROM assistant.answer_progress p JOIN assistant.runs r ON r.id = p.reply_id
WHERE p.kept_at < sqlc.arg(before)::timestamptz
ORDER BY p.kept_at;

-- name: PruneProgress :exec
DELETE FROM assistant.answer_progress WHERE kept_at < sqlc.arg(before)::timestamptz;

-- name: DeleteProgressOf :exec
-- A deleted account's: the job that would go on finds nobody who asked.
DELETE FROM assistant.answer_progress WHERE requested_by = $1;
