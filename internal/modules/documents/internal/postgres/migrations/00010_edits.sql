-- What automation wrote into a document or suggests (edits.go): the mark
-- and the undo of an edit in effect, and the suggestions that wait for a
-- person. And a channel's document gets another message once its own is
-- gone (channeldocument.go).

-- +goose Up
SET LOCAL lock_timeout = '5s';

-- changes are the blocks each change takes away and those it puts there, in
-- the editor's form; range_froms and range_tos are where each stands, by
-- the editor's positions in the document's version. The service moves them
-- over the commits since; -1 is a place that is lost. edited_by, for_person
-- and accepted_by are NULL for nobody and once the account is erased. run_id
-- is an assistant's answer or a workflow's run, workflow_id and run_depth as
-- in commits. foreign_input names the URLs and mentions that made it a
-- suggestion. A rejected one keeps no text: its id alone, so that the same
-- edit sent again does not bring it back. A removed one is gone for everyone
-- but a legal hold, for whose export it stays until no hold covers the
-- document.
CREATE TABLE documents.edits (
    id            uuid PRIMARY KEY,
    document_id   uuid NOT NULL REFERENCES documents.documents (id) ON DELETE CASCADE,
    suggested     boolean NOT NULL,
    rejected      boolean NOT NULL DEFAULT false,
    removed       boolean NOT NULL DEFAULT false,
    version       integer NOT NULL CHECK (version >= 0),
    changes       text NOT NULL,
    range_froms   integer[] NOT NULL,
    range_tos     integer[] NOT NULL,
    edited_by     uuid,
    for_person    uuid,
    accepted_by   uuid,
    run_id        uuid,
    workflow_id   uuid,
    run_depth     integer,
    foreign_input text,
    created_at    timestamptz NOT NULL
);
CREATE INDEX edits_document ON documents.edits (document_id, created_at, id);
CREATE INDEX edits_waiting ON documents.edits (created_at, id) WHERE suggested AND NOT removed;
CREATE INDEX edits_edited_by ON documents.edits (edited_by);
CREATE INDEX edits_for_person ON documents.edits (for_person);
CREATE INDEX edits_accepted_by ON documents.edits (accepted_by);
GRANT SELECT, INSERT, DELETE,
    UPDATE (id, suggested, rejected, removed, version, changes, range_froms, range_tos, edited_by, for_person, accepted_by, foreign_input)
    ON documents.edits TO aiyori_app;

GRANT UPDATE (message_id) ON documents.documents TO aiyori_app;
