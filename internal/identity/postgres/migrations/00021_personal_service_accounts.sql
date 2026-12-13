-- widens: users_owner_for_assistants admits an owner on a service account too, a person's own (personal) service account; every row an earlier release wrote passes it, and after a rollback the release before treats such an account as it treats a personal assistant: only its owner or an admin brings it into a conversation, disabling the owner disables it, erasing the owner makes it the organization's, disabled; and an admin may issue it a key, which this release leaves to its owner alone
--
-- service_account_creation: who may create service accounts, "everyone"
-- (each person their own) or "admins". The release before neither reads
-- nor writes it, and a row it writes keeps the default. Both checks are
-- validated by 00022, so this migration holds its locks only for the
-- swap.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.users DROP CONSTRAINT users_owner_for_assistants;
ALTER TABLE identity.users ADD CONSTRAINT users_owner_for_assistants
    CHECK (owner_id IS NULL OR kind IN ('assistant', 'service')) NOT VALID;
ALTER TABLE identity.workspace ADD COLUMN service_account_creation text NOT NULL DEFAULT 'everyone';
ALTER TABLE identity.workspace ADD CONSTRAINT workspace_service_account_creation_check
    CHECK (service_account_creation IN ('everyone', 'admins')) NOT VALID;
