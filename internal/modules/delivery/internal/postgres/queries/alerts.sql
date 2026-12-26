-- name: ShowAlert :exec
INSERT INTO delivery.alerts (user_id, channel_id, thread_root_id, message_id, shown_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, channel_id) DO UPDATE SET
    thread_root_id = excluded.thread_root_id, message_id = excluded.message_id, shown_at = excluded.shown_at, read_at = NULL;

-- name: ReadAlert :execrows
-- Every reading runs it, and most find no alert: one lookup by the key.
UPDATE delivery.alerts SET read_at = sqlc.arg(at)::timestamptz
WHERE user_id = $1 AND channel_id = $2 AND thread_root_id IS NOT DISTINCT FROM sqlc.narg(thread_root_id)::uuid
    AND message_id <= sqlc.arg(up_to)::uuid AND read_at IS NULL;

-- name: AlertsRead :many
SELECT message_id FROM delivery.alerts WHERE user_id = $1 AND read_at IS NOT NULL
ORDER BY read_at DESC, message_id DESC LIMIT sqlc.arg(max_rows)::integer;

-- name: ForgetAlerts :exec
DELETE FROM delivery.alerts WHERE user_id = $1 AND message_id = ANY(sqlc.arg(message_ids)::uuid[]);

-- name: ClaimWithdrawal :execrows
-- Counts one more push that shows nothing; zero rows when the browser may
-- get none: it did not say it closes alerts, it was not opened lately, or
-- it had its number. The count starts again once the window is over and
-- the browser was opened since it began.
UPDATE delivery.push_subscriptions SET
    withdrawn = CASE WHEN withdrawn_since < sqlc.arg(window_start)::timestamptz AND renewed_at > withdrawn_since
        THEN 1 ELSE withdrawn + 1 END,
    withdrawn_since = CASE WHEN withdrawn_since IS NULL
        OR withdrawn_since < sqlc.arg(window_start)::timestamptz AND renewed_at > withdrawn_since
        THEN sqlc.arg(at)::timestamptz ELSE withdrawn_since END
WHERE id = $1 AND withdraws AND renewed_at > sqlc.arg(renewed_after)::timestamptz
    AND (withdrawn < sqlc.arg(max_count)::smallint
        OR withdrawn_since < sqlc.arg(window_start)::timestamptz AND renewed_at > withdrawn_since);

-- name: PruneAlerts :execrows
DELETE FROM delivery.alerts WHERE (user_id, channel_id) IN (
    SELECT user_id, channel_id FROM delivery.alerts WHERE shown_at < sqlc.arg(before)::timestamptz
    LIMIT sqlc.arg(batch)::integer);

-- name: DeleteAlertsOf :exec
DELETE FROM delivery.alerts WHERE user_id = $1;
