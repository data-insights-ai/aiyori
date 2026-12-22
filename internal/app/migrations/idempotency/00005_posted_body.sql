-- A post with an Idempotency-Key names its message beside the key in its
-- own transaction (internal/app/idempotency, Kept), so a retry finds the
-- message even when the server was lost before it kept the answer.
-- posted_body is the fingerprint of the request that posted it: the key
-- with another body stays refused. The previous release writes none.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE idempotency.kept_messages ADD COLUMN posted_body bytea;
