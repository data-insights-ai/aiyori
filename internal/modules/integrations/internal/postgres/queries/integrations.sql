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
-- before lets in nobody who lost access (ADR 0037, "Rollback widens
-- nothing"); its workflow checks its own owner.
SELECT * FROM integrations.integrations WHERE kind IN ('incoming', 'outgoing') AND paused_at IS NULL AND NOT privileged ORDER BY id;

-- name: PauseWebhook :execrows
-- Only a webhook that still works on the access of the creator the pause
-- decided on pauses: not one an owner resumed meanwhile, nor one an admin
-- made privileged.
UPDATE integrations.integrations SET paused_at = $2, paused_notified = $3
WHERE id = $1 AND paused_at IS NULL AND created_by = $4 AND NOT privileged;

-- name: ResumeWebhook :execrows
UPDATE integrations.integrations SET paused_at = NULL, paused_notified = '{}', created_by = $2 WHERE id = $1;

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

-- name: MarkCopied :exec
UPDATE integrations.integrations SET copied_at = $2 WHERE id = $1 AND copied_at IS NULL;

-- name: ActiveCopies :many
-- The copied webhooks that would fire after a rollback, a page after the
-- cursor id: the workflows module pauses or deletes each whose workflow
-- no longer runs (ADR 0037, "A rollback widens nothing").
SELECT id FROM integrations.integrations
WHERE copied_at IS NOT NULL AND paused_at IS NULL AND kind IN ('incoming', 'outgoing', 'command') AND id > $1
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
SET kind = 'endpoint', workflow_id = id, generation = 0, visibility = NULL, copied_at = coalesce(copied_at, sqlc.arg(at))
WHERE id = sqlc.arg(id) AND kind = 'command';
