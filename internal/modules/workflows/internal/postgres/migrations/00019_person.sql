-- widens: workflows_scope_check takes person, a person's own workflows
-- widens: workflows_workspace_label lets a person's workflow keep its person in channel_id
-- A person's workflows (docs/adr/0037-workflows.md, "Who creates, sees
-- and runs"): every account keeps its own, which only it sees and which
-- act as it. Such a workflow has no channel: channel_id holds its
-- person's id, so the unique name and the count of workflows hold per
-- person as they hold per channel, and owner_id stays NULL. The release
-- before reads channel_id as a channel no one reads and wants an owner
-- for everything that runs, so it neither lists, triggers nor fires one.
-- The checks come NOT VALID, so the lock is short; 00020 validates them.
--
-- runs.person_id: a person's workflow's run belongs to its person, not to
-- a channel (channel_id is the zero uuid), and its changes go to the
-- person's topic. NULL for every other run, and the release before
-- neither reads nor writes it.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE workflows.workflows DROP CONSTRAINT workflows_scope_check,
    ADD CONSTRAINT workflows_scope_check CHECK (scope IN ('channel', 'workspace', 'person')) NOT VALID;
ALTER TABLE workflows.workflows DROP CONSTRAINT workflows_workspace_label,
    ADD CONSTRAINT workflows_workspace_label CHECK (
        (scope = 'workspace') = (label_id IS NOT NULL)
        AND (scope = 'channel' OR owner_id IS NULL)
        AND (scope <> 'workspace' OR channel_id = '00000000-0000-0000-0000-000000000000')
    ) NOT VALID;

ALTER TABLE workflows.runs ADD COLUMN person_id uuid;
