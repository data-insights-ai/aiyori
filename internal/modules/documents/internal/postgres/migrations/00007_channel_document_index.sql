-- One channel document a channel, and the way to it.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction

-- +goose Up
SET lock_timeout = '5s';
DROP INDEX CONCURRENTLY IF EXISTS documents.documents_channel_document;
CREATE UNIQUE INDEX CONCURRENTLY documents_channel_document ON documents.documents (channel_id) WHERE channel_document;
