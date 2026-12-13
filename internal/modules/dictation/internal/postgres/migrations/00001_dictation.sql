-- The dictation module (docs/adr/0018-feature-modules.md): one row,
-- written once an admin first saves the settings; until then dictation is
-- the browser's. The speech-to-text service's key is sealed with
-- SECRETS_KEK (rho-kit's envelope), so the database holds no key in the
-- clear. Only the api reads and writes it.

-- +goose Up
CREATE SCHEMA dictation;
GRANT USAGE ON SCHEMA dictation TO aiyori_app;

CREATE TABLE dictation.settings (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    mode       text NOT NULL CHECK (mode IN ('off', 'browser', 'service')),
    base_url   text NOT NULL,
    model      text NOT NULL,
    sealed_key bytea,
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (mode, base_url, model, sealed_key, updated_by, updated_at) ON dictation.settings TO aiyori_app;
