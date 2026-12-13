-- Message priority (WEB-6): a notification about an important or urgent
-- message keeps that priority as it was posted, so the bell, the inbox and
-- a push show it; NULL for a standard one and for what is no message. The
-- release before writes none and reads past it.

-- +goose Up
ALTER TABLE notify.notifications ADD COLUMN priority text CHECK (priority IN ('important', 'urgent'));
