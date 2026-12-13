-- The answers of retried requests (internal/app/idempotency) live in a
-- schema of their own: rho-kit's idempotency store creates its table in it
-- (migrations.Sets), and its grants follow in
-- internal/app/migrations/idempotency.

-- +goose Up
CREATE SCHEMA idempotency;
GRANT USAGE ON SCHEMA idempotency TO aiyori_app;
