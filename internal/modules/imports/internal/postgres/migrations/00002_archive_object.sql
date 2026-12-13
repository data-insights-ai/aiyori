-- contract: v0.1.0 an archive is one object (imports/<id>/archive), read at any offset, instead of numbered parts, so the count of its parts becomes whether a run keeps it; the release before reads and writes chunks and fails on this schema, so a rollback restores the database too
-- A run's archive is one encrypted object, read at any offset (rho-kit's
-- storage.OpenReaderAt), no longer parts of 4 MiB. A run that kept its
-- archive in parts finds no object at its next step and fails as
-- archiveChanged; its old parts (imports/<id>/NNNNNN) stay in the blob
-- store, which nothing deletes.

-- +goose Up
ALTER TABLE imports.runs ADD COLUMN archived boolean NOT NULL DEFAULT false;
UPDATE imports.runs SET archived = chunks > 0;
DROP INDEX imports.runs_archives;
DROP INDEX imports.runs_one_archive;
ALTER TABLE imports.runs DROP COLUMN chunks;
CREATE INDEX runs_archives ON imports.runs (updated_at) WHERE archived OR state = 'uploading';
-- One import holds an archive at a time, so unfinished ones cannot fill
-- the blob store.
CREATE UNIQUE INDEX runs_one_archive ON imports.runs ((true)) WHERE archived OR state = 'uploading';
GRANT UPDATE (archived) ON imports.runs TO aiyori_app;
