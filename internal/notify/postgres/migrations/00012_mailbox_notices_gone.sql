-- contract: v0.1.32 the team mailboxes go (docs/explanation/connectors.md), and with them the admins' notices that one was connected or stopped (mailboxConnected, mailboxStopped): those notifications are deleted and the source's check no longer takes them; v0.1.31 writes them only from the mailboxes module, whose schema is gone too, so a rollback restores the backup taken before the deploy (deploy/OPERATIONS.md)

-- +goose Up
SET LOCAL lock_timeout = '5s';
DELETE FROM notify.notifications WHERE source IN ('mailboxConnected', 'mailboxStopped');
ALTER TABLE notify.notifications DROP CONSTRAINT notifications_source_check;
ALTER TABLE notify.notifications ADD CONSTRAINT notifications_source_check
    CHECK (source IN ('mention', 'direct', 'threadReply', 'keyword', 'reminder', 'assistant', 'observerPaused', 'actionItem', 'groupJoined', 'groupLeft', 'groupUnlinked', 'googleReconnect', 'skillProposal'));
