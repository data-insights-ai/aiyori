-- A workspace workflow whose command works in every channel
-- (docs/adr/0037-workflows.md: a slash command the upgrade copies) needs
-- no label: it is in no channel by one. The check let a workspace
-- workflow be only one with a label; now a label still belongs to a
-- workspace workflow alone. The release before reads a workspace
-- workflow without a label as one its label brings nowhere, so it runs
-- nowhere. The wider check comes NOT VALID, so the lock is short; 00029
-- validates it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
-- widens: workflows_workspace_label takes a workspace workflow without a label
ALTER TABLE workflows.workflows DROP CONSTRAINT workflows_workspace_label,
    ADD CONSTRAINT workflows_workspace_label CHECK (
        (scope = 'workspace' OR label_id IS NULL)
        AND (scope = 'person') = (person_id IS NOT NULL)
        AND (scope = 'channel' OR owner_id IS NULL)
        AND (scope <> 'workspace' OR channel_id = '00000000-0000-0000-0000-000000000000')
        AND (scope <> 'person' OR channel_id = person_id)
    ) NOT VALID;
