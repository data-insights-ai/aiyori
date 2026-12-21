-- name: InsertIntegration :exec
INSERT INTO integrations.integrations
    (id, kind, name, channel_id, account_id, url, trigger_words, description, argument_hint, visibility, token_hash, secret_salt, privileged, created_by, created_at, overrides, bearer)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17);

-- name: IntegrationByID :one
SELECT * FROM integrations.integrations WHERE id = $1;

-- name: IntegrationsOfChannel :many
SELECT * FROM integrations.integrations WHERE channel_id = $1 ORDER BY id;

-- name: OutgoingOfChannel :many
-- A webhook the upgrade copied into a workflow fires only as that workflow.
SELECT * FROM integrations.integrations WHERE channel_id = $1 AND kind = 'outgoing' AND copied_at IS NULL ORDER BY id;

-- name: Commands :many
-- The registered commands; one the upgrade copied is its workflow's.
SELECT * FROM integrations.integrations WHERE kind = 'command' AND copied_at IS NULL ORDER BY name;

-- name: CommandByName :one
SELECT * FROM integrations.integrations WHERE kind = 'command' AND name = $1 AND copied_at IS NULL;

-- name: UpdateIntegration :execrows
UPDATE integrations.integrations
SET url = $2, trigger_words = $3, description = $4, argument_hint = $5, visibility = $6, privileged = $7, overrides = $8, bearer = $9
WHERE id = $1;

-- name: UpdateIntegrationSecret :execrows
UPDATE integrations.integrations SET token_hash = $2, secret_salt = $3 WHERE id = $1;

-- name: DeleteIntegration :execrows
DELETE FROM integrations.integrations WHERE id = $1;

-- name: IsIntegrationAccount :one
-- An account webhook's account is a service account of its own, not an
-- integration's.
SELECT EXISTS (SELECT 1 FROM integrations.integrations WHERE account_id = $1 AND kind <> 'account');

-- name: IntegrationAccountsAmong :many
-- The accounts of ids that post for an integration (IsIntegrationAccount),
-- in one query for a list of users.
SELECT DISTINCT account_id FROM integrations.integrations
WHERE account_id = ANY(sqlc.arg(ids)::uuid[]) AND kind <> 'account';

-- name: WebhooksCreatedBy :many
SELECT * FROM integrations.integrations WHERE created_by = $1 AND kind IN ('incoming', 'outgoing', 'account') ORDER BY id;

-- name: WorkingWebhooks :many
-- The webhooks that act on their creator's access: unprivileged and not
-- paused. A copied one's row pauses too, so a rollback to the release
-- before lets in nobody who lost access (docs/explanation/workflows.md, "Rollback widens
-- nothing"); its workflow checks its own owner.
SELECT * FROM integrations.integrations WHERE kind IN ('incoming', 'outgoing') AND paused_at IS NULL AND NOT privileged ORDER BY id;

-- name: PauseWebhook :execrows
-- Only a webhook that still works on the access of the creator the pause
-- decided on pauses: not one an owner resumed meanwhile, nor one an admin
-- made privileged.
UPDATE integrations.integrations SET paused_at = $2, paused_notified = $3
WHERE id = $1 AND paused_at IS NULL AND created_by = $4 AND NOT privileged;

-- name: AccountWebhooks :many
SELECT * FROM integrations.integrations WHERE kind = 'account' ORDER BY id;

-- name: AccountWebhookOf :one
SELECT * FROM integrations.integrations WHERE kind = 'account' AND account_id = $1;

-- name: AccountWebhooksOf :many
SELECT * FROM integrations.integrations WHERE kind = 'account' AND account_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id;

-- name: Uncopied :many
-- The incoming and outgoing webhooks and the commands the upgrade to
-- 0.5.0 has not copied into a workflow yet (ADR 0037), oldest first.
SELECT * FROM integrations.integrations
WHERE kind IN ('incoming', 'outgoing', 'command') AND copied_at IS NULL AND id > $1
ORDER BY id LIMIT $2;

-- name: LockUncopied :one
-- Locks an integration for a change through its own operations. The copy
-- marks it under the same row lock, so the change either comes first and
-- the copy sees it, or sees the mark.
SELECT (copied_at IS NOT NULL)::boolean AS copied FROM integrations.integrations WHERE id = $1 FOR UPDATE;

-- name: MarkCopiedAsRead :execrows
-- Marks it copied only as the copy read it: an edit through its own
-- operations meanwhile leaves it uncopied, and the next round copies it
-- again from what it is now; so does a pause and resume that made it
-- another person's (created_by).
UPDATE integrations.integrations SET copied_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND copied_at IS NULL
  AND url IS NOT DISTINCT FROM sqlc.narg(url) AND trigger_words = sqlc.arg(trigger_words)::text[]
  AND description = sqlc.arg(description) AND argument_hint = sqlc.arg(argument_hint)
  AND visibility IS NOT DISTINCT FROM sqlc.narg(visibility) AND overrides = sqlc.arg(overrides)
  AND privileged = sqlc.arg(privileged) AND paused_at IS NOT DISTINCT FROM sqlc.narg(paused_at)
  AND created_by = sqlc.arg(created_by);

-- name: ResumeCopied :many
-- Marks a webhook or command copied and resumes a webhook whose copy runs
-- as it was copied, so after a rollback it runs as its workflow does: as
-- the person who owns the workflow, whom it makes its creator, as the
-- release before's own resume of a webhook did; one an admin made
-- reaches internal hosts only while the workflow still may
-- (may_reach_internal). It returns the pause it found and whom that told
-- (a command keeps its pause), read under the same row lock, so a pause
-- that comes first is the one returned and one after waits for it.
WITH before AS (
    SELECT b.id, b.paused_at, b.paused_notified FROM integrations.integrations b
    WHERE b.id = @id AND b.kind IN ('incoming', 'outgoing', 'command') FOR UPDATE
)
UPDATE integrations.integrations i SET copied_at = coalesce(i.copied_at, sqlc.arg(at)::timestamptz),
    paused_at = CASE WHEN i.kind = 'command' THEN i.paused_at END,
    created_by = CASE WHEN i.kind = 'command' THEN i.created_by ELSE sqlc.arg(resumed_by)::uuid END,
    privileged = i.privileged AND sqlc.arg(may_reach_internal)::boolean
FROM before WHERE i.id = before.id
RETURNING i.kind, before.paused_at AS ended_pause, before.paused_notified AS ended_notified;

-- name: RestoreCopiedCommand :exec
-- A copied command whose workflow was enabled again is a command again
-- (RetireCopiedCommand undone), with the visibility it was copied with,
-- so after a rollback it runs.
UPDATE integrations.integrations SET kind = 'command', workflow_id = NULL, visibility = copied_visibility
WHERE id = $1 AND kind = 'endpoint' AND workflow_id = id AND copied_at IS NOT NULL AND copied_visibility IS NOT NULL;

-- name: CopiedSources :many
-- The copied webhooks and commands, paused or not, a page after the
-- cursor id: the workflows module keeps each as its workflow is (docs/explanation/workflows.md, "Rollback widens nothing"). A retired command is its workflow's
-- endpoint.
SELECT id FROM integrations.integrations
WHERE copied_at IS NOT NULL AND (kind IN ('incoming', 'outgoing', 'command') OR (kind = 'endpoint' AND workflow_id = id)) AND id > $1
ORDER BY id LIMIT $2;

-- name: PauseCopied :exec
-- Pauses the webhook of a copy that stopped, and marks it copied: one
-- stopped before its copy marked it is never copied again.
UPDATE integrations.integrations SET paused_at = coalesce(paused_at, sqlc.arg(at)), copied_at = coalesce(copied_at, sqlc.arg(at))
WHERE id = sqlc.arg(id) AND kind IN ('incoming', 'outgoing');

-- name: RetireCopiedCommand :exec
-- A copied command whose workflow stopped becomes that workflow's
-- endpoint for its URL, marked copied: the release before runs every
-- command row whatever its pause, so after a rollback it runs this one no
-- more, while the workflow keeps the row's salt and bearer token.
UPDATE integrations.integrations
SET kind = 'endpoint', workflow_id = id, generation = 0, copied_visibility = visibility, visibility = NULL, copied_at = coalesce(copied_at, sqlc.arg(at))
WHERE id = sqlc.arg(id) AND kind = 'command';
