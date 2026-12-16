-- An erasure and the retention sweep that finishes it find the entries
-- that name a person as proposer, requester or confirmer (ForgetProposer,
-- ForgetRequester, ForgetConfirmer, NamingMessages), under chat's holds
-- lock; owner_id has its index since 00001. The indexes are built
-- without blocking the release still serving, so the file runs without a
-- transaction.

-- squawk-disable-assume-in-transaction
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index that IF NOT
-- EXISTS would keep, so the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS memory.entries_proposed_by;
CREATE INDEX CONCURRENTLY entries_proposed_by ON memory.entries (proposed_by) WHERE proposed_by IS NOT NULL;
DROP INDEX CONCURRENTLY IF EXISTS memory.entries_requested_by;
CREATE INDEX CONCURRENTLY entries_requested_by ON memory.entries (requested_by) WHERE requested_by IS NOT NULL;
DROP INDEX CONCURRENTLY IF EXISTS memory.entries_confirmed_by;
CREATE INDEX CONCURRENTLY entries_confirmed_by ON memory.entries (confirmed_by) WHERE confirmed_by IS NOT NULL;
