-- The poll settings' checks 00036 added.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.workspace VALIDATE CONSTRAINT workspace_poll_options_check;
ALTER TABLE identity.workspace VALIDATE CONSTRAINT workspace_poll_creation_check;
