-- Polls (docs/explanation/documents-and-polls.md): a poll is a
-- message with a form, its votes the form's answers in
-- chat.interaction_answers. chat.polls adds the poll's modes, its times
-- and whether its closing was told (closed_at, poll.closed) and its
-- reminder sent (reminded_at), once each. The release before ignores
-- it: a poll is a form there whose votes are kept, and closing it there
-- closes the form, which the poll round tells once this release runs
-- again.
--
-- chat.held_replaced_answers keeps, for the legal holds (docs/explanation/legal-holds.md), each
-- vote a later vote on the same poll replaced, with the time it was
-- replaced, as chat.held_reactions keeps a reaction taken back. It goes
-- with ReleaseUnheld once no hold covers the message.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE chat.polls (
    message_id       uuid PRIMARY KEY REFERENCES chat.interactions (message_id) ON DELETE CASCADE,
    multiple         boolean NOT NULL DEFAULT false,
    votes            text NOT NULL DEFAULT 'changeable' CHECK (votes IN ('changeable', 'final')),
    ballot           text NOT NULL DEFAULT 'open' CHECK (ballot IN ('open')),
    closes_at        timestamptz,
    remind_at        timestamptz,
    records_decision boolean NOT NULL DEFAULT true,
    reminded_at      timestamptz,
    closed_at        timestamptz
);
-- The poll round reads the open polls whose time came and the reminders
-- not sent whose time came; a poll open for good is in neither.
CREATE INDEX polls_closing ON chat.polls (closes_at) WHERE closed_at IS NULL;
CREATE INDEX polls_reminding ON chat.polls (remind_at) WHERE reminded_at IS NULL AND closed_at IS NULL;
GRANT SELECT, INSERT, UPDATE (reminded_at, closed_at) ON chat.polls TO aiyori_app;
GRANT SELECT ON chat.polls TO aiyori_work;

CREATE TABLE chat.held_replaced_answers (
    message_id  uuid NOT NULL REFERENCES chat.messages (id) ON DELETE CASCADE,
    user_id     uuid NOT NULL,
    action      text NOT NULL,
    "values"    jsonb NOT NULL,
    answered_at timestamptz NOT NULL,
    replaced_at timestamptz NOT NULL,
    PRIMARY KEY (message_id, user_id, answered_at)
);
GRANT SELECT, INSERT, DELETE ON chat.held_replaced_answers TO aiyori_app;
