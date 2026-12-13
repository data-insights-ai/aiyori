-- A message whose links get no previews, marked when it is posted or
-- edited and never cleared by an edit: the workspace, its channel or its author turned them off, or,
-- for a relayed copy, its origin on the other side of a shared channel
-- did (the relayed message's noPreviews). The shares module sends it with
-- the message, and chat.Service.LinkSource tells the previews module. The
-- release before writes the default, false, and reads nothing of it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages ADD COLUMN no_previews boolean NOT NULL DEFAULT false;
GRANT UPDATE (no_previews) ON chat.messages TO aiyori_app;
