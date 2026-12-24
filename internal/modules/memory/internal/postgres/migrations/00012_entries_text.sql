-- The words of the entries' texts, for chat's search. An index on the
-- expression needs no column to fill, so the release before keeps writing
-- entries as it does.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction

-- +goose Up
SET lock_timeout = '5s';
DROP INDEX CONCURRENTLY IF EXISTS memory.entries_text;
CREATE INDEX CONCURRENTLY entries_text ON memory.entries USING gin (to_tsvector('memory.search'::regconfig, text));
