-- A service account's webhook delivery names the agent's invocation it
-- belongs to (ADR 0040): a member's delivery its log row, an external
-- agent's envelope the call it brings. The column is new and may be
-- NULL, so the release before writes and reads deliveries unchanged; an
-- envelope's row it would send as accountReached reaches nothing, as its
-- agent is no member of the conversation.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE integrations.deliveries ADD COLUMN invocation_id uuid;
