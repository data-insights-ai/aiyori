-- The memory module: a channel's decisions, open questions and action
-- items, which assistants propose and people confirm, and a person's
-- notes for their own assistants. Channel, message and account ids are
-- chat's and identity's, reminder ids the reminders module's; they are not
-- foreign keys across schemas. An end-to-end encrypted channel keeps no
-- entries (the service refuses them).

-- +goose Up
CREATE SCHEMA memory;
GRANT USAGE ON SCHEMA memory TO aiyori_app, aiyori_work;

-- An entry links to the message it comes from (message_id) and keeps when
-- that message was written (message_at), which it follows into retention:
-- an entry never outlives the message it records. A deleted message takes
-- its proposals with it and leaves its confirmed entries unlinked
-- (message_id NULL). owner_id is the person an action item is for or a
-- question is asked to, so an event rule reminds them when it stays
-- unanswered (V2-12); due_at is an action item's, and reminder_id its
-- owner's reminder while it is confirmed and open. proposed_by,
-- requested_by and confirmed_by become NULL when their account is
-- deleted; the entry stays, as messages do.
CREATE TABLE memory.entries (
    id           uuid PRIMARY KEY,
    channel_id   uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('decision', 'question', 'actionItem')),
    state        text NOT NULL CHECK (state IN ('proposed', 'confirmed')),
    text         text NOT NULL CHECK (length(text) BETWEEN 1 AND 500),
    message_id   uuid,
    message_at   timestamptz NOT NULL,
    owner_id     uuid,
    due_at       timestamptz,
    reminder_id  uuid,
    proposed_by  uuid,
    requested_by uuid,
    confirmed_by uuid,
    confirmed_at timestamptz,
    closed_at    timestamptz,
    created_at   timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL,
    CONSTRAINT entries_decision_open CHECK (kind <> 'decision' OR closed_at IS NULL),
    CONSTRAINT entries_confirmed CHECK (state = 'confirmed' OR (confirmed_at IS NULL AND closed_at IS NULL AND reminder_id IS NULL)),
    CONSTRAINT entries_owner_check
        CHECK (kind = 'actionItem' OR (due_at IS NULL AND reminder_id IS NULL AND (kind = 'question' OR owner_id IS NULL)))
);
CREATE INDEX entries_channel ON memory.entries (channel_id, id);
CREATE INDEX entries_message_at ON memory.entries (message_at);
CREATE INDEX entries_message ON memory.entries (message_id) WHERE message_id IS NOT NULL;
CREATE INDEX entries_owner ON memory.entries (owner_id) WHERE owner_id IS NOT NULL;
CREATE INDEX entries_open_assigned ON memory.entries (channel_id, kind)
    WHERE state = 'confirmed' AND closed_at IS NULL AND owner_id IS NOT NULL;
GRANT SELECT, INSERT, DELETE,
    UPDATE (state, text, message_id, owner_id, due_at, reminder_id, proposed_by, requested_by, confirmed_by, confirmed_at, closed_at, updated_at)
    ON memory.entries TO aiyori_app;
-- The work role, where assistants run, proposes entries and reads the
-- confirmed ones.
GRANT SELECT, INSERT ON memory.entries TO aiyori_work;

-- A person's note for one of their own assistants; only they read it.
CREATE TABLE memory.notes (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL,
    assistant_id uuid NOT NULL,
    text         text NOT NULL CHECK (length(text) BETWEEN 1 AND 1000),
    created_at   timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL
);
CREATE INDEX notes_owner ON memory.notes (user_id, assistant_id, id);
GRANT SELECT, INSERT, DELETE, UPDATE (text, updated_at) ON memory.notes TO aiyori_app;
GRANT SELECT ON memory.notes TO aiyori_work;
