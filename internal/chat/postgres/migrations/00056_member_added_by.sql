-- added_by is who added the member (addMember), NULL for one who joined,
-- created the channel or came through a group or a share. Undoing an
-- applied template takes back its own add of an assistant, and only
-- that one (docs/explanation/templates.md, takeBackAdd): a member may not remove others, and
-- the same assistant added by someone else, or again after leaving,
-- stays. Adding a nullable column without a default rewrites nothing;
-- the release before never names it, so it runs on this schema.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.members ADD COLUMN added_by uuid;
