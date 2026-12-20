-- Refresh-token families (docs/explanation/mcp-oauth.md): one row per grant's code exchange
-- keeps a grant's refresh state for its whole life, however often it
-- refreshes, so a copy of any of its refresh tokens ends the grant at any
-- age (RFC 9700 section 4.14.2) without a row per rotation.
--
-- A refresh token reads <prefix><family>.<secret>. hash is the SHA-256 of
-- the family, a random 128-bit value only the tokens carry, so knowing a
-- grant's or client's id ends no grant. current_hash is the SHA-256 of the
-- token that rotates next; previous_hash, previous_used_at and successor
-- (the answer sealed with a key only the previous token gives) are kept
-- for the retry minute and cleared by the OAuth sweep. A row goes when its
-- grant ends.
--
-- oauth_tokens now holds only access tokens. Its refresh rows, used ones
-- with their used_at and successor, were written only by builds before
-- families, in no release: they are refused, their client signs in
-- again, and they go at their grant's end. The columns refresh, used_at
-- and successor and the index oauth_tokens_successor go in a later
-- contraction. No release before this one has OAuth, so none reads the
-- new table.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE identity.oauth_refresh_families (
    hash             bytea PRIMARY KEY CHECK (length(hash) = 32),
    key_id           uuid NOT NULL REFERENCES identity.api_keys (id) ON DELETE CASCADE,
    client_id        text NOT NULL,
    created_at       timestamptz NOT NULL,
    expires_at       timestamptz NOT NULL,
    current_hash     bytea NOT NULL CHECK (length(current_hash) = 32),
    previous_hash    bytea CHECK (previous_hash IS NULL OR length(previous_hash) = 32),
    previous_used_at timestamptz,
    successor        bytea
);
CREATE INDEX oauth_refresh_families_key ON identity.oauth_refresh_families (key_id);
CREATE INDEX oauth_refresh_families_expiry ON identity.oauth_refresh_families (expires_at);
CREATE INDEX oauth_refresh_families_previous ON identity.oauth_refresh_families (previous_used_at)
    WHERE previous_used_at IS NOT NULL;
GRANT SELECT, INSERT, UPDATE, DELETE ON identity.oauth_refresh_families TO aiyori_app;
