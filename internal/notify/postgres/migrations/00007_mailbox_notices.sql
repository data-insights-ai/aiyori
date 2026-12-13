-- contract: v0.1.16 the source check is replaced by a wider one; nothing is removed, and after a rollback the release before lists such notifications by a source it does not know, as an unknown kind
-- Team mailboxes: the workspace's admins hear that a team
-- mailbox was connected (mailboxConnected) and that Aiyori stopped
-- reading one that is no team mailbox any more (mailboxStopped), from
-- the mailbox's account. The source's check takes the new values; the
-- release before writes none of them and reads past them.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE notify.notifications DROP CONSTRAINT notifications_source_check;
ALTER TABLE notify.notifications ADD CONSTRAINT notifications_source_check
    CHECK (source IN ('mention', 'direct', 'threadReply', 'keyword', 'reminder', 'assistant', 'observerPaused', 'actionItem', 'groupJoined', 'groupLeft', 'groupUnlinked', 'mailboxConnected', 'mailboxStopped'));
