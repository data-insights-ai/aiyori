-- widens: entries_confirmed admits an entry in effect by automation (acting) that is closed or keeps its owner's reminder while its state stays proposed; every row an earlier release wrote passes it, and after a rollback the release before shows such an entry as a proposal, closed or with its owner's reminder, which a person confirms or rejects
-- An entry in effect by automation counts as a confirmed one does
-- without a person's confirmation (docs/adr/0038-channel-document-and-
-- polls.md, "Autonomy"). Only a person confirms, so confirmed_at stays a
-- confirmed entry's.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE memory.entries DROP CONSTRAINT entries_confirmed;
ALTER TABLE memory.entries ADD CONSTRAINT entries_confirmed
    CHECK (state = 'confirmed' OR (confirmed_at IS NULL AND (acting OR (closed_at IS NULL AND reminder_id IS NULL)))) NOT VALID;
