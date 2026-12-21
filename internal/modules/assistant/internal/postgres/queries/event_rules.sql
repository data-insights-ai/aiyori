-- name: EventRulesOfChannel :many
SELECT * FROM assistant.event_rules WHERE channel_id = $1 ORDER BY created_at, id;

-- name: EventRule :one
SELECT * FROM assistant.event_rules WHERE id = $1;

-- name: LockEventRules :exec
-- Serializes, per channel, adding a rule or an answer a rule opens until
-- the transaction ends, so counting and adding is one step on every
-- replica.
SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0));

-- name: CountEventRules :one
SELECT count(*) FROM assistant.event_rules WHERE channel_id = $1;

-- name: EventRuleRunsSince :one
SELECT count(*) FROM assistant.event_rule_runs WHERE channel_id = @channel_id AND opened_at > @since;

-- name: InsertEventRuleRun :exec
INSERT INTO assistant.event_rule_runs (id, channel_id, opened_at) VALUES ($1, $2, $3);

-- name: PruneEventRuleRuns :exec
DELETE FROM assistant.event_rule_runs WHERE opened_at <= $1;

-- name: InsertEventRule :exec
INSERT INTO assistant.event_rules (id, channel_id, assistant_id, name, kind, words, pattern, sender_id, instruction, after_minutes,
    paused, created_by, created_at, updated_at)
VALUES (@id, @channel_id, @assistant_id, @name, @kind, @words, @pattern, sqlc.narg(sender_id)::uuid, @instruction, @after_minutes,
    @paused, @created_by, @created_at, @updated_at);

-- name: UpdateEventRule :execrows
-- Only a rule as it was read is changed (updated_at), so two editors do
-- not overwrite each other, and only one the upgrade has not copied: the
-- copy marks it under the same row lock.
UPDATE assistant.event_rules
SET name = @name, words = @words, pattern = @pattern, instruction = @instruction, after_minutes = @after_minutes,
    paused = @paused, updated_at = @updated_at
WHERE id = @id AND updated_at = @read_at AND copied_at IS NULL;

-- name: DeleteEventRule :execrows
-- Not one the upgrade copied, as UpdateEventRule.
DELETE FROM assistant.event_rules WHERE id = $1 AND copied_at IS NULL;

-- name: ActiveEventRules :many
-- The rules of a channel that fire on an event of kind, not paused.
-- A rule the upgrade copied into a workflow fires only as that workflow.
SELECT * FROM assistant.event_rules WHERE channel_id = $1 AND kind = ANY(sqlc.arg(kinds)::text[]) AND NOT paused AND copied_at IS NULL ORDER BY created_at, id;

-- name: FollowUpRules :many
-- The follow-up rules not paused nor copied, a page after the cursor id.
SELECT * FROM assistant.event_rules
WHERE kind IN ('question', 'actionItem') AND NOT paused AND copied_at IS NULL AND id > @after
ORDER BY id LIMIT @lim;

-- name: InsertEventRuleFiring :execrows
INSERT INTO assistant.event_rule_firings (rule_id, subject_id, fired_at) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: DeleteEventRuleFiring :exec
DELETE FROM assistant.event_rule_firings WHERE rule_id = $1 AND subject_id = $2;

-- name: EventRulesOfPerson :many
-- The rules a person created or that name them as sender, for their export.
SELECT * FROM assistant.event_rules WHERE created_by = $1 OR sender_id = $1 ORDER BY created_at, id;

-- name: EraseEventRulesSender :many
-- A rule that names a deleted person as sender could never fire again.
DELETE FROM assistant.event_rules WHERE sender_id = $1 RETURNING *;

-- name: EraseEventRulesCreator :exec
UPDATE assistant.event_rules SET created_by = NULL WHERE created_by = $1;

-- name: VisitorEventRules :many
-- The rules a demo visitor created and those of the channels it created.
SELECT * FROM assistant.event_rules WHERE created_by = @user_id::uuid OR channel_id = ANY(@channels::uuid[]) ORDER BY created_at, id;

-- name: DeleteEventRules :exec
DELETE FROM assistant.event_rules WHERE id = ANY(@ids::uuid[]);

-- name: EraseEventRuleFirings :exec
-- A firing for a person who joined names them.
DELETE FROM assistant.event_rule_firings WHERE subject_id = $1;

-- name: UncopiedEventRules :many
-- The rules the upgrade to 0.5.0 has not copied into workflows yet (ADR
-- 0037), a page after the cursor id.
SELECT * FROM assistant.event_rules WHERE copied_at IS NULL AND id > @after ORDER BY id LIMIT @lim;

-- name: MarkEventRuleCopied :exec
UPDATE assistant.event_rules SET copied_at = $2 WHERE id = $1 AND copied_at IS NULL;

-- name: UncopiedRuleForCopy :one
-- Locks a rule not marked copied yet, to mark it only as the copy read it.
SELECT * FROM assistant.event_rules WHERE id = $1 AND copied_at IS NULL FOR UPDATE;

-- name: ResumeCopiedRule :exec
-- The rule of a copy that runs as it was copied fires again after a
-- rollback, as its workflow does; marked copied, so only the workflow
-- fires it now.
UPDATE assistant.event_rules SET paused = false, updated_at = @at, copied_at = coalesce(copied_at, @at) WHERE id = @id;

-- name: CopiedSources :many
-- The copied rules and recurring tasks, paused or not, a page after the
-- cursor id: the workflows module keeps each as its workflow is (ADR
-- 0037, "Rollback widens nothing").
SELECT r.id FROM assistant.event_rules r WHERE r.copied_at IS NOT NULL AND r.id > @after
UNION ALL
SELECT t.id FROM assistant.tasks t WHERE t.copied_at IS NOT NULL AND t.kind = 'recurring' AND t.id > @after
ORDER BY 1 LIMIT @lim;

-- name: PauseCopiedRule :exec
-- Only a copy has a rule's or a task's id; one paused before it was
-- marked is marked now, so it is never copied again.
UPDATE assistant.event_rules SET paused = true, updated_at = @at, copied_at = coalesce(copied_at, @at) WHERE id = @id;

-- name: DeleteCopiedRule :exec
DELETE FROM assistant.event_rules WHERE id = $1;

-- name: DeleteCopiedTask :exec
DELETE FROM assistant.tasks WHERE id = $1 AND kind = 'recurring';

-- name: CopySourceState :one
-- What the rule or recurring task of the id is for its copy: uncopied,
-- active, paused (a rule), or '' when there is none.
SELECT COALESCE(
    (SELECT CASE WHEN r.copied_at IS NULL THEN 'uncopied' WHEN r.paused THEN 'paused' ELSE 'active' END
        FROM assistant.event_rules r WHERE r.id = @id::uuid),
    (SELECT CASE WHEN t.copied_at IS NULL THEN 'uncopied' ELSE 'active' END
        FROM assistant.tasks t WHERE t.id = @id::uuid AND t.kind = 'recurring'),
    '')::text AS state;
