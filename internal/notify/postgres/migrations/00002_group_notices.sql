-- contract: v0.1.0 the source check is replaced by a wider one; nothing is removed, and after a rollback the release before lists such notifications by a source it does not know, as an unknown kind
-- Channels follow groups (docs/explanation/user-groups.md): a person hears that a linked
-- group added them to a channel (groupJoined) or took them out
-- (groupLeft), and a channel's owner that a link they made went with
-- their right (groupUnlinked), with the group. The source's check takes
-- the new values; the release before writes none of them and reads past
-- them.

-- +goose Up
ALTER TABLE notify.notifications DROP CONSTRAINT notifications_source_check;
ALTER TABLE notify.notifications ADD CONSTRAINT notifications_source_check
    CHECK (source IN ('mention', 'direct', 'threadReply', 'keyword', 'reminder', 'assistant', 'observerPaused', 'actionItem', 'groupJoined', 'groupLeft', 'groupUnlinked'));
ALTER TABLE notify.notifications ADD COLUMN group_id uuid;
