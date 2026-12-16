-- The round finds the steps still running in runs that ended (an
-- assistant step's answer that nothing waits for, which it cancels):
-- few rows, so a partial index of the running steps. Built without
-- blocking the release still serving, so the file runs without a
-- transaction.

-- squawk-disable-assume-in-transaction
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS workflows.run_steps_running;
CREATE INDEX CONCURRENTLY run_steps_running ON workflows.run_steps (kind, started_at) WHERE state = 'running';
