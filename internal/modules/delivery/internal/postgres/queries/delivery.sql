-- name: ChoiceOf :one
SELECT * FROM delivery.choices WHERE user_id = $1;

-- name: ChoicesOf :many
SELECT * FROM delivery.choices WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: AddDefaultChoice :exec
-- A person's row before their first change, so the change can lock it.
INSERT INTO delivery.choices (user_id, updated_at) VALUES ($1, $2)
ON CONFLICT (user_id) DO NOTHING;

-- name: ChoiceForUpdate :one
SELECT * FROM delivery.choices WHERE user_id = $1 FOR UPDATE;

-- name: SaveChoice :exec
UPDATE delivery.choices SET
    push = $2, digest_hour = $3, digest_address_hash = $4, digest_token_hash = $5, digest_token_address = $6,
    digest_token_sent_at = $7, digest_sent_on = $8, updated_at = $9, missed_minutes = $10, push_delay_seconds = $11,
    mail_refused_at = $12, mail_refused_address = $13
WHERE user_id = $1;

-- name: DigestsOn :many
-- Whose digest or missed mail may be due: on, with a confirmed address.
SELECT * FROM delivery.choices
WHERE (digest_hour IS NOT NULL OR missed_minutes IS NOT NULL) AND digest_address_hash IS NOT NULL;

-- name: ClaimDigest :execrows
-- One replica sends a person's digest of a day: the one that moves the
-- day forward.
UPDATE delivery.choices SET digest_sent_on = sqlc.arg(day)::date
WHERE user_id = $1 AND (digest_sent_on IS NULL OR digest_sent_on < sqlc.arg(day)::date);

-- name: ReleaseDigest :exec
-- A digest that could not be sent may go again that day.
UPDATE delivery.choices SET digest_sent_on = sqlc.narg(previous)::date
WHERE user_id = $1 AND digest_sent_on = sqlc.arg(day)::date;

-- name: ClaimMissed :execrows
-- One replica mails a person's missed window: the one that moves its end
-- forward.
UPDATE delivery.choices SET missed_sent_at = sqlc.arg(until)::timestamptz
WHERE user_id = $1 AND (missed_sent_at IS NULL OR missed_sent_at < sqlc.arg(until)::timestamptz);

-- name: RestartMissed :exec
-- The missed windows of the people using Aiyori start again at until, in
-- one statement a round.
UPDATE delivery.choices SET missed_sent_at = sqlc.arg(until)::timestamptz
WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND (missed_sent_at IS NULL OR missed_sent_at < sqlc.arg(until)::timestamptz);

-- name: ReleaseMissed :exec
-- A missed mail that could not be sent may go again.
UPDATE delivery.choices SET missed_sent_at = sqlc.narg(previous)::timestamptz
WHERE user_id = $1 AND missed_sent_at = sqlc.arg(until)::timestamptz;

-- name: DeleteChoiceOf :exec
DELETE FROM delivery.choices WHERE user_id = $1;

-- name: SavePushSubscription :one
-- A known endpoint of the same account is renewed; its id stays. One
-- another account holds is not touched: no row comes back.
INSERT INTO delivery.push_subscriptions (id, user_id, endpoint, p256dh, auth, created_at, renewed_at, withdraws_at)
VALUES ($1, $2, $3, $4, $5, $6, $6, CASE WHEN sqlc.arg(withdraws)::boolean THEN $6::timestamptz END)
ON CONFLICT (endpoint) DO UPDATE SET
    p256dh = excluded.p256dh, auth = excluded.auth, renewed_at = excluded.renewed_at, withdraws_at = excluded.withdraws_at
WHERE delivery.push_subscriptions.user_id = excluded.user_id
RETURNING *;

-- name: TrimPushSubscriptions :exec
-- A person keeps the newest renewed ones only.
DELETE FROM delivery.push_subscriptions AS s
WHERE s.user_id = sqlc.arg(user_id)::uuid AND s.id NOT IN (
    SELECT k.id FROM delivery.push_subscriptions AS k WHERE k.user_id = sqlc.arg(user_id)::uuid
    ORDER BY k.renewed_at DESC, k.id DESC LIMIT sqlc.arg(keep)::integer);

-- name: PushSubscriptionsOf :many
SELECT * FROM delivery.push_subscriptions WHERE user_id = $1 ORDER BY renewed_at DESC, id DESC;

-- name: DeletePushSubscription :execrows
DELETE FROM delivery.push_subscriptions WHERE id = $1 AND user_id = $2;

-- name: DeletePushEndpoint :exec
-- A push service said the subscription is gone (404, 410).
DELETE FROM delivery.push_subscriptions WHERE id = $1;

-- name: DeletePushSubscriptionsOf :exec
DELETE FROM delivery.push_subscriptions WHERE user_id = $1;

-- name: PrunePushSubscriptions :execrows
-- The outer check repeats the age: a subscription renewed while the
-- delete waited on its row is kept.
DELETE FROM delivery.push_subscriptions o WHERE o.renewed_at < sqlc.arg(renewed_before)::timestamptz AND o.id IN (
    SELECT s.id FROM delivery.push_subscriptions s WHERE s.renewed_at < sqlc.arg(renewed_before)::timestamptz
    LIMIT sqlc.arg(batch)::integer);

-- name: ClaimPush :execrows
-- Zero rows when the person's browsers got the push before.
INSERT INTO delivery.pushed (user_id, about, pushed_at) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: ReleasePush :exec
-- A push no push service took may go again.
DELETE FROM delivery.pushed WHERE user_id = $1 AND about = $2;

-- name: PrunePushed :execrows
DELETE FROM delivery.pushed WHERE (user_id, about) IN (
    SELECT user_id, about FROM delivery.pushed WHERE pushed_at < sqlc.arg(before)::timestamptz
    LIMIT sqlc.arg(batch)::integer);

-- name: DeletePushedOf :exec
DELETE FROM delivery.pushed WHERE user_id = $1;
