-- widens: workflows_scope_check takes workspace, the admins' workflows
-- Workspace workflows (docs/adr/0037-workflows.md, "A label as a place"):
-- admins write them, their place is a label (label_id, chat's), and every
-- run belongs to one labeled channel. They have no channel of their own:
-- the release before reads channel_id as a uuid it may not be null for, so
-- a workspace workflow's is the zero uuid, which no channel has, and that
-- release neither lists, triggers nor fires one (its queries want an
-- owner, which a workspace workflow never has). The checks come NOT VALID,
-- so the lock is short; 00015 validates them.
--
-- channel_pauses: a workspace workflow paused in one channel only (a
-- billing refusal, its runs failing in a row there), until an admin
-- resumes it. A new table, which the release before neither reads nor
-- writes.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE workflows.workflows DROP CONSTRAINT workflows_scope_check,
    ADD CONSTRAINT workflows_scope_check CHECK (scope IN ('channel', 'workspace')) NOT VALID;
ALTER TABLE workflows.workflows ADD COLUMN label_id uuid;
ALTER TABLE workflows.workflows ADD CONSTRAINT workflows_workspace_label CHECK (
    (scope = 'workspace') = (label_id IS NOT NULL)
    AND (scope = 'channel' OR (channel_id = '00000000-0000-0000-0000-000000000000' AND owner_id IS NULL))
) NOT VALID;

CREATE TABLE workflows.channel_pauses (
    workflow_id uuid NOT NULL REFERENCES workflows.workflows (id) ON DELETE CASCADE,
    channel_id  uuid NOT NULL,
    reason      text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 40),
    paused_at   timestamptz NOT NULL,
    PRIMARY KEY (workflow_id, channel_id)
);
GRANT SELECT, INSERT, DELETE ON workflows.channel_pauses TO aiyori_app;
