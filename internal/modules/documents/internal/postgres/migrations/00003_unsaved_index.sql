-- The documents with commits no version was kept for yet, which a round
-- asks for every few seconds.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction

-- +goose Up
SET lock_timeout = '5s';
DROP INDEX CONCURRENTLY IF EXISTS documents.documents_unsaved;
CREATE INDEX CONCURRENTLY documents_unsaved ON documents.documents (updated_at) WHERE version > saved_version;
