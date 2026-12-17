-- A workflow's own autonomy (docs/adr/0037-workflows.md, "Autonomy"): act
-- follows its channel's, propose makes its entries proposals wherever it
-- runs. The release before reads none of it and only proposes.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE workflows.workflows ADD COLUMN autonomy text NOT NULL DEFAULT 'act';
ALTER TABLE workflows.workflows ADD CONSTRAINT workflows_autonomy CHECK (autonomy IN ('act', 'propose')) NOT VALID;
GRANT UPDATE (autonomy) ON workflows.workflows TO aiyori_app;
