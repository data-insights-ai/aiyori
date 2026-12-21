-- widens: workflows_scope_check takes person, a person's own workflows
-- widens: workflows_workspace_label also places a person's own workflow, by person_id
-- A person's workflows (docs/adr/0037-workflows.md, "Who creates, sees
-- and runs"): every account keeps its own, which only it sees and which
-- act as it. Such a workflow has no channel and no label: person_id
-- names its person, owner_id stays NULL, and channel_id, never NULL,
-- holds the person too, an id no channel has. The release before asks
-- chat for a row's channel first, finds none, and so neither lists,
-- reads, changes, deletes, runs nor counts one. Not the zero uuid, the
-- workspace workflows', which it counts against the workspace's. Names
-- are unique per channel (the workspace's in channel zero) and per
-- person.
--
-- deleted_at: a workflow deleted while a legal hold keeps some of its runs
-- (ADR 0023) stays as a row no reader sees, with those runs, until no
-- hold keeps them; the retention sweep then deletes it.
--
-- runs.person_id: a person's workflow's run belongs to its person, not to
-- a channel, and its changes go to the person's topic; channel_id holds
-- the person as its workflow's does, one stand-in for both. NULL for
-- every other run, and the release before neither reads nor writes it.
--
-- The checks come NOT VALID, so the lock is short; 00022 validates them
-- and builds the per-person unique names without blocking a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE workflows.workflows ADD COLUMN person_id uuid, ADD COLUMN deleted_at timestamptz;
GRANT UPDATE (deleted_at) ON workflows.workflows TO aiyori_app;
GRANT DELETE ON workflows.runs TO aiyori_app;

ALTER TABLE workflows.workflows DROP CONSTRAINT workflows_scope_check,
    ADD CONSTRAINT workflows_scope_check CHECK (scope IN ('channel', 'workspace', 'person')) NOT VALID;
ALTER TABLE workflows.workflows DROP CONSTRAINT workflows_workspace_label,
    ADD CONSTRAINT workflows_workspace_label CHECK (
        (scope = 'workspace') = (label_id IS NOT NULL)
        AND (scope = 'person') = (person_id IS NOT NULL)
        AND (scope = 'channel' OR owner_id IS NULL)
        AND (scope <> 'workspace' OR channel_id = '00000000-0000-0000-0000-000000000000')
        AND (scope <> 'person' OR channel_id = person_id)
    ) NOT VALID;

ALTER TABLE workflows.runs ADD COLUMN person_id uuid;
ALTER TABLE workflows.runs ADD CONSTRAINT runs_person_channel CHECK (person_id IS NULL OR channel_id = person_id) NOT VALID;

-- Whether a legal hold keeps a run (ADR 0023): its channel is held, a
-- custodian started it, owns it (a person's own workflow's) or is named
-- in its data, or, for a person's own workflow's run, which has no
-- channel, it acted in a held channel: one its version names as a place,
-- or one its data holds. Every removal of runs asks it, under chat.holds
-- shared, with the holds read in the same transaction.
CREATE FUNCTION workflows.run_held(r workflows.runs, held_channels uuid[], custodians uuid[]) RETURNS boolean
LANGUAGE sql STABLE SET search_path = pg_catalog AS $$
    SELECT r.channel_id = ANY(held_channels)
        OR coalesce(r.started_by, '00000000-0000-0000-0000-000000000000') = ANY(custodians)
        OR coalesce(r.person_id, '00000000-0000-0000-0000-000000000000') = ANY(custodians)
        OR EXISTS (SELECT 1 FROM jsonb_each_text(r.data) d, unnest(custodians) c WHERE d.value = c::text)
        OR (r.person_id IS NOT NULL AND EXISTS (
            SELECT 1 FROM unnest(held_channels) h
            WHERE h::text IN (SELECT d.value FROM jsonb_each_text(r.data) d)
                OR h::text IN (SELECT p #>> '{}' FROM workflows.versions v, jsonb_path_query(v.definition, 'strict $.**.place') p
                    WHERE v.workflow_id = r.workflow_id AND v.version = r.version)))
$$;
REVOKE ALL ON FUNCTION workflows.run_held(workflows.runs, uuid[], uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION workflows.run_held(workflows.runs, uuid[], uuid[]) TO aiyori_app;
