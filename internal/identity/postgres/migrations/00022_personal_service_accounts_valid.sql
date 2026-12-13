-- The checks 00021 added hold for every row.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.users VALIDATE CONSTRAINT users_owner_for_assistants;
ALTER TABLE identity.workspace VALIDATE CONSTRAINT workspace_service_account_creation_check;
