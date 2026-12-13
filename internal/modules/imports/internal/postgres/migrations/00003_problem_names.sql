-- contract: v0.1.0 a run no longer keeps its archive's custom emoji names, since a reaction keeps any custom emoji's name, so the column emoji goes; the release before writes it and fails on this schema, so a rollback restores the database too
-- A problem names what it is about where its reason has one, such as
-- the mention an import left as text (unresolvedMention); one line may
-- leave several.

-- +goose Up
ALTER TABLE imports.runs DROP COLUMN emoji;
ALTER TABLE imports.problems ADD COLUMN name text NOT NULL DEFAULT '';
ALTER TABLE imports.problems DROP CONSTRAINT problems_pkey;
ALTER TABLE imports.problems ADD PRIMARY KEY (run_id, line, reason, name);
