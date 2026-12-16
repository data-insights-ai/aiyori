-- Reactions to a person's own message: one notification per message
-- (source reaction, request_id derived from the message and its author),
-- which a newer reaction makes unread again with its reactor, time and
-- silence, and which goes once no reaction is left. news_at is the time
-- of the newest reaction it counts. Each person chooses how they hear of
-- them (reactions: off, activity or push; activity until they choose) and
-- whether an assistant's reaction counts (assistant_reactions).

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE notify.settings
    ADD COLUMN reactions text NOT NULL DEFAULT 'activity',
    ADD COLUMN assistant_reactions boolean NOT NULL DEFAULT false;
ALTER TABLE notify.settings ADD CONSTRAINT settings_reactions_check
    CHECK (reactions IN ('off', 'activity', 'push')) NOT VALID;
GRANT UPDATE (reactions, assistant_reactions) ON notify.settings TO aiyori_app;
GRANT UPDATE (actor_id, created_at, news_at, silenced_by) ON notify.notifications TO aiyori_app;
