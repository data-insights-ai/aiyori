-- widens: polls_ballot_check admits anonymous, a poll whose readers, sender, admins and exports never learn who chose what (ADR 0038); every row an earlier release wrote passes it, and the release before shows such a poll as a form that stores each vote with its voter, so anonymous polls are closed before a rollback (deploy/OPERATIONS.md)
--
-- An anonymous poll keeps no answer in chat.interaction_answers and no
-- time of a vote, since times would link voter and choice:
--
-- - chat.poll_voters: that a person voted, which takes one vote per
--   person (its primary key) and which a hold keeps.
-- - chat.poll_counters: the votes of each option, all people's: only a
--   person votes on an anonymous poll. A final choice is only an
--   increment here, so no row holds it.
-- - chat.poll_choices: a changeable choice until closing, filed under
--   sha256(secret || voter id), the poll's secret in
--   chat.anonymous_polls. Closing adds them to the counters and deletes
--   them and the secret, regardless of a hold.
-- - chat.anonymous_polls: the secret, and how many voted at closing
--   (voters, NULL while open). Readers see no count before closing, and
--   at closing only where at least three voted.
--
-- The check is validated by 00054, so this migration holds its lock only
-- for the swap.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.polls DROP CONSTRAINT polls_ballot_check;
ALTER TABLE chat.polls ADD CONSTRAINT polls_ballot_check CHECK (ballot IN ('open', 'anonymous')) NOT VALID;

CREATE TABLE chat.anonymous_polls (
    message_id    uuid PRIMARY KEY REFERENCES chat.polls (message_id) ON DELETE CASCADE,
    secret     bytea,
    voters     integer
);
GRANT SELECT, INSERT, UPDATE (secret, voters) ON chat.anonymous_polls TO aiyori_app;
GRANT SELECT ON chat.anonymous_polls TO aiyori_work;

CREATE TABLE chat.poll_voters (
    message_id uuid NOT NULL REFERENCES chat.anonymous_polls (message_id) ON DELETE CASCADE,
    user_id    uuid NOT NULL,
    PRIMARY KEY (message_id, user_id)
);
-- A person's export and erasure read their rows.
CREATE INDEX poll_voters_user ON chat.poll_voters (user_id);
GRANT SELECT, INSERT, DELETE ON chat.poll_voters TO aiyori_app;
GRANT SELECT ON chat.poll_voters TO aiyori_work;

CREATE TABLE chat.poll_counters (
    message_id uuid NOT NULL REFERENCES chat.anonymous_polls (message_id) ON DELETE CASCADE,
    value      text NOT NULL,
    votes      integer NOT NULL,
    PRIMARY KEY (message_id, value)
);
GRANT SELECT, INSERT, UPDATE (votes) ON chat.poll_counters TO aiyori_app;

CREATE TABLE chat.poll_choices (
    message_id uuid NOT NULL REFERENCES chat.anonymous_polls (message_id) ON DELETE CASCADE,
    voter_key  bytea NOT NULL,
    selected   text[] NOT NULL,
    PRIMARY KEY (message_id, voter_key)
);
GRANT SELECT, INSERT, UPDATE (selected), DELETE ON chat.poll_choices TO aiyori_app;
