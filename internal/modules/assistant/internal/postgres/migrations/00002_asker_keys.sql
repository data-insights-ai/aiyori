-- The API key a person asked with, kept with what runs later for them: a
-- confirmation's job (and so its sandbox run) and a task. What runs does
-- no more than that key may, and nothing once it is revoked (ADR 0009).
-- NULL for a browser session; the release before writes none, and its
-- work runs as the person's account, as before.

-- +goose Up
ALTER TABLE assistant.confirmations ADD COLUMN key_id uuid;
GRANT INSERT (key_id) ON assistant.confirmations TO aiyori_work;
-- An erased account's waiting calls name nobody (EndConfirmationsBy).
GRANT UPDATE (key_id) ON assistant.confirmations TO aiyori_app;
ALTER TABLE assistant.tasks ADD COLUMN key_id uuid;
