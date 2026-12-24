-- The documents whose words the search does not have yet, which a round
-- asks for every few seconds.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction

-- +goose Up
SET lock_timeout = '5s';
DROP INDEX CONCURRENTLY IF EXISTS documents.documents_unindexed;
CREATE INDEX CONCURRENTLY documents_unindexed ON documents.documents (search_failed_at NULLS FIRST, updated_at DESC) WHERE searched_at IS DISTINCT FROM updated_at;
