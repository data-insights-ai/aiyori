-- The api sends an external agent its invocation envelope with a read
-- handle, and a retried envelope a new token for the same handle (ADR
-- 0040); its expiry stays the first envelope's. Only grants: the release
-- before runs on them unchanged.

-- +goose Up
SET LOCAL lock_timeout = '5s';
GRANT UPDATE (token_hash) ON invocations.handles TO aiyori_app;
