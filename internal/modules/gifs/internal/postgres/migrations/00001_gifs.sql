-- The GIF search module (V2-19, docs/adr/0018-feature-modules.md): one
-- row, written once an admin first saves the settings. The provider's key
-- is sealed with SECRETS_KEK (rho-kit's envelope), so the database holds
-- no key in the clear. Only the api reads and writes it.

-- +goose Up
CREATE SCHEMA gifs;
GRANT USAGE ON SCHEMA gifs TO aiyori_app;

CREATE TABLE gifs.settings (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    enabled    boolean NOT NULL,
    provider   text NOT NULL CHECK (provider IN ('giphy')),
    sealed_key bytea,
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (enabled, provider, sealed_key, updated_by, updated_at) ON gifs.settings TO aiyori_app;
