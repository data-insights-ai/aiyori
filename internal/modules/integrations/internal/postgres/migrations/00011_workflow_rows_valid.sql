-- contract: v0.5.0 the DROP INDEX removes only integrations_workflow_row and integrations_endpoint_url, which this migration builds right after: an earlier run that was interrupted leaves them invalid, and no release before v0.5.0 knows them, so a rollback loses nothing.
-- The checks 00010 widened and added hold for every row; a workflow has
-- one row of its own and one per URL it calls. The indexes are built
-- concurrently, so the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
ALTER TABLE integrations.integrations VALIDATE CONSTRAINT integrations_kind_check;
ALTER TABLE integrations.integrations VALIDATE CONSTRAINT integrations_check;
ALTER TABLE integrations.integrations VALIDATE CONSTRAINT integrations_check2;
ALTER TABLE integrations.integrations VALIDATE CONSTRAINT integrations_url;
ALTER TABLE integrations.integrations VALIDATE CONSTRAINT integrations_workflow;
ALTER TABLE integrations.deliveries VALIDATE CONSTRAINT deliveries_body;
ALTER TABLE integrations.deliveries VALIDATE CONSTRAINT deliveries_answer_size;
-- A build that failed (lock_timeout) leaves an invalid index behind, so
-- the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS integrations.integrations_workflow_row;
CREATE UNIQUE INDEX CONCURRENTLY integrations_workflow_row ON integrations.integrations (workflow_id) WHERE kind = 'workflow';
DROP INDEX CONCURRENTLY IF EXISTS integrations.integrations_endpoint_url;
CREATE UNIQUE INDEX CONCURRENTLY integrations_endpoint_url ON integrations.integrations (workflow_id, url) WHERE kind = 'endpoint';
RESET lock_timeout;
