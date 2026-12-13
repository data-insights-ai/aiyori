-- A channel's link previews: off, the links posted in it from then on get
-- none (the previews module asks chat.Service.LinkSource); previews there
-- are stay. A new channel has them on. The release before reads nothing of
-- the column and fetches as the workspace allows, which a rollback brings
-- back.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.channels ADD COLUMN link_previews boolean NOT NULL DEFAULT true;
GRANT UPDATE (link_previews) ON chat.channels TO aiyori_app;
