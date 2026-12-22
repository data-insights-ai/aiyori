-- name: Hooks :many
SELECT * FROM assistant.hooks WHERE scope = $1 AND owner_id = $2 ORDER BY created_at, id;

-- name: HookOwners :many
-- How many hooks each owner of a scope holds, the most first.
SELECT owner_id, count(*)::int AS hooks FROM assistant.hooks
WHERE scope = $1
GROUP BY owner_id
ORDER BY count(*) DESC, owner_id;

-- name: BoundHooks :many
-- The hooks a run passes: the organization's, its assistant's, and its
-- channel's or person's (a zero id names none), and the trust rules of
-- the person who asked, which hold wherever they ask (docs/explanation/trust-rules.md).
SELECT * FROM assistant.hooks
WHERE scope = 'organization'
    OR (scope = 'assistant' AND owner_id = sqlc.arg(assistant_id)::uuid)
    OR (scope = 'channel' AND owner_id = sqlc.arg(channel_id)::uuid)
    OR (scope = 'person' AND owner_id = sqlc.arg(person_id)::uuid)
    OR (scope = 'person' AND action = 'trust' AND owner_id = sqlc.arg(asker_id)::uuid)
ORDER BY created_at, id;

-- name: Hook :one
SELECT * FROM assistant.hooks WHERE id = $1;

-- name: InsertHook :exec
INSERT INTO assistant.hooks (id, scope, owner_id, name, action, tools, targets, pattern, max_chars, priority, mode, created_by, created_at,
    level, channel_id, unattended, guards, calls_per_hour, external_per_hour, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20);

-- name: DeleteNamedHook :exec
-- The hook a trust rule of the same name replaces.
DELETE FROM assistant.hooks WHERE scope = $1 AND owner_id = $2 AND name = $3;

-- name: TrustPolicy :one
SELECT * FROM assistant.trust_policy;

-- name: SetTrustPolicy :exec
INSERT INTO assistant.trust_policy (max_levels, blanket, internal_mail_only, internal_domains, rule_days, calls_per_hour,
    external_per_hour, unattended, updated_by, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (id) DO UPDATE SET max_levels = excluded.max_levels, blanket = excluded.blanket,
    internal_mail_only = excluded.internal_mail_only, internal_domains = excluded.internal_domains, rule_days = excluded.rule_days,
    calls_per_hour = excluded.calls_per_hour, external_per_hour = excluded.external_per_hour, unattended = excluded.unattended,
    updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: LockTrustUses :exec
-- Holds a trust rule's uses until the transaction ends, so two calls
-- under it count one after the other against its rate caps.
SELECT pg_advisory_xact_lock(hashtextextended('assistant.trust_uses:' || sqlc.arg(hook_id)::uuid::text, 0));

-- name: TrustUsed :one
-- The calls a trust rule let run since a time, and their outside
-- recipients.
SELECT count(*)::int AS calls, coalesce(sum(external), 0)::int AS external FROM assistant.trust_uses
WHERE hook_id = $1 AND used_at > sqlc.arg(since)::timestamptz;

-- name: UseTrust :exec
-- Records a call a trust rule let run and drops the rule's uses older
-- than an hour before it, which no rate cap counts.
WITH gone AS (
    DELETE FROM assistant.trust_uses WHERE hook_id = $1 AND used_at < sqlc.arg(used_at)::timestamptz - interval '1 hour'
)
INSERT INTO assistant.trust_uses (hook_id, used_at, external) VALUES ($1, sqlc.arg(used_at)::timestamptz, $2);

-- name: DeleteHook :execrows
DELETE FROM assistant.hooks WHERE id = $1;

-- name: SupersedeConfirmations :exec
-- A new confirmation of a reply ends the one that waited before, and
-- drops the rounds it kept.
UPDATE assistant.confirmations SET state = 'expired', decided_at = sqlc.arg(at)::timestamptz, turns = '[]', wake = NULL
WHERE reply_id = $1 AND state = 'pending';

-- name: InsertConfirmation :exec
INSERT INTO assistant.confirmations (id, reply_id, message_id, channel_id, thread_root_id, assistant_id, requested_by, asked,
    call, turns, target, hook_id, state, created_at, expires_at, kind, reads_channel, agent_depth, wake, key_id, ask)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 'pending', $13, $14, $15, $16, $17, $18, $19, $20);

-- name: LatestConfirmation :one
SELECT * FROM assistant.confirmations WHERE reply_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: Confirmation :one
SELECT * FROM assistant.confirmations WHERE id = $1;

-- name: PendingConfirmations :many
SELECT * FROM assistant.confirmations
WHERE requested_by = $1 AND state = 'pending' AND kind = 'person' AND expires_at > sqlc.arg(at)::timestamptz
ORDER BY created_at, id
LIMIT 100;

-- name: DecideConfirmation :execrows
-- A person decides, with whether its script may read the run's channel,
-- or answers the question it asks, on exactly the row the api read and
-- showed: its call, the answer it waits in, the conversation, asker and
-- time (another written in its place decides nothing). A yes names who
-- gave it (confirmed_by), which only this query writes.
UPDATE assistant.confirmations SET state = $2, decided_at = sqlc.arg(at)::timestamptz, read_granted = sqlc.arg(read_granted)::boolean,
    answer = sqlc.arg(answer)::text, confirmed_by = sqlc.narg(confirmed_by)::uuid
WHERE id = $1 AND state = 'pending' AND call = sqlc.arg(call)::jsonb AND reply_id = sqlc.arg(reply_id)::uuid
    AND channel_id = sqlc.arg(channel_id)::uuid AND requested_by = sqlc.arg(requested_by)::uuid
    AND created_at = sqlc.arg(created_at)::timestamptz;

-- name: SpendConfirmation :execrows
-- The api runs the call a person confirmed once: a yes it wrote
-- (confirmed_by) and has not spent.
UPDATE assistant.confirmations SET spent_at = sqlc.arg(at)::timestamptz
WHERE id = $1 AND state = 'confirmed' AND kind = 'person' AND confirmed_by IS NOT NULL AND spent_at IS NULL;

-- name: SettleSandboxConfirmation :execrows
-- A run that ended decides the confirmation its answer waits on.
UPDATE assistant.confirmations SET state = 'confirmed', decided_at = sqlc.arg(at)::timestamptz, wake = NULL
WHERE id = $1 AND state = 'pending' AND kind = 'sandbox';

-- name: ExpireConfirmation :execrows
-- A confirmation nobody decided in time ends, and drops the rounds it kept.
UPDATE assistant.confirmations SET state = 'expired', decided_at = sqlc.arg(at)::timestamptz, turns = '[]', wake = NULL
WHERE id = $1 AND state = 'pending';

-- name: TakeConfirmation :execrows
-- One job takes a decided confirmation to resume its answer, once; the
-- rounds it kept go to that job only.
UPDATE assistant.confirmations SET resumed_at = sqlc.arg(at)::timestamptz, resumed_by = sqlc.arg(resumed_by)::text, turns = '[]', wake = NULL
WHERE id = $1 AND resumed_at IS NULL AND state IN ('confirmed', 'refused');

-- name: ExpiredConfirmations :many
SELECT * FROM assistant.confirmations
WHERE state = 'pending' AND expires_at <= sqlc.arg(at)::timestamptz
ORDER BY expires_at, id
LIMIT $1;

-- name: PruneConfirmations :exec
-- Decided and expired confirmations are kept a while for the person's
-- view of the thread, not for ever: the call's input is the model's.
DELETE FROM assistant.confirmations WHERE created_at < sqlc.arg(before)::timestamptz AND state <> 'pending';

-- name: ConfirmationsBy :many
-- Every confirmation a person was asked for, for their data export; the
-- prune keeps them few.
SELECT * FROM assistant.confirmations WHERE requested_by = $1 ORDER BY created_at, id;

-- name: DeletePersonHooks :exec
DELETE FROM assistant.hooks WHERE scope = 'person' AND owner_id = $1;

-- name: DeleteDecidedConfirmationsBy :exec
DELETE FROM assistant.confirmations WHERE requested_by = $1 AND state <> 'pending';

-- name: EndConfirmationsBy :exec
-- A deleted account's waiting calls end at once and name nobody; the work
-- role's sweep closes their answers as not confirmed.
UPDATE assistant.confirmations
SET expires_at = least(expires_at, sqlc.arg(at)::timestamptz), requested_by = '00000000-0000-0000-0000-000000000000', key_id = NULL, turns = '[]', wake = NULL
WHERE requested_by = $1 AND state = 'pending';

-- name: DropDecidedTurns :exec
-- A decided call whose answer no job resumes any more keeps the answer's
-- rounds no longer than the answer could be resumed.
UPDATE assistant.confirmations SET turns = '[]', wake = NULL
WHERE decided_at < sqlc.arg(before)::timestamptz AND state IN ('confirmed', 'refused') AND (turns <> '[]'::jsonb OR wake IS NOT NULL);

