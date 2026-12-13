-- The work role rebuilds the person an assistant answers, as they would
-- authenticate now (PrincipalOf): with the API key they asked with, a
-- guest only within their term. It reads only what limits that key and
-- that term, never a key's secret, name or uses, nor who invited a guest.

-- +goose Up
GRANT SELECT (id, user_id, scopes, channel_ids, expires_at, revoked_at) ON identity.api_keys TO aiyori_work;
GRANT SELECT (user_id, expires_at) ON identity.guests TO aiyori_work;
