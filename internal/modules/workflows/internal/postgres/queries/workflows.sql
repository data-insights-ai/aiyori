-- name: ChannelWorkflows :many
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    w.paused_reason, w.label_id, w.person_id, w.copy_limits
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.channel_id = $1 AND w.deleted_at IS NULL
ORDER BY w.created_at, w.id;

-- name: Workflow :one
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    w.paused_reason, w.label_id, w.person_id, w.copy_limits
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.id = $1 AND w.deleted_at IS NULL;

-- name: AllWorkflows :many
-- The workspace's workflows for its admins, by id after a cursor; never a person's,
-- which only that person sees.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    w.paused_reason, w.label_id, w.person_id, w.copy_limits
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.id > sqlc.arg(after)::uuid AND w.scope <> 'person' AND w.deleted_at IS NULL
ORDER BY w.id
LIMIT sqlc.arg(max_workflows);

-- name: WorkflowForUpdate :one
-- Locks the row until the transaction ends and reads every field a
-- change may write, so an update applies only to the state it was
-- computed from.
SELECT version, enabled, owner_id, name, autonomy FROM workflows.workflows WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: OwnedWorkflows :many
-- The workflows a person owns: the channels' they own, and their own.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    w.paused_reason, w.label_id, w.person_id, w.copy_limits
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE (w.owner_id = sqlc.arg(user_id)::uuid OR w.person_id = sqlc.arg(user_id)::uuid) AND w.deleted_at IS NULL
ORDER BY w.created_at, w.id;

-- name: PersonWorkflows :many
-- A person's own workflows.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    w.paused_reason, w.label_id, w.person_id, w.copy_limits
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.person_id = $1 AND w.deleted_at IS NULL
ORDER BY w.created_at, w.id;

-- name: LabeledWorkflows :many
-- The workspace workflows of the labels, each as it stands in one
-- channel: paused_reason is its pause there, if any, else its own.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    coalesce(p.reason, w.paused_reason, '')::text AS paused_reason, w.label_id, (p.reason IS NOT NULL)::boolean AS paused_here,
    coalesce(p.paused_at, w.updated_at)::timestamptz AS paused_at -- read only when paused_here
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
LEFT JOIN workflows.channel_pauses p ON p.workflow_id = w.id AND p.channel_id = sqlc.arg(channel_id)::uuid
WHERE w.scope = 'workspace' AND w.label_id = ANY(sqlc.arg(label_ids)::uuid[]) AND w.deleted_at IS NULL
ORDER BY w.created_at, w.id;

-- name: CountChannelWorkflows :one
SELECT count(*) FROM workflows.workflows WHERE channel_id = $1 AND scope = $2 AND deleted_at IS NULL;

-- name: CountPersonWorkflows :one
SELECT count(*) FROM workflows.workflows WHERE person_id = $1 AND deleted_at IS NULL;

-- name: InsertWorkflow :exec
INSERT INTO workflows.workflows (id, scope, channel_id, owner_id, name, enabled, version, created_at, updated_at, label_id, account_id, person_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, sqlc.narg(label_id), sqlc.narg(account_id), sqlc.narg(person_id));

-- name: PauseInChannel :execrows
-- Pauses a workspace workflow in one channel; one paused there stays
-- paused for the first reason.
INSERT INTO workflows.channel_pauses (workflow_id, channel_id, reason, paused_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (workflow_id, channel_id) DO NOTHING;

-- name: ResumeChannels :many
-- Ends a workspace workflow's pauses in its channels, returning them.
DELETE FROM workflows.channel_pauses WHERE workflow_id = $1 RETURNING channel_id;

-- name: PausedIn :one
SELECT EXISTS (SELECT 1 FROM workflows.channel_pauses WHERE workflow_id = $1 AND channel_id = $2);

-- name: ResumedIn :one
SELECT resumed_at FROM workflows.channel_resumes WHERE workflow_id = $1 AND channel_id = $2;

-- name: ResumeInChannel :execrows
-- Ends a workspace workflow's pause in one channel.
DELETE FROM workflows.channel_pauses WHERE workflow_id = $1 AND channel_id = $2;

-- name: MarkResumedIn :exec
-- A workspace workflow resumed in one channel counts its failed runs in a
-- row there from now on.
INSERT INTO workflows.channel_resumes (workflow_id, channel_id, resumed_at) VALUES ($1, $2, $3)
ON CONFLICT (workflow_id, channel_id) DO UPDATE SET resumed_at = excluded.resumed_at;

-- name: ChannelPauses :many
SELECT workflow_id, channel_id, reason, paused_at FROM workflows.channel_pauses
WHERE workflow_id = ANY(sqlc.arg(workflow_ids)::uuid[])
ORDER BY workflow_id, paused_at, channel_id;

-- name: WorkspaceCommands :one
-- Whether a workspace workflow's current trigger is a command, which a
-- label brings to a channel's slash commands.
SELECT EXISTS (
    SELECT 1 FROM workflows.workflows w
    JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
    WHERE w.scope = 'workspace' AND v.definition -> 'trigger' ->> 'kind' = 'command'
);

-- name: MarkEnabled :exec
-- A resumed workflow counts its failed runs in a row from now on.
UPDATE workflows.workflows SET enabled_at = sqlc.arg(at)::timestamptz WHERE id = $1;

-- name: InsertVersion :exec
INSERT INTO workflows.versions (workflow_id, version, definition, created_by, created_at)
VALUES ($1, $2, $3, $4, $5);

-- name: UpdateWorkflow :exec
-- Enabling a disabled workflow records when (enabled_at, FailedInARow).
-- A new version ends a copy's own limits (copy_limits).
UPDATE workflows.workflows
SET owner_id = $2, name = $3, enabled = $4, version = $5, updated_at = $6, autonomy = $7, paused_reason = sqlc.narg(paused_reason),
    enabled_at = CASE WHEN $4 AND NOT enabled THEN $6 ELSE enabled_at END,
    copy_limits = copy_limits AND NOT sqlc.arg(new_version)::boolean
WHERE id = $1;

-- name: DeleteWorkflow :one
DELETE FROM workflows.workflows WHERE id = $1 RETURNING account_id;

-- name: Versions :many
SELECT version, definition, created_by, created_at
FROM workflows.versions
WHERE workflow_id = $1 AND (sqlc.arg(before)::integer = 0 OR version < sqlc.arg(before)::integer)
ORDER BY version DESC
LIMIT $2;

-- name: PauseOwned :many
-- Takes the person off every workflow they own and pauses it; was_enabled
-- tells which ones this paused, so only those are audited as paused, while
-- every one of them changed.
WITH owned AS (
    SELECT o.id, o.enabled FROM workflows.workflows o WHERE o.owner_id = sqlc.arg(owner_id) FOR UPDATE
)
UPDATE workflows.workflows w SET owner_id = NULL, enabled = false, updated_at = sqlc.arg(at),
    paused_reason = CASE WHEN owned.enabled OR w.paused_reason = 'copying' THEN 'ownerLost' ELSE w.paused_reason END
FROM owned WHERE w.id = owned.id
RETURNING w.id, w.channel_id, owned.enabled AS was_enabled;

-- name: VersionsBy :many
SELECT workflow_id, version, created_at FROM workflows.versions
WHERE created_by = $1
ORDER BY created_at, workflow_id, version;

-- name: UnnameVersions :exec
UPDATE workflows.versions SET created_by = NULL WHERE created_by = $1;

-- name: LockChannelWorkflows :exec
-- Serializes adding a channel's workflows until the transaction ends, so
-- counting and adding is one step on every replica.
SELECT pg_advisory_xact_lock(hashtextextended('workflows:' || sqlc.arg(channel_id)::uuid::text, 0));

-- name: Policy :many
-- The workspace's policy: no row while the defaults hold.
SELECT * FROM workflows.policy;

-- name: InsertPolicy :execrows
-- The first policy an admin sets, from the defaults (version 0); of two
-- at once the second finds the row and stores nothing.
INSERT INTO workflows.policy (id, version, creators, step_kinds, workflows_per_channel, runs_per_hour, runs_at_once,
    failures_before_pause, run_depth, steps_per_definition, branches_per_parallel, min_interval_minutes, data_per_run,
    retention_days, updated_by, updated_at, person_workflows, workflows_per_person)
VALUES (true, $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
ON CONFLICT (id) DO NOTHING;

-- name: UpdatePolicy :execrows
-- A later policy, only while the stored one is still at from_version:
-- under the row's lock, so of two changes of one version the second
-- finds none.
UPDATE workflows.policy SET version = sqlc.arg(version), creators = sqlc.arg(creators), step_kinds = sqlc.narg(step_kinds),
    workflows_per_channel = sqlc.arg(workflows_per_channel), runs_per_hour = sqlc.arg(runs_per_hour),
    runs_at_once = sqlc.arg(runs_at_once), failures_before_pause = sqlc.arg(failures_before_pause),
    run_depth = sqlc.arg(run_depth), steps_per_definition = sqlc.arg(steps_per_definition),
    branches_per_parallel = sqlc.arg(branches_per_parallel), min_interval_minutes = sqlc.arg(min_interval_minutes),
    data_per_run = sqlc.arg(data_per_run), retention_days = sqlc.arg(retention_days), updated_by = sqlc.narg(updated_by),
    updated_at = sqlc.arg(updated_at), person_workflows = sqlc.arg(person_workflows),
    workflows_per_person = sqlc.arg(workflows_per_person)
WHERE version = sqlc.arg(from_version);

-- name: UnnamePolicy :exec
-- An erased admin is no longer named as who set the policy.
UPDATE workflows.policy SET updated_by = NULL WHERE updated_by = $1;

-- name: ChannelLimits :many
-- A channel's own limits: no row while its owners set none.
SELECT * FROM workflows.channel_limits WHERE channel_id = $1;

-- name: InsertChannelLimits :execrows
-- A channel's first limits, from version 0; of two at once the second
-- finds the row and stores nothing.
INSERT INTO workflows.channel_limits (channel_id, version, workflows_per_channel, runs_per_hour, runs_at_once,
    failures_before_pause, run_depth, steps_per_definition, branches_per_parallel, min_interval_minutes, data_per_run,
    retention_days, updated_by, updated_at)
VALUES (sqlc.arg(channel_id), sqlc.arg(version), sqlc.narg(workflows_per_channel), sqlc.narg(runs_per_hour),
    sqlc.narg(runs_at_once), sqlc.narg(failures_before_pause), sqlc.narg(run_depth), sqlc.narg(steps_per_definition),
    sqlc.narg(branches_per_parallel), sqlc.narg(min_interval_minutes), sqlc.narg(data_per_run), sqlc.narg(retention_days),
    sqlc.narg(updated_by), sqlc.arg(updated_at))
ON CONFLICT (channel_id) DO NOTHING;

-- name: UpdateChannelLimits :execrows
-- A channel's later limits, only while the stored ones are still at
-- from_version: under the row's lock, so of two changes of one version
-- the second finds none.
UPDATE workflows.channel_limits SET version = sqlc.arg(version),
    workflows_per_channel = sqlc.narg(workflows_per_channel), runs_per_hour = sqlc.narg(runs_per_hour),
    runs_at_once = sqlc.narg(runs_at_once), failures_before_pause = sqlc.narg(failures_before_pause),
    run_depth = sqlc.narg(run_depth), steps_per_definition = sqlc.narg(steps_per_definition),
    branches_per_parallel = sqlc.narg(branches_per_parallel), min_interval_minutes = sqlc.narg(min_interval_minutes),
    data_per_run = sqlc.narg(data_per_run), retention_days = sqlc.narg(retention_days), updated_by = sqlc.narg(updated_by),
    updated_at = sqlc.arg(updated_at)
WHERE channel_id = sqlc.arg(channel_id) AND version = sqlc.arg(from_version);

-- name: ChannelRetentions :many
-- The channels whose owners set their own period for run data.
SELECT channel_id, retention_days::integer AS retention_days FROM workflows.channel_limits WHERE retention_days IS NOT NULL;

-- name: UnnameChannelLimits :exec
-- An erased person is no longer named as who set a channel's limits.
UPDATE workflows.channel_limits SET updated_by = NULL WHERE updated_by = $1;

-- name: CommandedWorkflows :many
-- The enabled workflows whose current trigger is the command, of every
-- scope.
SELECT w.id, w.scope, w.channel_id, w.owner_id, w.name, w.enabled, w.version, w.created_at, w.updated_at, v.definition, w.account_id, w.autonomy,
    w.paused_reason, w.label_id, w.person_id, w.copy_limits
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.enabled AND v.definition -> 'trigger' ->> 'kind' = 'command' AND v.definition -> 'trigger' ->> 'command' = sqlc.arg(command)::text AND w.deleted_at IS NULL
ORDER BY w.created_at, w.id;

-- name: ResumedSince :one
-- Whether a workspace workflow was resumed in a channel, or enabled, at
-- or after a pause's cause: such a pause comes too late. Read under the
-- workflow's lock (LockWorkflowRuns), which a resume holds too.
SELECT coalesce(greatest(w.enabled_at, cr.resumed_at) >= sqlc.arg(at)::timestamptz, false)::boolean AS resumed
FROM workflows.workflows w
LEFT JOIN workflows.channel_resumes cr ON cr.workflow_id = w.id AND cr.channel_id = sqlc.arg(channel_id)::uuid
WHERE w.id = sqlc.arg(workflow_id)::uuid;

-- name: EverywhereCommands :many
-- The enabled workspace workflows whose command works in every channel,
-- as the registered commands they were copied from did.
SELECT w.id FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.enabled AND w.scope = 'workspace' AND w.deleted_at IS NULL
  AND v.definition -> 'trigger' ->> 'kind' = 'command' AND v.definition -> 'trigger' -> 'everywhere' = 'true'::jsonb
ORDER BY w.id;

-- name: WorkspaceCommandNames :many
-- The commands of the enabled workspace workflows, which an admin's
-- integration command may not take. A channel's workflow reserves none:
-- its owner may not hold a name against the workspace, nor may a refusal
-- tell an admin of a workflow in a channel they do not read.
SELECT DISTINCT (v.definition -> 'trigger' ->> 'command')::text AS command
FROM workflows.workflows w
JOIN workflows.versions v ON v.workflow_id = w.id AND v.version = w.version
WHERE w.enabled AND w.scope = 'workspace'
  AND v.definition -> 'trigger' ->> 'kind' = 'command' AND v.definition -> 'trigger' ->> 'command' IS NOT NULL
ORDER BY 1;

-- name: InsertCopiedWorkflow :execrows
-- A workflow the upgrade to 0.5.0 copied, with its source's id: a copy
-- that runs again finds it there and adds nothing (ADR 0037).
INSERT INTO workflows.workflows
    (id, scope, channel_id, owner_id, person_id, name, enabled, version, created_at, updated_at, account_id, paused_reason, enabled_at, copy_limits)
VALUES (@id, @scope, @channel_id, sqlc.narg(owner_id), sqlc.narg(person_id), @name, @enabled::boolean, 1, @created_at::timestamptz, @created_at::timestamptz,
    sqlc.narg(account_id), sqlc.narg(paused_reason), CASE WHEN @enabled::boolean THEN @created_at::timestamptz END, @copy_limits::boolean)
ON CONFLICT (id) DO NOTHING;

-- name: SettleCopy :exec
-- A copy the upgrade held back until its source was marked copied runs
-- from now on, or pauses for reason (ADR 0037); one without an owner
-- never runs but a workspace workflow, which has none, and an owner's
-- erasure turned it ownerLost (PauseOwned).
UPDATE workflows.workflows SET enabled = sqlc.arg(reason)::text = '', paused_reason = nullif(sqlc.arg(reason)::text, ''),
    enabled_at = CASE WHEN sqlc.arg(reason)::text = '' THEN now() ELSE enabled_at END, updated_at = now()
WHERE id = sqlc.arg(id) AND paused_reason = 'copying' AND deleted_at IS NULL AND (sqlc.arg(reason)::text <> '' OR coalesce(owner_id, person_id) IS NOT NULL OR scope = 'workspace');

-- name: HeldCopyForRefresh :one
-- Locks a copy only the copy has written: not running, paused as the copy
-- left it (copying, or a pause it copied: ownerLost, review), and with no
-- version a person wrote (copy_limits; a person's enable or disable
-- clears paused_reason). Anything else a person touched is left alone.
SELECT version, COALESCE(owner_id, person_id, '00000000-0000-0000-0000-000000000000'::uuid) AS owner, paused_reason, copy_marked, (person_id IS NOT NULL)::boolean AS personal FROM workflows.workflows
WHERE id = $1 AND NOT enabled AND copy_limits AND paused_reason IN ('copying', 'ownerLost', 'review') AND deleted_at IS NULL
FOR UPDATE;

-- name: RefreshCopiedWorkflow :execrows
-- A copy whose source changed before it was marked takes the source as
-- it is now, in a new version, still held as the copy holds it, and with
-- its owner and account as they are now: a webhook resumed in the release
-- before belongs to who resumed it. A personal workflow keeps its person.
UPDATE workflows.workflows SET version = @version, paused_reason = sqlc.narg(paused_reason), updated_at = @updated_at,
    owner_id = COALESCE(sqlc.narg(owner_id), owner_id), account_id = COALESCE(sqlc.narg(account_id), account_id)
WHERE id = @id AND NOT enabled AND copy_limits AND paused_reason IN ('copying', 'ownerLost', 'review') AND deleted_at IS NULL;

-- name: HeldCopies :many
-- The copies only the copy has written (as HeldCopyForRefresh), by id
-- after @after, and whether their source was marked: the round drops each
-- whose source went.
SELECT id, copy_marked FROM workflows.workflows
WHERE NOT enabled AND copy_limits AND paused_reason IN ('copying', 'ownerLost', 'review') AND deleted_at IS NULL AND id > @after
ORDER BY id LIMIT @lim;

-- name: MarkCopySource :exec
-- The copy's source is marked copied: the round's sweep then leaves a
-- person's copy of a recurring task, whose task the copy retires (deletes).
UPDATE workflows.workflows SET copy_marked = true WHERE id = $1 AND NOT copy_marked;
