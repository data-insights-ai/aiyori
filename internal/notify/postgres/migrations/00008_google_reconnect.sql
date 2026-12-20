-- contract: v0.1.23 the source check is replaced by a wider one; nothing is removed, and after a rollback the release before lists such notifications by a source it does not know, as an unknown kind
-- Google as a built-in connector (docs/explanation/connectors.md): a person whose Google
-- connection from before could not be moved to Settings → Connectors
-- hears that they connect the account again there (googleReconnect), of
-- no conversation. The source's check takes the new value; the release
-- before writes none and reads past it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE notify.notifications DROP CONSTRAINT notifications_source_check;
ALTER TABLE notify.notifications ADD CONSTRAINT notifications_source_check
    CHECK (source IN ('mention', 'direct', 'threadReply', 'keyword', 'reminder', 'assistant', 'observerPaused', 'actionItem', 'groupJoined', 'groupLeft', 'groupUnlinked', 'mailboxConnected', 'mailboxStopped', 'googleReconnect'));
