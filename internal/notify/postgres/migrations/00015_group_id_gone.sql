-- contract: v0.2.0 a notification names its group as its subject (subject_kind, subject_id), and v0.2.0 neither reads nor writes group_id; nor does it leave out a direct message's or a thread reply's notification, which no release since v0.1.11 keeps, so those a rollback to v0.1.10 wrote go. v0.1.35 selects group_id with every notification it reads: on this schema its replicas fail to list a person's notifications, show their inbox, export them and deliver their pushes until they stop, so the api and work stop before the deploy (deploy/OPERATIONS.md). A rollback to v0.1.35 restores the backup taken before the deploy
-- First the rows v0.1.33 wrote while v0.1.34 rolled out, which have no
-- subject_kind, get what 00014 gave the older rows: a linked group's
-- notice its group as its subject, a due reminder and an action item
-- their kind, a reminder its asked and its page, a notice of the
-- person's own removal from a conversation its removed.

-- +goose Up
SET LOCAL lock_timeout = '5s';
UPDATE notify.notifications SET removed = true
    WHERE subject_kind IS NULL AND source IN ('groupLeft', 'groupUnlinked');
UPDATE notify.notifications SET asked = true, link = '/reminders'
    WHERE subject_kind IS NULL AND source = 'reminder';
UPDATE notify.notifications SET subject_kind = source
    WHERE subject_kind IS NULL AND source IN ('reminder', 'actionItem');
UPDATE notify.notifications SET subject_kind = 'group', subject_id = group_id
    WHERE subject_kind IS NULL AND group_id IS NOT NULL;
ALTER TABLE notify.notifications DROP COLUMN group_id;
DELETE FROM notify.notifications WHERE source IN ('direct', 'threadReply');
