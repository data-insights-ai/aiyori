-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- The OAuth sweep finds the used refresh tokens that still keep a sealed
-- answer past the retry minute. A used token stays until its grant ends,
-- so the table is large and only this index finds those few. It is built
-- without blocking the release still serving, so the file runs without a
-- transaction.

-- +goose Up
SET lock_timeout = '5s';
CREATE INDEX CONCURRENTLY IF NOT EXISTS oauth_tokens_successor ON identity.oauth_tokens (used_at) WHERE successor IS NOT NULL;
RESET lock_timeout;
