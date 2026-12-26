-- name: ShowAlert :exec
INSERT INTO delivery.alerts (id, user_id, channel_id, thread_root_id, message_id, shown_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id, channel_id) DO UPDATE SET id = excluded.id,
    thread_root_id = excluded.thread_root_id, message_id = excluded.message_id, shown_at = excluded.shown_at, read_at = NULL;

-- name: HasAlert :one
-- Every reading asks, and most find none: one lookup by the key.
SELECT EXISTS (SELECT 1 FROM delivery.alerts
    WHERE user_id = $1 AND channel_id = $2 AND thread_root_id IS NOT DISTINCT FROM sqlc.narg(thread_root_id)::uuid
    AND message_id <= sqlc.arg(up_to)::uuid AND read_at IS NULL);

-- name: ReadAlert :execrows
UPDATE delivery.alerts SET read_at = sqlc.arg(at)::timestamptz
WHERE user_id = $1 AND channel_id = $2 AND thread_root_id IS NOT DISTINCT FROM sqlc.narg(thread_root_id)::uuid
    AND message_id <= sqlc.arg(up_to)::uuid AND read_at IS NULL;

-- name: AlertsRead :many
SELECT id FROM delivery.alerts WHERE user_id = $1 AND read_at IS NOT NULL
ORDER BY read_at DESC, id DESC LIMIT sqlc.arg(max_rows)::integer;

-- name: ForgetAlerts :exec
DELETE FROM delivery.alerts WHERE user_id = $1 AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ClaimWithdrawal :execrows
-- Counts one more push that shows nothing; zero rows when the browser may
-- get none: its worker does not close alerts, it was not opened lately, or
-- it had its number. The count starts again a window after the last one,
-- once the browser was opened since.
UPDATE delivery.push_subscriptions SET
    withdrawn = CASE WHEN withdrawn_at <= sqlc.arg(window_start)::timestamptz AND renewed_at > withdrawn_at
        THEN 1 ELSE withdrawn + 1 END,
    withdrawn_at = sqlc.arg(at)::timestamptz
WHERE id = $1 AND withdraws_at = renewed_at AND renewed_at > sqlc.arg(renewed_after)::timestamptz
    AND (withdrawn < sqlc.arg(max_count)::smallint
        OR withdrawn_at <= sqlc.arg(window_start)::timestamptz AND renewed_at > withdrawn_at);

-- name: PruneAlerts :execrows
-- The outer check repeats the age: an alert that replaced one while the
-- delete waited on its row is kept.
DELETE FROM delivery.alerts o WHERE o.shown_at < sqlc.arg(before)::timestamptz AND (o.user_id, o.channel_id) IN (
    SELECT a.user_id, a.channel_id FROM delivery.alerts a WHERE a.shown_at < sqlc.arg(before)::timestamptz
    LIMIT sqlc.arg(batch)::integer);

-- name: DeleteAlertsOf :exec
DELETE FROM delivery.alerts WHERE user_id = $1;
