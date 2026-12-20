-- widens: polls_ballot_check admits anonymous, a poll whose readers, sender, admins and exports never learn who chose what (docs/explanation/documents-and-polls.md); every row an earlier release wrote passes it, and the release before shows such a poll as a form that stores each vote with its voter, so a rollback closes the open ones first (aiyori close-anonymous-polls, deploy/OPERATIONS.md)
--
-- An anonymous poll keeps no answer in chat.interaction_answers and no
-- time of a vote, since times would link voter and choice. While it is
-- open no row names a voter:
--
-- - chat.poll_choices: each vote under a key the api derives from the
--   voter and the poll's secret (HMAC-SHA256), one per voter (its primary
--   key): a changeable vote with its choice, a final one as a marker
--   (selected NULL). Closing adds the choices to the counters and deletes
--   them, regardless of a hold.
-- - chat.poll_counters: the votes of each option, all people's: only a
--   person votes on an anonymous poll. A final choice is only an
--   increment here, so no row holds it.
-- - chat.poll_voters: who voted, written at closing, which derives them
--   from the conversation's members and its leavers; a hold keeps it.
-- - chat.poll_leavers: who left a conversation, however, while an
--   anonymous poll in it was open, naming no poll; noted by a trigger on
--   chat.members.
-- - chat.anonymous_polls: the secret, made at the first vote and sealed
--   under SECRETS_KEK, so the database alone derives no key; how many
--   voted at closing (voters, NULL while open), which readers see from
--   then on, with the counts only where at least three voted; and how
--   many votes an erasure removed while it was open (erased), whose
--   choices still count.
--
-- So without SECRETS_KEK no row names an open poll's voter, and no join
-- (by xmin neither) ties a user id to a choice. A final vote's marker and
-- its counter increment share a transaction, which the WAL and dead row
-- versions keep until vacuum; naming that marker's voter still takes
-- SECRETS_KEK.
--
-- The work role, which holds no SECRETS_KEK, reads none of these
-- tables: the counters' changes would date votes. It reads a closed
-- poll's tally (chat.sealed_poll_tallies) and which polls have votes
-- (chat.voted_anonymous_polls), views that run with their owner's rights.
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

CREATE TABLE chat.poll_voters (
    message_id uuid NOT NULL REFERENCES chat.anonymous_polls (message_id) ON DELETE CASCADE,
    user_id    uuid NOT NULL,
    PRIMARY KEY (message_id, user_id)
);
-- A person's export and erasure read their rows.
CREATE INDEX poll_voters_user ON chat.poll_voters (user_id);
GRANT SELECT, INSERT, DELETE ON chat.poll_voters TO aiyori_app;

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
    selected   text[],
    PRIMARY KEY (message_id, voter_key)
);
GRANT SELECT, INSERT, UPDATE (selected), DELETE ON chat.poll_choices TO aiyori_app;

-- Who left a conversation, or was taken out of it, while an anonymous
-- poll in it was open: closing tries their keys too, as a vote outlives
-- its voter's membership, whose system message retention removes. It
-- names no poll and no vote. A conversation's rows go once no anonymous
-- poll in it is open (closed, deleted or released: the trigger on
-- chat.anonymous_polls), with the conversation, and a person's with
-- their erasure or a demo visitor's forgetting, but where a hold covers
-- an open poll there.
CREATE TABLE chat.poll_leavers (
    channel_id uuid NOT NULL REFERENCES chat.channels (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL,
    PRIMARY KEY (channel_id, user_id)
);
-- An erasure deletes the person's rows.
CREATE INDEX poll_leavers_user ON chat.poll_leavers (user_id);
GRANT SELECT, INSERT, DELETE ON chat.poll_leavers TO aiyori_app;
-- +goose StatementBegin
CREATE FUNCTION chat.note_poll_leaver() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    -- A conversation being deleted takes its rows anyway.
    IF EXISTS (SELECT 1 FROM chat.channels c WHERE c.id = OLD.channel_id)
        AND EXISTS (SELECT 1 FROM chat.anonymous_polls a JOIN chat.messages m ON m.id = a.message_id
            WHERE m.channel_id = OLD.channel_id AND a.voters IS NULL) THEN
        INSERT INTO chat.poll_leavers (channel_id, user_id) VALUES (OLD.channel_id, OLD.user_id)
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN NULL;
END
$$;
CREATE FUNCTION chat.forget_poll_leavers() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    DELETE FROM chat.poll_leavers l
    WHERE NOT EXISTS (SELECT 1 FROM chat.anonymous_polls a JOIN chat.messages m ON m.id = a.message_id
        WHERE m.channel_id = l.channel_id AND a.voters IS NULL);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.note_poll_leaver(), chat.forget_poll_leavers() FROM PUBLIC;
CREATE TRIGGER members_note_poll_leaver AFTER DELETE ON chat.members
    FOR EACH ROW EXECUTE FUNCTION chat.note_poll_leaver();
CREATE TRIGGER anonymous_polls_forget_leavers AFTER DELETE OR UPDATE OF voters ON chat.anonymous_polls
    FOR EACH STATEMENT EXECUTE FUNCTION chat.forget_poll_leavers();

-- A closed poll's tally: how many voted and the votes of each option,
-- nothing of an open one. security_barrier keeps a reader's conditions
-- from running on the rows it filters out.
CREATE VIEW chat.sealed_poll_tallies WITH (security_barrier) AS
SELECT p.message_id, p.voters,
    coalesce((SELECT jsonb_object_agg(k.value, k.votes) FROM chat.poll_counters k
        WHERE k.message_id = p.message_id), '{}'::jsonb)::jsonb AS counts
FROM chat.anonymous_polls p
WHERE p.voters IS NOT NULL;
-- The polls someone voted on, not who: a question with votes is not
-- edited (polls.Unvoted). A vote counts whose voter an erasure removed,
-- open (erased) or closed (voters).
CREATE VIEW chat.voted_anonymous_polls WITH (security_barrier) AS
SELECT message_id FROM chat.poll_choices
UNION
SELECT message_id FROM chat.poll_voters
UNION
SELECT message_id FROM chat.anonymous_polls WHERE erased > 0 OR voters > 0;
GRANT SELECT ON chat.sealed_poll_tallies, chat.voted_anonymous_polls TO aiyori_app, aiyori_work;
