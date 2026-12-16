-- A step that waits for people (an ask's answers, an assistant's answer)
-- is woken by what it posted: the message's id is the step's effect id,
-- which run_steps_effect finds. The index is built without blocking the
-- release still serving, so the file runs without a transaction.

-- squawk-disable-assume-in-transaction
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS workflows.run_steps_effect;
CREATE INDEX CONCURRENTLY run_steps_effect ON workflows.run_steps (effect_id);
RESET lock_timeout;
