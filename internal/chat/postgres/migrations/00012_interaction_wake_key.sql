-- The API key the run that showed an interaction was asked with
-- (chat.InteractionWake.KeyID), which the run an answer wakes keeps, so it
-- does no more than that key may and nothing once it is revoked (ADR
-- 0009). NULL for a browser session; the release before writes none, and
-- its wakes run as the person's account, as before.

-- +goose Up
ALTER TABLE chat.interactions ADD COLUMN wake_key_id uuid,
    ADD CONSTRAINT interactions_wake_key CHECK (wake_key_id IS NULL OR wake_for IS NOT NULL);
GRANT UPDATE (wake_key_id) ON chat.interactions TO aiyori_app, aiyori_work;
