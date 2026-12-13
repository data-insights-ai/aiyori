-- contract: v0.3.0 is the first release with identity.oauth_tokens (OAuth came after v0.2.1): v0.2.1 neither reads nor writes it, so a rollback to v0.2.1 loses nothing it reads
-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- The index over the used refresh rows of the builds before refresh
-- families (00026) goes before their columns (00028). It is dropped
-- without blocking the release still serving, so the file runs without a
-- transaction.

-- +goose Up
SET lock_timeout = '5s';
DROP INDEX CONCURRENTLY IF EXISTS identity.oauth_tokens_successor;
RESET lock_timeout;
