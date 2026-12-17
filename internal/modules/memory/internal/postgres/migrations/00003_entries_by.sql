-- Who proposed an entry and whether it counts (docs/adr/0038-channel-
-- document-and-polls.md, "Autonomy"): by_kind and by_run name a person,
-- or an assistant's or a workflow's run; acting marks automation's entry
-- in a channel that acts, which counts while still proposed; foreign_input
-- names the URLs and mentions that made automation's entry a proposal and
-- where they came from. The release before reads none of them: rolled
-- back, an entry by automation shows as the proposal its state says.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE memory.entries ADD COLUMN by_kind text;
ALTER TABLE memory.entries ADD COLUMN by_run uuid;
ALTER TABLE memory.entries ADD COLUMN acting boolean NOT NULL DEFAULT false;
ALTER TABLE memory.entries ADD COLUMN foreign_input jsonb;
ALTER TABLE memory.entries ADD CONSTRAINT entries_by_kind CHECK (by_kind IN ('person', 'assistant', 'workflow')) NOT VALID;
