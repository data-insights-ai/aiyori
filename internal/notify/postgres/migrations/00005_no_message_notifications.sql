-- contract: v0.1.11 deletes the notifications of direct messages and thread replies, which v0.1.11 no longer keeps; a rollback to v0.1.10 loses those it had and keeps working, its new ones age out
-- A data cleanup, not a schema contraction: no table, column or constraint
-- changes. A direct message or a thread reply no longer keeps a
-- notification (notify.Source.Kept): chat's read positions say what of
-- them is unread, and the inbox lists their conversations and threads from
-- there. The rows already kept are a second copy of that state, of
-- sources the API no longer has; nothing of this release shows them (the
-- list of notifications, its count and the inbox leave them out), so they
-- would only wait for the retention sweep. The release before still writes
-- such rows; on a rollback it adds new ones, which this migration, run
-- once, does not see: they are left out the same way and age out with the
-- retention policy. Row locks only: the statement waits at most a few
-- seconds behind a running one, and on a timeout the migration changes
-- nothing and fails, so the deploy stops before the new release starts.

-- +goose Up
SET LOCAL lock_timeout = '5s';
DELETE FROM notify.notifications WHERE source IN ('direct', 'threadReply');
