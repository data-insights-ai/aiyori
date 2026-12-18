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
-- - chat.poll_choices: a changeable choice until closing, filed under a
--   key the api derives from the voter and the poll's secret
--   (HMAC-SHA256). Closing adds them to the counters and deletes them and
--   the secret, regardless of a hold.
-- - chat.anonymous_polls: the secret, made at the first changeable vote
--   and sealed under SECRETS_KEK, so the database alone derives no key;
--   how many voted at closing (voters, NULL while open), which readers
--   see from then on, with the counts only where at least three voted;
--   and how many voters an erasure removed while it was open (erased),
--   whose choices still count. The work role reads no secret.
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
    voters     integer,
    erased     integer NOT NULL DEFAULT 0
);
GRANT SELECT, INSERT, UPDATE (secret, voters, erased) ON chat.anonymous_polls TO aiyori_app;
GRANT SELECT (message_id, voters) ON chat.anonymous_polls TO aiyori_work;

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
-- The work role shows a closed poll's counts in the messages it reads.
GRANT SELECT ON chat.poll_counters TO aiyori_work;

CREATE TABLE chat.poll_choices (
    message_id uuid NOT NULL REFERENCES chat.anonymous_polls (message_id) ON DELETE CASCADE,
    voter_key  bytea NOT NULL,
    selected   text[] NOT NULL,
    PRIMARY KEY (message_id, voter_key)
);
GRANT SELECT, INSERT, UPDATE (selected), DELETE ON chat.poll_choices TO aiyori_app;
