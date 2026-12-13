-- The groups of the modules' tools an assistant may use (its owner, or an
-- admin for the organization's, turns each on): the asking person's
-- calendar, Drive and mail, a channel's team mailbox. Every assistant
-- starts with none. A version keeps them, as it keeps the browser; the
-- release before writes neither and leaves them as they are.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.assistants ADD COLUMN tools text[] NOT NULL DEFAULT '{}'
    CHECK (tools <@ ARRAY['calendar', 'drive', 'mail', 'mailboxes']::text[]);
GRANT UPDATE (tools) ON assistant.assistants TO aiyori_app;
ALTER TABLE assistant.versions ADD COLUMN tools text[] NOT NULL DEFAULT '{}';
