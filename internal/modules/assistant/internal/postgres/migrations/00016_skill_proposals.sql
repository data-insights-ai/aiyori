-- Skill proposals (docs/explanation/agent-tools.md): an assistant proposes a change to a skill
-- its run reads (skill_id, made on the files of base_digest) or a new
-- skill of a scope (skill_id NULL), with a short reason. Nothing of it is
-- used: a person who may write the skill accepts it, which writes the
-- skill through the skills' own path, or rejects it; either deletes the
-- proposal and its files. The work role, whose runs propose, inserts
-- them; the api lists, decides, exports and erases them. recipients are
-- the people told of it (notify), whose notifications its end settles.
-- The release before reads neither table.

-- +goose Up
CREATE TABLE assistant.skill_proposals (
    id           uuid PRIMARY KEY,
    skill_id     uuid REFERENCES assistant.skills (id) ON DELETE CASCADE,
    scope        text NOT NULL CHECK (scope IN ('organization', 'channel', 'person', 'assistant')),
    -- The channel, person or assistant; NULL for the organization.
    owner_id     uuid CHECK ((scope = 'organization') = (owner_id IS NULL)),
    name         text NOT NULL CHECK (length(name) <= 64 AND name ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    base_digest  text CHECK (base_digest ~ '^sha256:[0-9a-f]{64}$'),
    digest       text NOT NULL CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
    size         bigint NOT NULL CHECK (size >= 0),
    reason       text NOT NULL CHECK (length(reason) BETWEEN 1 AND 500),
    assistant_id uuid NOT NULL,
    requested_by uuid,
    run_id       uuid NOT NULL,
    recipients   uuid[] NOT NULL CHECK (cardinality(recipients) <= 1000),
    created_at   timestamptz NOT NULL,
    CHECK ((skill_id IS NULL) = (base_digest IS NULL))
);
CREATE INDEX skill_proposals_skill ON assistant.skill_proposals (skill_id) WHERE skill_id IS NOT NULL;
CREATE INDEX skill_proposals_target ON assistant.skill_proposals (scope, owner_id) WHERE skill_id IS NULL;
CREATE INDEX skill_proposals_requested_by ON assistant.skill_proposals (requested_by) WHERE requested_by IS NOT NULL;
-- The proposals a person was told of, which they decide (listSkillProposals).
CREATE INDEX skill_proposals_recipients ON assistant.skill_proposals USING gin (recipients);
GRANT SELECT, DELETE ON assistant.skill_proposals TO aiyori_app;
GRANT SELECT (id, skill_id, scope, owner_id),
    INSERT (id, skill_id, scope, owner_id, name, base_digest, digest, size, reason, assistant_id, requested_by, run_id, recipients, created_at)
    ON assistant.skill_proposals TO aiyori_work;

CREATE TABLE assistant.skill_proposal_files (
    proposal_id uuid NOT NULL REFERENCES assistant.skill_proposals (id) ON DELETE CASCADE,
    path        text NOT NULL CHECK (length(path) BETWEEN 1 AND 255),
    content     bytea NOT NULL,
    PRIMARY KEY (proposal_id, path)
);
GRANT SELECT, DELETE ON assistant.skill_proposal_files TO aiyori_app;
GRANT INSERT ON assistant.skill_proposal_files TO aiyori_work;
