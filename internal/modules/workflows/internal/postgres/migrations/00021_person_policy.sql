-- The policy's part on people's own workflows (docs/adr/0037-workflows.md,
-- "Who creates, sees and runs"): whether people keep workflows of their
-- own, and how many each. The release before neither reads nor writes
-- them: its first policy takes the defaults, its later ones keep what is
-- stored. The check comes NOT VALID, so the lock is short; 00022
-- validates it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.policy
    ADD COLUMN person_workflows boolean NOT NULL DEFAULT true,
    ADD COLUMN workflows_per_person integer NOT NULL DEFAULT 50,
    ADD CONSTRAINT policy_workflows_per_person_check CHECK (workflows_per_person >= 1) NOT VALID;
GRANT UPDATE (person_workflows, workflows_per_person) ON workflows.policy TO aiyori_app;
