-- An answer whose run read the asking person's own calendar, Drive or
-- mail in a conversation others read is held for them (docs/explanation/assistants.md#who-pays; chat's
-- answer_held_for): its finished text waits here, the work role's to
-- write once (no UPDATE, no DELETE), and reaches the conversation only
-- when the person posts it, as the api checks against the text they saw.
-- decision is what they chose: posted, or private, which keeps the text
-- theirs alone. A preview goes with its run's grant (prune, erasure).
--
-- Follow-ups and tasks run with the asking person's module tools too.
-- The api grants such a wake only from what it can trust: a task an
-- assistant's run set names that run (set_by_run), whose grant the api
-- wrote for the same person and assistant; a task the person set
-- through the API is marked person_set, which the work role may not
-- write (its INSERT is by column from now on). woken marks a wake's
-- grant, which has no asking message. The release before writes none of
-- the new columns and inserts tasks by the same columns.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE assistant.answer_previews (
    reply_id   uuid PRIMARY KEY,
    text       text NOT NULL CHECK (length(text) BETWEEN 1 AND 40000),
    created_at timestamptz NOT NULL,
    decision   text CHECK (decision IN ('posted', 'private')),
    decided_at timestamptz,
    CHECK ((decision IS NULL) = (decided_at IS NULL))
);
CREATE INDEX answer_previews_created_at ON assistant.answer_previews (created_at);
GRANT SELECT, DELETE, UPDATE (decision, decided_at) ON assistant.answer_previews TO aiyori_app;
GRANT SELECT, INSERT (reply_id, text, created_at) ON assistant.answer_previews TO aiyori_work;

ALTER TABLE assistant.run_tool_grants ADD COLUMN woken boolean NOT NULL DEFAULT false;

ALTER TABLE assistant.tasks ADD COLUMN set_by_run uuid, ADD COLUMN person_set boolean NOT NULL DEFAULT false;
-- Retention keeps a grant while a task it set waits (ForgetToolGrantsBefore).
CREATE INDEX tasks_set_by_run ON assistant.tasks (set_by_run) WHERE set_by_run IS NOT NULL;
REVOKE INSERT ON assistant.tasks FROM aiyori_work;
GRANT INSERT (id, kind, assistant_id, user_id, channel_id, thread_root_id, asked, instruction, depth, run_at, repeat, time_zone,
    reply_id, server_id, tool, remote_id, status, created_at, agent_depth, guests, key_id, set_by_run)
    ON assistant.tasks TO aiyori_work;
