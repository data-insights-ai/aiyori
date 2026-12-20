-- Sealed polls (docs/explanation/documents-and-polls.md, "Polls, sealed"; docs/explanation/encryption.md, "Polls and
-- documents"): a poll of an end-to-end encrypted channel, whose question
-- and options are sealed in its message's ciphertext. In clear the server
-- keeps only what it bounds ballots by: the poll's modes and its closing.
-- It has no form, so it is no row of chat.polls, which the release before
-- would show as a form without options; that release ignores these
-- tables and refuses a poll in an encrypted channel.
--
-- - chat.sealed_polls: the modes, closes_at, and closed_at once its sender
--   or a channel owner closed it. Only open ballots (anonymous ones wait
--   for an outside review of their design).
-- - chat.sealed_ballots: each voter's ballot as their device sealed it,
--   one per voter (its primary key), with when it was cast. A replaced
--   ballot is overwritten, so the chat keeps the current one.
-- - chat.held_sealed_ballots: what legal holds keep apart (docs/explanation/legal-holds.md): a
--   ballot a later one replaced (replaced_at), or one that left the chat
--   with its deleted poll or its erased voter (replaced_at NULL). It goes
--   with ReleaseUnheld once no hold covers the poll.
--
-- The work role, which answers for assistants, reads none of them: an
-- encrypted conversation never goes to a model.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE chat.sealed_polls (
    message_id uuid PRIMARY KEY REFERENCES chat.messages (id) ON DELETE CASCADE,
    votes      text NOT NULL CHECK (votes IN ('changeable', 'final')),
    ballot     text NOT NULL CHECK (ballot IN ('open')),
    closes_at  timestamptz,
    closed_at  timestamptz
);
GRANT SELECT, INSERT, UPDATE (closed_at), DELETE ON chat.sealed_polls TO aiyori_app;

-- The bound is chat.MaxBallotCiphertext.
CREATE TABLE chat.sealed_ballots (
    message_id uuid NOT NULL REFERENCES chat.sealed_polls (message_id) ON DELETE CASCADE,
    user_id    uuid NOT NULL,
    ciphertext text NOT NULL CHECK (length(ciphertext) BETWEEN 1 AND 4096),
    cast_at    timestamptz NOT NULL,
    PRIMARY KEY (message_id, user_id)
);
-- A person's export and erasure read their rows.
CREATE INDEX sealed_ballots_user ON chat.sealed_ballots (user_id);
GRANT SELECT, INSERT, UPDATE (ciphertext, cast_at), DELETE ON chat.sealed_ballots TO aiyori_app;

CREATE TABLE chat.held_sealed_ballots (
    message_id  uuid NOT NULL REFERENCES chat.messages (id) ON DELETE CASCADE,
    user_id     uuid NOT NULL,
    ciphertext  text NOT NULL,
    cast_at     timestamptz NOT NULL,
    replaced_at timestamptz,
    PRIMARY KEY (message_id, user_id, cast_at)
);
GRANT SELECT, INSERT, DELETE ON chat.held_sealed_ballots TO aiyori_app;
