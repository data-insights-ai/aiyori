-- The reminders module: a person's reminders of a message or of a text.
-- Channel, message and user ids are chat's and identity's; they are not
-- foreign keys across schemas. set_by is the assistant that set one for
-- the person who asked it, or the person who confirmed or changed an
-- action item whose owner it reminds (for_item, counted apart from the
-- person's own). due_at is set when it fell due; marking it done deletes
-- it.

-- +goose Up
CREATE SCHEMA reminders;
GRANT USAGE ON SCHEMA reminders TO aiyori_app, aiyori_work;

CREATE TABLE reminders.reminders (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL,
    channel_id uuid,
    message_id uuid,
    text       text NOT NULL DEFAULT '' CHECK (length(text) <= 1000),
    remind_at  timestamptz NOT NULL,
    due_at     timestamptz,
    created_at timestamptz NOT NULL,
    set_by     uuid,
    for_item   boolean NOT NULL DEFAULT false,
    CHECK ((channel_id IS NULL) = (message_id IS NULL)),
    CHECK (message_id IS NOT NULL OR text <> '')
);
CREATE INDEX reminders_due ON reminders.reminders (remind_at) WHERE due_at IS NULL;
CREATE INDEX reminders_user ON reminders.reminders (user_id, id);
CREATE INDEX reminders_set_by ON reminders.reminders (set_by) WHERE set_by IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (text, remind_at, due_at), DELETE ON reminders.reminders TO aiyori_app;
GRANT SELECT, INSERT ON reminders.reminders TO aiyori_work;
