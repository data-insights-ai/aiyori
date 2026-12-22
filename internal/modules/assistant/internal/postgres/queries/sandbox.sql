-- name: LockSandboxAdmission :exec
-- One admission at a time, across work processes, so two never admit
-- into the same capacity.
SELECT pg_advisory_xact_lock(4711011);

-- name: InsertSandboxRun :exec
INSERT INTO assistant.sandbox_runs (id, confirmation_id, reply_id, call_id, skill_id, digest, script, args, network,
    cpu_millis, memory_mib, timeout_seconds, state, queued_at, inputs, read_confirmation_id, kind, confirmed, output_names)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 'queued', $13, $14, $15, $16, $17, $18);

-- name: OpenSandboxRuns :many
-- The runs that run or wait, oldest first, with who asked and where,
-- which the limits per person and channel count.
SELECT r.id, r.state, r.place, r.network, r.slot, r.skill_id, r.cpu_millis, r.memory_mib, r.reply_id, c.assistant_id, c.requested_by, c.channel_id
FROM assistant.sandbox_runs r
JOIN assistant.confirmations c ON c.id = r.confirmation_id
WHERE r.state IN ('queued', 'running')
ORDER BY r.queued_at, r.id;

-- name: StartSandboxRun :exec
UPDATE assistant.sandbox_runs SET state = 'running', place = NULL, slot = $2, started_at = sqlc.arg(at)::timestamptz
WHERE id = $1 AND state = 'queued';

-- name: PlaceSandboxRun :exec
UPDATE assistant.sandbox_runs SET place = $2 WHERE id = $1 AND state = 'queued';

-- name: SandboxRun :one
SELECT r.*, c.message_id, c.channel_id, c.thread_root_id, c.assistant_id, c.requested_by, c.key_id, c.asked, c.agent_depth, c.wake
FROM assistant.sandbox_runs r
JOIN assistant.confirmations c ON c.id = r.confirmation_id
WHERE r.id = $1;

-- name: SandboxResult :one
SELECT r.*, c.message_id, c.channel_id, c.thread_root_id, c.assistant_id, c.requested_by, c.key_id, c.asked, c.agent_depth, c.wake
FROM assistant.sandbox_runs r
JOIN assistant.confirmations c ON c.id = r.confirmation_id
WHERE r.reply_id = $1 AND r.call_id = $2 AND r.state IN ('done', 'timedOut', 'failed');

-- name: FinishSandboxRun :execrows
UPDATE assistant.sandbox_runs
SET state = $2, exit_code = $3, output = $4, outputs = $5, finished_at = sqlc.arg(at)::timestamptz, place = NULL
WHERE id = $1 AND state = 'running';

-- name: CancelSandboxRun :exec
-- The answer of a run that waited too long closed; it never starts.
UPDATE assistant.sandbox_runs SET state = 'canceled', place = NULL, finished_at = sqlc.arg(at)::timestamptz
WHERE confirmation_id = $1 AND state = 'queued';

-- name: CancelReplySandboxRuns :exec
-- Someone stopped the answer: its runs, queued or running, end canceled;
-- the job of a running one ends its sandbox when it reads that.
UPDATE assistant.sandbox_runs SET state = 'canceled', place = NULL, finished_at = sqlc.arg(at)::timestamptz
WHERE reply_id = $1 AND state IN ('queued', 'running');

-- name: DropSandboxOutput :exec
-- What a script wrote is kept no longer than its answer's rounds.
UPDATE assistant.sandbox_runs SET output = ''
WHERE finished_at < sqlc.arg(before)::timestamptz AND output <> '';

-- name: FailStuckSandboxRuns :exec
-- A run whose job is gone holds no capacity past its time, its setup and
-- a minute: it ended as failed, and its answer times out.
UPDATE assistant.sandbox_runs SET state = 'failed', place = NULL, finished_at = sqlc.arg(at)::timestamptz
WHERE state = 'running' AND started_at + make_interval(secs => timeout_seconds + sqlc.arg(grace_seconds)::integer) < sqlc.arg(at)::timestamptz;

-- name: SandboxInput :one
-- Who asked for a running run, with which key and where, if file is one
-- of its inputs: the api serves the file to the work role only then.
SELECT c.requested_by, c.key_id, c.channel_id
FROM assistant.sandbox_runs r
JOIN assistant.confirmations c ON c.id = r.confirmation_id
WHERE r.id = $1 AND r.state = 'running' AND sqlc.arg(file)::uuid = ANY (r.inputs);

-- name: ClaimRunOutput :one
-- Counts a file of a running run within max, if the run may give it (a
-- browser's JPEG screenshot, a script's result its call named; as
-- assistant.OutputFile.Fits), and returns its kind, answer and assistant:
-- the api attaches it to that answer, as that assistant, only then.
UPDATE assistant.sandbox_runs r SET attached = r.attached + 1
FROM assistant.confirmations c
WHERE r.id = $1 AND c.id = r.confirmation_id AND r.state = 'running' AND r.attached < sqlc.arg(max)::integer
    AND CASE WHEN r.kind = 'browser' THEN sqlc.arg(jpeg)::boolean ELSE sqlc.arg(name)::text = ANY (r.output_names) END
RETURNING r.kind, r.reply_id, c.assistant_id;

-- name: SandboxKeyRun :one
-- Who said yes to a running run's script reading their channel, which
-- channel, and the run's time: the api makes its key only while the
-- person's confirmation records that yes, which only the api writes, for
-- this answer's call; person and channel come from that yes, so no run
-- can take another call's, answer's or channel's.
SELECT g.requested_by, g.key_id, g.channel_id, r.timeout_seconds
FROM assistant.sandbox_runs r
JOIN assistant.confirmations c ON c.id = r.confirmation_id
JOIN assistant.confirmations g ON g.id = r.read_confirmation_id
WHERE r.id = $1 AND r.state = 'running'
    AND g.kind = 'person' AND g.state = 'confirmed' AND g.read_granted
    AND g.reply_id = c.reply_id AND g.call->>'id' = r.call_id;

-- name: CommandRunOf :one
-- The answer and assistant of a running command (docs/explanation/agent-tools.md#the-workspace): the api
-- hands its workspace in and takes it back only then.
SELECT r.reply_id, c.assistant_id, c.requested_by
FROM assistant.sandbox_runs r
JOIN assistant.confirmations c ON c.id = r.confirmation_id
WHERE r.id = $1 AND r.state = 'running' AND r.kind = 'command';
