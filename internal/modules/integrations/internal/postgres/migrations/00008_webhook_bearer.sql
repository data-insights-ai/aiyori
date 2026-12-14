-- A webhook's or a slash command's bearer token, for tools that accept a
-- request only with `Authorization: Bearer <token>` (Grok Bot's routines).
-- It is sealed under SECRETS_KEK, bound to the integration and its URL
-- (module.Sealed, so rekey re-wraps it); NULL while none is set. The
-- release before reads its rows through an explicit column list and
-- never writes the column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE integrations.integrations ADD COLUMN bearer bytea;
GRANT UPDATE (bearer) ON integrations.integrations TO aiyori_app;
