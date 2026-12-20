-- contract: v0.5.0 the unique (channel_id, name) of every workflow becomes the partial unique index workflows_channel_name of the rows without a person that are not deleted, which are all the rows v0.5.0-rc.1 reads and writes; it refuses a taken name by the error code alone (no ON CONFLICT names it), so it runs on this schema. After a rollback it lists a workflow deleted under a legal hold as a disabled one, until the hold ends and a later release purges it
-- widens: workflows_scope_check takes person, a person's own workflows
-- widens: workflows_workspace_label also places a person's own workflow, by person_id
-- A person's workflows (docs/adr/0037-workflows.md, "Who creates, sees
-- and runs"): every account keeps its own, which only it sees and which
-- act as it. Such a workflow has no channel (channel_id is the zero uuid,
-- as a workspace workflow's) and no label: person_id names its person,
-- and owner_id stays NULL. The release before wants an owner for all
-- that runs and reads channel zero as a channel no one reads, so it
-- neither lists, triggers nor fires one. Names are unique per channel
-- (the workspace's in channel zero) and per person.
--
-- deleted_at: a workflow deleted while a legal hold keeps some of its runs
-- (ADR 0023) stays as a row no reader sees, with those runs, until no
-- hold keeps them; the retention sweep then deletes it.
--
-- runs.person_id: a person's workflow's run belongs to its person, not to
-- a channel (channel_id is the zero uuid), and its changes go to the
-- person's topic. NULL for every other run, and the release before
-- neither reads nor writes it.
--
-- The checks come NOT VALID, so the lock is short; 00020 validates them.
-- The indexes are built in the transaction: the table holds a few
-- thousand rows at most (the policy's limits).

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
        AND (scope = 'channel' OR channel_id = '00000000-0000-0000-0000-000000000000')
    ) NOT VALID;

CREATE UNIQUE INDEX workflows_channel_name ON workflows.workflows (channel_id, name)
    WHERE person_id IS NULL AND deleted_at IS NULL;
CREATE UNIQUE INDEX workflows_person_name ON workflows.workflows (person_id, name)
    WHERE person_id IS NOT NULL AND deleted_at IS NULL;
ALTER TABLE workflows.workflows DROP CONSTRAINT workflows_channel_id_name_key;

ALTER TABLE workflows.runs ADD COLUMN person_id uuid;

-- Whether a legal hold keeps a run (ADR 0023): its channel is held, a
-- custodian started it, owns it (a person's own workflow's) or is named
-- in its data, or, for a person's own workflow's run, which has no
-- channel, it acted in a held channel: one its version names as a place,
-- or one its data holds. Every removal of runs asks it, under chat.holds
-- shared, with the holds read in the same transaction.
CREATE FUNCTION workflows.run_held(r workflows.runs, held_channels uuid[], custodians uuid[]) RETURNS boolean
LANGUAGE sql STABLE AS $$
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
