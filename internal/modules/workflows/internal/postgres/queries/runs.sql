-- name: VersionOf :one
SELECT definition FROM workflows.versions WHERE workflow_id = $1 AND version = $2;

-- name: Triggered :many
-- The enabled workflows with an owner (or a person's own) whose current trigger is of a kind and listens in a
-- channel: the place it names, else its own channel.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    w.paused_reason, w.label_id, w.person_id, w.copy_limits, w.builtin
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.enabled AND w.deleted_at IS NULL AND (w.owner_id IS NOT NULL OR w.scope = 'person')
  AND v.definition -> 'trigger' ->> 'kind' = sqlc.arg(kind)::text
  AND coalesce(v.definition -> 'trigger' ->> 'place', w.channel_id::text) = sqlc.arg(channel_id)::uuid::text
ORDER BY w.created_at, w.id;

-- name: TriggeredEverywhere :many
-- The enabled workflows that act (a channel's with an owner, the
-- workspace's and a person's own) whose current trigger is of a kind, by id after a cursor:
-- the round looks for what their triggers wait for (an overdue entry).
-- since is when each was last enabled (else created) or got its current
-- version, whichever is later.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    w.paused_reason, w.label_id, w.person_id, w.copy_limits, w.builtin, greatest(coalesce(w.enabled_at, w.created_at), v.created_at)::timestamptz AS since
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.enabled AND w.deleted_at IS NULL AND (w.owner_id IS NOT NULL OR w.scope IN ('workspace', 'person'))
  AND v.definition -> 'trigger' ->> 'kind' = sqlc.arg(kind)::text
  AND w.id > sqlc.arg(after)::uuid
ORDER BY w.id
LIMIT sqlc.arg(lim);

-- name: LockWorkflowRuns :exec
-- Serializes what changes a workflow's runs, on every replica, until the
-- transaction ends: starting, moving, ending and retrying a run, firing
-- its schedule, changing its owner, deleting it, erasing a person
-- (several in the order of their ids), and pausing or resuming a
-- workspace workflow in its channels. Each takes it before any row
-- lock, so the order is the same everywhere.
SELECT pg_advisory_xact_lock(hashtextextended('workflow-runs:' || sqlc.arg(workflow_id)::uuid::text, 0));

-- name: LockAccountPlace :exec
-- Serializes a workspace workflow's account joining and leaving one
-- channel, on every replica, until the transaction ends (InPlace). It is
-- held around chat's calls, which take no lock of this module.
SELECT pg_advisory_xact_lock(hashtextextended('workflow-place:' || sqlc.arg(workflow_id)::uuid::text || ':' || sqlc.arg(channel_id)::uuid::text, 0));

-- name: RunByTrigger :one
SELECT * FROM workflows.runs WHERE workflow_id = $1 AND trigger_key = $2;

-- name: CountRunsSince :one
-- A workflow's runs in one channel: a channel's workflow runs only in its
-- own, a workspace workflow's limits count per labeled channel.
SELECT count(*) FROM workflows.runs
WHERE workflow_id = $1 AND channel_id = $2 AND created_at > sqlc.arg(since) AND state <> 'skipped';

-- name: CountOpenRuns :one
SELECT count(*) FROM workflows.runs WHERE workflow_id = $1 AND channel_id = $2 AND state IN ('running', 'waiting');

-- name: InsertRun :exec
INSERT INTO workflows.runs (id, workflow_id, version, channel_id, state, trigger, trigger_key, started_by, depth, data,
    position, wait_until, deadline, error, created_at, updated_at, ended_at, person_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, sqlc.narg(person_id));

-- name: Run :one
SELECT * FROM workflows.runs WHERE id = $1;

-- name: RunHeads :many
SELECT id, workflow_id, version, channel_id, created_at FROM workflows.runs WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: RunForUpdate :one
SELECT * FROM workflows.runs WHERE id = $1 FOR UPDATE;

-- name: Runs :many
SELECT * FROM workflows.runs
WHERE workflow_id = $1 AND (sqlc.arg(before)::uuid = '00000000-0000-0000-0000-000000000000' OR id < sqlc.arg(before)::uuid)
  AND (sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000' OR channel_id = sqlc.arg(channel_id)::uuid)
ORDER BY id DESC
LIMIT $2;

-- name: RunsOf :many
-- The runs that name a person: started by them, or whose trigger names
-- them as who asked, who wrote, who joined or whose entry it is, or
-- which a step's result or the run that started them names them in
-- (workflows.Run.NamesPerson), and the runs of their own workflows.
SELECT * FROM workflows.runs
WHERE started_by = sqlc.arg(user_id)::uuid OR person_id = sqlc.arg(user_id)::uuid
   OR data @> jsonb_build_object('trigger.person', sqlc.arg(user_id)::uuid::text)
   OR data @> jsonb_build_object('trigger.author', sqlc.arg(user_id)::uuid::text)
   OR data @> jsonb_build_object('trigger.member', sqlc.arg(user_id)::uuid::text)
   OR data @> jsonb_build_object('trigger.owner', sqlc.arg(user_id)::uuid::text)
   OR data @> jsonb_build_object('run.names.' || sqlc.arg(user_id)::uuid::text, sqlc.arg(user_id)::uuid::text)
   OR data @> jsonb_build_object('run.handed.' || sqlc.arg(user_id)::uuid::text, sqlc.arg(user_id)::uuid::text)
ORDER BY id;

-- name: EraseRunsOf :exec
-- Takes a person out of the runs that name them (workflows.Run.Unnamed): who
-- started them, every value that is them and, where the trigger named them
-- or the run was handed what they wrote, what a person wrote that
-- started it (word_keys and values_prefix: workflows.HoldsWords); but in the runs a legal hold keeps (docs/explanation/legal-holds.md). 
-- updated_at moves, so a job that read the run before writes nothing back over it.
UPDATE workflows.runs r
SET started_by = CASE WHEN r.started_by = sqlc.arg(user_id)::uuid THEN NULL ELSE r.started_by END,
    data = (SELECT coalesce(jsonb_object_agg(d.key, d.value), '{}'::jsonb) FROM jsonb_each(r.data) d
        WHERE d.value <> to_jsonb(sqlc.arg(user_id)::uuid::text) AND NOT (
            (d.key = ANY(sqlc.arg(word_keys)::text[]) OR starts_with(d.key, sqlc.arg(values_prefix)::text)) AND (
                coalesce(r.started_by = sqlc.arg(user_id)::uuid, false) OR coalesce(sqlc.arg(user_id)::uuid::text IN (
                    r.data->>'trigger.person', r.data->>'trigger.author', r.data->>'trigger.member', r.data->>'trigger.owner',
                    r.data->>('run.handed.' || sqlc.arg(user_id)::uuid::text)), false)))),
    updated_at = sqlc.arg(at)
WHERE (r.started_by = sqlc.arg(user_id)::uuid
   OR r.data @> jsonb_build_object('trigger.person', sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('trigger.author', sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('trigger.member', sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('trigger.owner', sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('run.names.' || sqlc.arg(user_id)::uuid::text, sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('run.handed.' || sqlc.arg(user_id)::uuid::text, sqlc.arg(user_id)::uuid::text))
    AND NOT workflows.run_held(r, sqlc.arg(held_channels)::uuid[], sqlc.arg(custodians)::uuid[]);

-- name: UpdateRun :exec
UPDATE workflows.runs
SET state = $2, data = $3, position = $4, wait_until = $5, error = $6, updated_at = $7, ended_at = $8
WHERE id = $1;

-- name: StartQueued :one
-- Makes the workflow's oldest queued run of a channel running (the runs
-- at once count per channel). Under the workflow's
-- lock no other transaction changes a queued run's state, so the oldest
-- is still queued; only state and updated_at change, never its data. A
-- run past its deadline never starts: the round ends it.
UPDATE workflows.runs SET state = 'running', updated_at = sqlc.arg(at)
WHERE id = (
    SELECT q.id FROM workflows.runs q
    WHERE q.workflow_id = sqlc.arg(workflow_id) AND q.channel_id = sqlc.arg(channel_id) AND q.state = 'queued' AND q.deadline > sqlc.arg(at)
    ORDER BY q.created_at, q.id
    LIMIT 1
) AND state = 'queued'
RETURNING *;

-- name: EndOtherVersions :many
-- Fails the open runs of versions other than the current one, for a
-- workflow whose owner changed: no run goes on for a new owner on a
-- version they did not approve. was tells which ones held a place among
-- the runs at once.
WITH old AS (
    SELECT o.id, o.state FROM workflows.runs o
    WHERE o.workflow_id = sqlc.arg(workflow_id) AND o.version <> sqlc.arg(version) AND o.ended_at IS NULL
    ORDER BY o.id
    FOR UPDATE
)
UPDATE workflows.runs r
SET state = 'failed', error = sqlc.arg(error)::text, wait_until = NULL, updated_at = sqlc.arg(at), ended_at = sqlc.arg(at)
FROM old WHERE r.id = old.id
RETURNING r.id, r.workflow_id, r.channel_id, old.state AS was;

-- name: WorkflowState :one
-- The workflow as a retry needs it, read under the workflow's lock.
SELECT version, enabled, owner_id, scope, person_id FROM workflows.workflows WHERE id = $1 AND deleted_at IS NULL;

-- name: RunSteps :many
SELECT * FROM workflows.run_steps WHERE run_id = $1 ORDER BY started_at, path;

-- name: RunStep :one
SELECT * FROM workflows.run_steps WHERE run_id = $1 AND path = $2;

-- name: InsertRunStep :exec
INSERT INTO workflows.run_steps (run_id, path, step_id, kind, state, effect_id, error, started_at, ended_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: UpdateRunStep :exec
UPDATE workflows.run_steps SET state = $3, effect_id = $4, error = $5, started_at = $6, ended_at = $7
WHERE run_id = $1 AND path = $2;

-- name: WakeRuns :many
-- Claims waiting runs whose wait ended, skipping those another
-- transaction holds, and makes them running. A run past its deadline is
-- the round's to end (OverdueRuns), whatever its state.
UPDATE workflows.runs r SET state = 'running', wait_until = NULL, updated_at = sqlc.arg(now)
WHERE r.id IN (
    SELECT d.id FROM workflows.runs d
    WHERE d.state = 'waiting' AND d.wait_until <= sqlc.arg(now) AND d.deadline > sqlc.arg(now)
    ORDER BY d.wait_until
    LIMIT sqlc.arg(max_runs)
    FOR UPDATE SKIP LOCKED
)
RETURNING r.id, r.workflow_id, r.channel_id;

-- name: OverdueRuns :many
-- Open runs past their deadline, queued, running or waiting alike.
SELECT * FROM workflows.runs
WHERE ended_at IS NULL AND deadline <= sqlc.arg(now)
ORDER BY deadline
LIMIT sqlc.arg(max_runs);

-- name: IdleRunning :many
-- Running runs nothing moved since before: their job may be gone (River
-- gave up on it, or it ended without moving the run).
SELECT id FROM workflows.runs
WHERE state = 'running' AND updated_at < sqlc.arg(before)
ORDER BY updated_at
LIMIT sqlc.arg(max_runs);

-- name: LastEnded :many
-- The last runs that ended, of those that ended since the workflow was
-- last enabled or resumed, as a whole or in that channel (channel_resumes),
-- in one channel (a person's own workflow's runs have none: all of them):
-- a run from before that was retried since counts. One that met a
-- limit of its agent does not: a limit pauses the workflow itself, and
-- the hour's runs come back.
SELECT r.state FROM workflows.runs r JOIN workflows.workflows w ON w.id = r.workflow_id
LEFT JOIN workflows.channel_resumes cr ON cr.workflow_id = r.workflow_id AND cr.channel_id = r.channel_id
WHERE r.workflow_id = sqlc.arg(workflow_id) AND (r.channel_id = sqlc.arg(channel_id) OR r.person_id IS NOT NULL) AND r.ended_at IS NOT NULL
    AND r.state <> 'skipped' AND r.error IS DISTINCT FROM 'agentLimit'
    AND (greatest(w.enabled_at, cr.resumed_at) IS NULL OR r.ended_at > greatest(w.enabled_at, cr.resumed_at))
ORDER BY r.ended_at DESC, r.id DESC LIMIT sqlc.arg(max_runs);

-- name: DueSchedules :many
-- Workflows with a schedule trigger whose next time is unknown, of an
-- older version, or due: candidates, read without a lock. A workspace
-- workflow has no owner; it fires in every channel with its label.
-- skip are those this round could not fire.
SELECT w.id
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
LEFT JOIN workflows.schedules s ON s.workflow_id = w.id
WHERE w.enabled AND w.deleted_at IS NULL AND (w.owner_id IS NOT NULL OR w.scope IN ('workspace', 'person')) AND v.definition -> 'trigger' ->> 'kind' = 'schedule'
  AND (s.workflow_id IS NULL OR s.version <> w.version OR s.due_at <= sqlc.arg(now))
  AND w.id <> ALL(sqlc.arg(skip)::uuid[])
ORDER BY s.due_at NULLS FIRST, w.id
LIMIT sqlc.arg(max_workflows);

-- name: DueSchedule :one
-- One candidate of DueSchedules, read again under the workflow's lock,
-- if it is still due.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    w.paused_reason, w.label_id, w.person_id, w.copy_limits, w.builtin, s.due_at AS due_at, s.version AS due_version
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
LEFT JOIN workflows.schedules s ON s.workflow_id = w.id
WHERE w.id = sqlc.arg(id) AND w.enabled AND w.deleted_at IS NULL AND (w.owner_id IS NOT NULL OR w.scope IN ('workspace', 'person')) AND v.definition -> 'trigger' ->> 'kind' = 'schedule'
  AND (s.workflow_id IS NULL OR s.version <> w.version OR s.due_at <= sqlc.arg(now))
FOR UPDATE OF w;

-- name: SetSchedule :exec
INSERT INTO workflows.schedules (workflow_id, version, due_at) VALUES ($1, $2, $3)
ON CONFLICT (workflow_id) DO UPDATE SET version = excluded.version, due_at = excluded.due_at;

-- name: SetAccount :one
-- Gives the workflow its account unless it has one; returns the one it has.
UPDATE workflows.workflows SET account_id = coalesce(account_id, sqlc.arg(account_id))
WHERE id = $1
RETURNING account_id;

-- name: AccountOfForShare :one
-- The workflow's account, holding the row until the transaction ends, so
-- a delete waits for a place being recorded, or the record finds it gone.
SELECT account_id FROM workflows.workflows WHERE id = $1 FOR SHARE;

-- name: InsertAccountPlace :exec
INSERT INTO workflows.account_places (account_id, channel_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: DeleteAccountPlace :exec
DELETE FROM workflows.account_places WHERE account_id = $1 AND channel_id = $2;

-- name: AccountPlaces :many
SELECT channel_id FROM workflows.account_places WHERE account_id = $1 ORDER BY channel_id;

-- name: JoinedIn :many
-- The workspace workflows whose account joined a channel: few workflows
-- have a label (workflows_label), each place found by its key.
SELECT w.id FROM workflows.workflows w
WHERE w.label_id IS NOT NULL AND EXISTS (
    SELECT 1 FROM workflows.account_places p WHERE p.account_id = w.account_id AND p.channel_id = $1
)
ORDER BY w.id;

-- name: CountUnendedRuns :one
SELECT count(*) FROM workflows.runs
WHERE workflow_id = $1 AND channel_id = $2 AND state IN ('queued', 'running', 'waiting');

-- name: WorkflowsOfPerson :many
-- The workflows an erasure of a person changes: those they own, their
-- own ones, and those with a run that names them, in the order their locks are taken.
SELECT w.id FROM workflows.workflows w
WHERE w.owner_id = sqlc.arg(user_id)::uuid OR w.person_id = sqlc.arg(user_id)::uuid
UNION
SELECT r.workflow_id FROM workflows.runs r
WHERE r.started_by = sqlc.arg(user_id)::uuid
   OR r.data @> jsonb_build_object('trigger.person', sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('trigger.author', sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('trigger.member', sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('trigger.owner', sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('run.names.' || sqlc.arg(user_id)::uuid::text, sqlc.arg(user_id)::uuid::text)
   OR r.data @> jsonb_build_object('run.handed.' || sqlc.arg(user_id)::uuid::text, sqlc.arg(user_id)::uuid::text)
ORDER BY 1;

-- name: OpenRunCounts :many
-- The runs not ended, by state, for the engine's metrics.
SELECT state, count(*)::integer AS runs FROM workflows.runs WHERE ended_at IS NULL GROUP BY state;

-- name: OldestRunning :one
-- When the running run that moved longest ago last moved (runs_running);
-- the zero time when none runs.
SELECT coalesce(min(updated_at), '0001-01-01 00:00:00+00')::timestamptz AS oldest FROM workflows.runs WHERE state = 'running';

-- name: LockHolds :exec
-- Shared, around a removal that keeps what legal holds cover (chat.HoldsLock).
SELECT pg_advisory_xact_lock_shared(hashtextextended('chat.holds', 0));

-- name: ExpireRunData :execrows
-- As chat expires messages: empties the data of up to max_runs runs of
-- one channel (or of every channel, channel zero) that ended before,
-- oldest first, but those a legal hold keeps (workflows.run_held). The
-- outer conditions are checked again on a run a retry moved meanwhile.
UPDATE workflows.runs SET data = '{}'::jsonb
WHERE ended_at < sqlc.arg(before)::timestamptz AND data <> '{}'::jsonb
    AND id IN (
        SELECT r.id FROM workflows.runs r
        WHERE r.ended_at < sqlc.arg(before)::timestamptz AND r.data <> '{}'::jsonb
            AND (r.channel_id = sqlc.arg(channel_id)::uuid OR sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000')
            AND NOT workflows.run_held(r, sqlc.arg(held_channels)::uuid[], sqlc.arg(custodians)::uuid[])
        ORDER BY r.ended_at
        LIMIT sqlc.arg(max_runs));

-- name: WakeStep :one
-- Wakes the open run whose current step (at its position or an open
-- branch's, which the run keeps in its data as run.branch.<path>) has
-- the effect: a waiting run becomes running; a running one gets a later
-- last change, so the job acting on that step finds its move refused, and
-- the job the store enqueues acts again. The row's lock orders it after a
-- move under way, whose outcome it then reads. A run past its deadline is
-- the round's. A call's question stands for its step's effect
-- (asks.effect_id).
UPDATE workflows.runs r SET state = 'running', wait_until = NULL,
    updated_at = greatest(sqlc.arg(now)::timestamptz, r.updated_at + interval '1 microsecond')
FROM workflows.run_steps s
WHERE s.effect_id = coalesce(
        (SELECT a.effect_id FROM workflows.asks a WHERE a.message_id = sqlc.arg(effect_id)::uuid LIMIT 1), sqlc.arg(effect_id)::uuid)
    AND s.state = 'running' AND r.id = s.run_id
    AND (r.position = s.path OR EXISTS (
        SELECT 1 FROM jsonb_each_text(r.data) d WHERE d.key LIKE 'run.branch.%' AND d.value = s.path))
    AND r.state IN ('waiting', 'running') AND r.deadline > sqlc.arg(now)
RETURNING r.id;

-- name: RunAtStep :one
-- The open run whose current step (as WakeStep's), still running, has
-- the effect.
SELECT r.* FROM workflows.runs r
JOIN workflows.run_steps s ON s.run_id = r.id
    AND (s.path = r.position OR EXISTS (
        SELECT 1 FROM jsonb_each_text(r.data) d WHERE d.key LIKE 'run.branch.%' AND d.value = s.path))
WHERE s.effect_id = sqlc.arg(effect_id) AND s.state = 'running' AND r.state IN ('waiting', 'running');

-- name: AbandonedSteps :many
-- Steps of a kind still running in a run that ended: what they asked for
-- waits on nothing any more. With the workflow's owner and account, also of one
-- deleted while a hold keeps the run, which closes what it opened. Of one
-- workflow, or of all with the zero id.
SELECT s.run_id, s.path, s.step_id, s.kind, s.effect_id, s.started_at, r.workflow_id, r.state AS run_state, r.error AS run_error,
    w.scope, w.owner_id, w.person_id, w.account_id
FROM workflows.run_steps s JOIN workflows.runs r ON r.id = s.run_id JOIN workflows.workflows w ON w.id = r.workflow_id
WHERE s.state = 'running' AND s.kind = sqlc.arg(kind) AND r.state IN ('succeeded', 'failed', 'canceled', 'skipped')
    AND (sqlc.arg(workflow_id)::uuid = '00000000-0000-0000-0000-000000000000' OR r.workflow_id = sqlc.arg(workflow_id)::uuid)
ORDER BY s.started_at
LIMIT sqlc.arg(max_steps);

-- name: EndStep :execrows
-- A step of a run that ended, which nothing waits for any more: still
-- running, with the effect the sweep found.
UPDATE workflows.run_steps SET state = sqlc.arg(state), error = sqlc.narg(error), ended_at = sqlc.arg(ended_at)
WHERE run_id = sqlc.arg(run_id) AND path = sqlc.arg(path) AND state = 'running' AND effect_id = sqlc.arg(effect_id);

-- name: DeleteUnheldRuns :execrows
-- Deletes the runs of the workflows that no legal hold keeps
-- (workflows.run_held), with their steps, for a workflow's deletion, a
-- person's erasure and the purge of a deleted workflow. The caller holds
-- chat.holds shared and read the holds in its transaction.
DELETE FROM workflows.runs r
WHERE r.workflow_id = ANY(sqlc.arg(workflow_ids)::uuid[])
    AND NOT workflows.run_held(r, sqlc.arg(held_channels)::uuid[], sqlc.arg(custodians)::uuid[]);

-- name: KeptWorkflows :many
-- Of the workflows, those that still have runs: a legal hold keeps them.
SELECT DISTINCT workflow_id FROM workflows.runs WHERE workflow_id = ANY(sqlc.arg(workflow_ids)::uuid[]) ORDER BY workflow_id;

-- name: SetDeleted :many
-- A workflow deleted while a hold keeps some of its runs: no reader sees
-- it, it runs no more, and the purge deletes it once no hold keeps them.
UPDATE workflows.workflows SET deleted_at = now(), enabled = false WHERE id = ANY(sqlc.arg(ids)::uuid[])
RETURNING account_id;

-- name: DeletedWorkflows :many
-- The deleted workflows a hold kept, a page after the cursor, for the
-- purge.
SELECT id FROM workflows.workflows WHERE deleted_at IS NOT NULL AND id > sqlc.arg(after)::uuid ORDER BY id LIMIT sqlc.arg(lim);

-- name: DeleteUnkept :execrows
-- Deletes the deleted workflows of ids that no run keeps any more.
DELETE FROM workflows.workflows w
WHERE w.id = ANY(sqlc.arg(ids)::uuid[]) AND w.deleted_at IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM workflows.runs r WHERE r.workflow_id = w.id);
-- name: BusiestWorkflows :many
-- The workflows with the most runs started since a time in one channel,
-- as CountRunsSince counts them, with their open runs as CountOpenRuns
-- counts them. A person's own workflow's runs, which have no
-- channel and no admin sees, are not among them.
SELECT r.workflow_id, w.name, r.channel_id,
    count(*) FILTER (WHERE r.created_at > sqlc.arg(since) AND r.state <> 'skipped')::integer AS last_hour,
    count(*) FILTER (WHERE r.state IN ('running', 'waiting'))::integer AS open
FROM workflows.runs r JOIN workflows.workflows w ON w.id = r.workflow_id
WHERE r.person_id IS NULL
    AND ((r.created_at > sqlc.arg(since) AND r.state <> 'skipped') OR (r.ended_at IS NULL AND r.state IN ('running', 'waiting')))
GROUP BY r.workflow_id, w.name, r.channel_id
ORDER BY last_hour DESC, open DESC, r.workflow_id, r.channel_id
LIMIT sqlc.arg(max);

-- name: CancelOpenRuns :exec
-- Ends the open runs of workflows deleted while a hold keeps them as
-- canceled, as a person's cancel does: nothing runs or waits for a
-- workflow no one sees, and the round closes what their steps left open.
UPDATE workflows.runs SET state = 'canceled', wait_until = NULL, updated_at = now(), ended_at = now()
WHERE workflow_id = ANY(sqlc.arg(workflow_ids)::uuid[]) AND ended_at IS NULL;
