-- contract: v0.3.0 is the first release with identity.oauth_tokens (OAuth came after v0.2.1): v0.2.1 neither reads nor writes it, so a rollback to v0.2.1 loses nothing it reads
-- Since refresh-token families (00026) a grant's refresh state lives in
-- identity.oauth_refresh_families, and oauth_tokens holds only access
-- tokens. The refresh rows of the builds before families go with their
-- columns refresh, used_at and successor: no release wrote or reads them,
-- and their clients already sign in again. An access token is never
-- changed, so the api keeps no UPDATE on the table.

-- +goose Up
SET LOCAL lock_timeout = '5s';
DELETE FROM identity.oauth_tokens WHERE refresh;
ALTER TABLE identity.oauth_tokens DROP COLUMN refresh, DROP COLUMN used_at, DROP COLUMN successor;
REVOKE UPDATE ON identity.oauth_tokens FROM aiyori_app;
