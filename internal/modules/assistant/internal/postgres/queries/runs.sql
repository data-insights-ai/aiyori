-- name: StartRun :exec
-- A retried job runs again on the same row: it keeps when the run started
-- and what the attempts before used.
INSERT INTO assistant.runs (id, assistant_id, channel_id, message_id, requested_by, trigger, payer, state, started_at, event_rule_id, workflow_run_id,
    billed_channel_id)
VALUES (@id, @assistant_id, sqlc.narg(channel_id)::uuid, sqlc.narg(message_id)::uuid, @requested_by, @trigger, @payer, 'writing', @started_at,
    sqlc.narg(event_rule_id)::uuid, sqlc.narg(workflow_run_id)::uuid, sqlc.narg(billed_channel_id)::uuid)
ON CONFLICT (id) DO UPDATE SET state = 'writing', problem = NULL, finished_at = NULL;

-- name: FinishRun :exec
-- Usage adds up: each attempt of a retried job is a call that is paid for.
UPDATE assistant.runs
SET state = $2, problem = $3, model = coalesce(nullif(@model::text, ''), model),
    input_tokens = input_tokens + @input_tokens::integer, output_tokens = output_tokens + @output_tokens::integer,
    cache_read_tokens = cache_read_tokens + @cache_read_tokens::integer,
    cache_write_tokens = cache_write_tokens + @cache_write_tokens::integer,
    cost_usd = cost_usd + @cost_usd::float8, finished_at = $4,
    -- An attempt that no key paid keeps the key of one before, and one that
    -- billing did not reach its side.
    key_id = coalesce(sqlc.narg(key_id)::uuid, key_id), key_scope = coalesce(sqlc.narg(key_scope)::text, key_scope),
    payer = coalesce(nullif(@payer::text, ''), payer),
    provider = coalesce(nullif(@provider::text, ''), provider),
    -- A run that once failed to write its summary keeps saying so.
    compaction_failed = compaction_failed OR @compaction_failed::boolean,
    -- The version that answered, and every skill and tool an attempt used.
    assistant_version = coalesce(sqlc.narg(assistant_version)::integer, assistant_version),
    skills = ARRAY(SELECT DISTINCT unnest(skills || @skills::text[]) ORDER BY 1),
    tools = ARRAY(SELECT DISTINCT unnest(tools || @tools::text[]) ORDER BY 1)
WHERE id = $1;

-- name: EndRun :execrows
UPDATE assistant.runs SET state = @state, problem = sqlc.narg(problem), finished_at = @finished_at WHERE id = @id AND state = 'writing';

-- name: LockRuns :exec
-- Serializes the start of one person's runs, or of one channel's observe
-- runs, until the transaction ends, so counting them and adding one is a
-- single step on every replica.
SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0));

-- name: RunExists :one
SELECT EXISTS (SELECT 1 FROM assistant.runs WHERE id = $1);

-- name: RunsSince :one
-- How many runs a person started since a time; an evaluation's runs are
-- limited by AI_EVALUATIONS_PER_PERSON_PER_HOUR instead, the workspace
-- search's by AI_SEARCHES_PER_PERSON_PER_HOUR (SearchesSince).
SELECT count(*) FROM assistant.runs WHERE requested_by = $1 AND started_at >= $2 AND trigger NOT IN ('evaluation', 'embed', 'search');

-- name: SearchesSince :one
-- How many workspace searches a person started through the API since a time.
SELECT count(*) FROM assistant.runs
WHERE requested_by = $1 AND started_at >= $2 AND trigger = 'search' AND assistant_id = '00000000-0000-0000-0000-000000000000';

-- name: ObserveRunsSince :one
-- How many runs of an observe trigger a channel had after a time, and
-- when the oldest of them started: an hour after it, one more may run.
SELECT count(*) AS runs, coalesce(min(started_at), @since::timestamptz)::timestamptz AS oldest FROM assistant.runs
WHERE channel_id = @channel_id AND trigger = @trigger AND started_at > @since::timestamptz;

-- name: Run :one
SELECT id, assistant_id, channel_id, message_id, requested_by, trigger, payer, state, problem, model, input_tokens,
    output_tokens, cache_read_tokens, cache_write_tokens, cost_usd::float8 AS cost_usd, started_at, finished_at, key_id, key_scope, provider,
    compaction_failed, assistant_version, skills, tools, event_rule_id, workflow_run_id, billed_channel_id
FROM assistant.runs WHERE id = $1;

-- name: WorkflowRunCosts :many
-- What the assistant steps of workflow runs cost, each run's summed.
SELECT workflow_run_id::uuid AS workflow_run_id, sum(cost_usd)::float8 AS cost_usd
FROM assistant.runs WHERE workflow_run_id = ANY(@ids::uuid[])
GROUP BY workflow_run_id;

-- name: RunsByRequester :many
-- A person's runs older than the cursor, newest first, for their export.
SELECT id, assistant_id, channel_id, message_id, trigger, payer, state, model, input_tokens, output_tokens,
    cache_read_tokens, cache_write_tokens, cost_usd::float8 AS cost_usd, started_at, finished_at
FROM assistant.runs WHERE requested_by = $1 AND id < $2 ORDER BY id DESC LIMIT $3;

-- name: PutToolGrant :exec
-- What the api lets a run's module tools do (moduletools): written by the
-- api only, when it starts the run or queues its job, once.
INSERT INTO assistant.run_tool_grants (run_id, requested_by, assistant_id, channel_id, contexts, draft_contexts, message_id, key_id, woken, woken_from, person_set,
    workflow_id, run_depth, created_at, expires_at)
VALUES (@run_id, @requested_by, @assistant_id, sqlc.narg(channel_id)::uuid, @contexts, @draft_contexts, sqlc.narg(message_id)::uuid, sqlc.narg(key_id)::uuid, @woken,
    sqlc.narg(woken_from)::uuid, @person_set, sqlc.narg(workflow_id)::uuid, sqlc.narg(run_depth)::integer, @created_at, @expires_at)
ON CONFLICT (run_id) DO NOTHING;

-- name: ExtendToolGrant :exec
-- A resumed answer runs again: its grant lasts as long once more.
UPDATE assistant.run_tool_grants SET expires_at = greatest(expires_at, @expires_at) WHERE run_id = @run_id;

-- name: ToolGrant :one
SELECT run_id, requested_by, assistant_id, channel_id, contexts, draft_contexts, message_id, key_id, woken, woken_from, person_set, workflow_id, run_depth, expires_at
FROM assistant.run_tool_grants WHERE run_id = $1;

-- name: ForgetToolGrantsOf :exec
DELETE FROM assistant.run_tool_grants WHERE requested_by = $1;

-- name: ForgetToolGrantsBefore :exec
-- A grant serves its run while it writes; past the runs' retention it
-- goes, unless a follow-up or task that run set still waits: its wake is
-- granted from it (WakeGrant).
DELETE FROM assistant.run_tool_grants g WHERE g.created_at < $1
    AND NOT EXISTS (SELECT 1 FROM assistant.tasks t WHERE t.set_by_run = g.run_id);

-- name: ForgetRequester :execrows
-- Deleted accounts' runs keep their sums for billing but no longer name
-- them: the nil id stands for nobody. A run a legal hold keeps, in a held
-- channel (channel_id, where it answers) or of a custodian, keeps who
-- asked until the hold is released (docs/explanation/legal-holds.md); the caller holds
-- chat.HoldsLock shared and read the holds in its transaction.
UPDATE assistant.runs SET requested_by = '00000000-0000-0000-0000-000000000000'
WHERE requested_by = ANY(sqlc.arg(requested_by)::uuid[])
    AND NOT (requested_by = ANY(sqlc.arg(custodians)::uuid[]))
    AND NOT coalesce(channel_id = ANY(sqlc.arg(held_channels)::uuid[]), false);

-- name: Requesters :many
-- The people runs still name, by id after a cursor, for the sweep that
-- forgets deleted accounts once no hold keeps their runs.
SELECT DISTINCT requested_by FROM assistant.runs
WHERE requested_by > sqlc.arg(after)::uuid
ORDER BY requested_by LIMIT sqlc.arg(row_limit)::int;

-- name: CountRunsOfRequester :one
-- The runs that still name a person after their erasure: those a legal
-- hold keeps, which the erasure names.
SELECT count(*) FROM assistant.runs WHERE requested_by = $1;

-- name: ForgetRequestersBefore :execrows
-- One batch of runs past their retention: they keep their sums and lose
-- who asked, but those a legal hold keeps (ForgetRequester), which
-- fill no batch.
UPDATE assistant.runs SET requested_by = '00000000-0000-0000-0000-000000000000'
WHERE id IN (
    SELECT r.id FROM assistant.runs r
    WHERE r.started_at < sqlc.arg(before)::timestamptz AND r.requested_by <> '00000000-0000-0000-0000-000000000000'
        AND NOT (r.requested_by = ANY(sqlc.arg(custodians)::uuid[]))
        AND NOT coalesce(r.channel_id = ANY(sqlc.arg(held_channels)::uuid[]), false)
    LIMIT sqlc.arg(batch)::bigint);

-- name: OpenEvaluationRuns :many
-- An evaluation's runs still writing that started before a time: their job
-- stopped or timed out while they were answered.
SELECT id FROM assistant.runs WHERE trigger = 'evaluation' AND state = 'writing' AND started_at < $1 ORDER BY started_at;

-- name: OpenCommandRuns :many
-- The slash commands' runs still writing that started before a time.
SELECT id FROM assistant.runs WHERE trigger = 'command' AND state = 'writing' AND started_at < $1 ORDER BY started_at;

-- name: BilledRunsSince :one
-- How many workflows' assistant steps a channel paid for after a time:
-- they share its event rules' runs of the hour.
SELECT count(*) FROM assistant.runs
WHERE billed_channel_id = @channel_id AND trigger = 'workflow' AND started_at > @since::timestamptz;
