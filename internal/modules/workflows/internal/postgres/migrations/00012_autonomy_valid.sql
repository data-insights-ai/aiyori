-- Validates the check 00011 added NOT VALID; every row has its default.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows VALIDATE CONSTRAINT workflows_autonomy;
