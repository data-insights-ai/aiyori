-- contract: v0.1.34 the source's check takes any producer's name, and group_id is no longer written (subject_kind and subject_id instead); after a rollback the release before lists a notification of a source it does not know as an unknown kind, and a linked group's notice written since without its group
-- A producer says what notify needs of its notifications (internal/notify
-- README.md): what one is about beyond a message (subject_kind,
-- subject_id), what its push says (line, by language), and whether the
-- person asked for it (asked), which neither mute nor a level of nothing
-- holds back, and the page its push opens when it is about no message
-- (link), and whether it tells of the person's own removal from the
-- conversation (removed), which reaches them though they may no longer
-- read it. The source is the producer's name, in the form the check
-- holds. group_id stays for the release before and is copied into the
-- subject; a due reminder and an action item keep their kind as their
-- subject, without an id, which notify never knew.
-- During the rolling deploy, minutes at most, the release before still
-- writes notifications without these fields, which this release then
-- reads as written: their pushes say "New message in …"; a due
-- reminder's push opens the inbox, and a muted conversation or a push
-- level of nothing holds it back; a notice of the person's own removal
-- from a conversation (groupLeft, groupUnlinked) is pushed to nobody, as
-- they can no longer read it; a linked group's notice names no group.
-- 00015 gives those rows the fields.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE notify.notifications
    ADD COLUMN subject_kind text,
    ADD COLUMN subject_id uuid,
    ADD COLUMN line jsonb,
    ADD COLUMN asked boolean NOT NULL DEFAULT false,
    ADD COLUMN link text,
    ADD COLUMN removed boolean NOT NULL DEFAULT false;
ALTER TABLE notify.notifications ADD CONSTRAINT notifications_link_check
    CHECK (link IS NULL OR (length(link) <= 200 AND link ~ '^/([^/\\[:cntrl:]][^[:cntrl:]]*)?$'));
UPDATE notify.notifications SET subject_kind = 'group', subject_id = group_id WHERE group_id IS NOT NULL;
UPDATE notify.notifications SET subject_kind = source WHERE source IN ('reminder', 'actionItem');
UPDATE notify.notifications SET removed = true WHERE source IN ('groupLeft', 'groupUnlinked');
UPDATE notify.notifications SET asked = true, link = '/reminders' WHERE source = 'reminder';
ALTER TABLE notify.notifications DROP CONSTRAINT notifications_source_check;
ALTER TABLE notify.notifications ADD CONSTRAINT notifications_source_check
    CHECK (source ~ '^[a-z][A-Za-z]{0,39}$');
