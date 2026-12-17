-- Validates the check 00034 added NOT VALID; the one workspace row holds it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.workspace VALIDATE CONSTRAINT workspace_default_autonomy;
