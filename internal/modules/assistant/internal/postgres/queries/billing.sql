-- name: Policy :one
SELECT policy FROM assistant.billing;

-- name: SetPolicy :exec
INSERT INTO assistant.billing (policy, updated_by, updated_at) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET policy = excluded.policy, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: InsertKey :exec
INSERT INTO assistant.keys (id, scope, owner_id, provider, sealed, last4, monthly_limit_micros, person_limit_micros,
    created_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: Key :one
SELECT id, scope, owner_id, provider, last4, monthly_limit_micros, person_limit_micros, created_by, created_at, updated_at
FROM assistant.keys WHERE id = $1;

-- name: KeysOfScope :many
SELECT id, scope, owner_id, provider, last4, monthly_limit_micros, person_limit_micros, created_by, created_at, updated_at
FROM assistant.keys WHERE scope = $1 ORDER BY created_at, id;

-- name: KeysOfOwners :many
SELECT id, scope, owner_id, provider, last4, monthly_limit_micros, person_limit_micros, created_by, created_at, updated_at
FROM assistant.keys WHERE scope = $1 AND owner_id = ANY(@owners::uuid[]) ORDER BY created_at, id;

-- name: Sealed :one
SELECT sealed FROM assistant.keys WHERE id = $1;

-- name: ReplaceSecret :execrows
UPDATE assistant.keys SET sealed = $2, last4 = $3, updated_at = $4 WHERE id = $1;

-- name: SetLimits :execrows
UPDATE assistant.keys SET monthly_limit_micros = $2, person_limit_micros = $3, updated_at = $4 WHERE id = $1;

-- name: DeleteKey :execrows
DELETE FROM assistant.keys WHERE id = $1;

-- name: PersonLimits :many
SELECT * FROM assistant.person_limits ORDER BY user_id;

-- name: PersonLimit :one
SELECT monthly_limit_micros FROM assistant.person_limits WHERE user_id = $1;

-- name: SetPersonLimit :exec
INSERT INTO assistant.person_limits (user_id, monthly_limit_micros, updated_by, updated_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id) DO UPDATE SET monthly_limit_micros = excluded.monthly_limit_micros,
    updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: DeletePersonLimit :execrows
DELETE FROM assistant.person_limits WHERE user_id = $1;

-- name: Spent :one
-- What a key paid in a span, of one person's runs when person is set;
-- without a key id, what the configured fallback key paid.
SELECT coalesce(round(sum(cost_usd) * 1000000), 0)::bigint FROM assistant.runs
WHERE (key_id = sqlc.narg(key_id)::uuid OR (sqlc.narg(key_id)::uuid IS NULL AND key_id IS NULL AND key_scope = 'organization'))
    AND started_at >= @from_time AND started_at < @to_time
    AND (sqlc.narg(person)::uuid IS NULL OR requested_by = sqlc.narg(person)::uuid);

-- name: UsageByPerson :many
SELECT requested_by::text AS grp, ''::text AS provider, count(*) AS runs, coalesce(sum(input_tokens), 0)::bigint AS input_tokens,
    coalesce(sum(output_tokens), 0)::bigint AS output_tokens, coalesce(round(sum(cost_usd) * 1000000), 0)::bigint AS cost
FROM assistant.runs
WHERE started_at >= $1 AND started_at < $2 AND (sqlc.narg(person)::uuid IS NULL OR requested_by = sqlc.narg(person)::uuid)
GROUP BY requested_by ORDER BY cost DESC, grp;

-- name: UsageByChannel :many
-- An evaluation's runs have no channel: they are one row, evaluations;
-- so are the searches through the API, searches.
SELECT coalesce(channel_id::text, CASE WHEN trigger = 'search' THEN 'searches' ELSE 'evaluations' END)::text AS grp, ''::text AS provider, count(*) AS runs, coalesce(sum(input_tokens), 0)::bigint AS input_tokens,
    coalesce(sum(output_tokens), 0)::bigint AS output_tokens, coalesce(round(sum(cost_usd) * 1000000), 0)::bigint AS cost
FROM assistant.runs
WHERE started_at >= $1 AND started_at < $2 AND (sqlc.narg(person)::uuid IS NULL OR requested_by = sqlc.narg(person)::uuid)
GROUP BY grp ORDER BY cost DESC, grp;

-- name: UsageByModel :many
SELECT model AS grp, provider, count(*) AS runs, coalesce(sum(input_tokens), 0)::bigint AS input_tokens,
    coalesce(sum(output_tokens), 0)::bigint AS output_tokens, coalesce(round(sum(cost_usd) * 1000000), 0)::bigint AS cost
FROM assistant.runs
WHERE started_at >= $1 AND started_at < $2 AND (sqlc.narg(person)::uuid IS NULL OR requested_by = sqlc.narg(person)::uuid)
GROUP BY provider, model ORDER BY cost DESC, grp;

-- name: SearchModel :one
-- The organization's embedding model; NULLs while the search is off.
SELECT provider, model FROM assistant.search_settings;

-- name: SetSearchModel :exec
INSERT INTO assistant.search_settings (provider, model, updated_by, updated_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (id) DO UPDATE SET provider = excluded.provider, model = excluded.model, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: BusiestRequesters :many
-- The people who started the most runs since a time, as RunsSince counts
-- them for AI_RUNS_PER_PERSON_PER_HOUR.
SELECT requested_by AS id, count(*)::integer AS used FROM assistant.runs
WHERE started_at >= sqlc.arg(since) AND trigger NOT IN ('evaluation', 'embed', 'search')
GROUP BY requested_by ORDER BY used DESC, requested_by LIMIT sqlc.arg(max);
