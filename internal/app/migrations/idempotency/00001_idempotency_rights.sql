-- The api keeps the answer of a request with an Idempotency-Key for 24
-- hours, locks a key while its request is answered, and sweeps the
-- expired keys (internal/app/idempotency). The work role answers no
-- requests and gets nothing.

-- +goose Up
GRANT SELECT, INSERT, UPDATE, DELETE ON idempotency.idempotency_keys TO aiyori_app;
