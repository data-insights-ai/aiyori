-- An upload a scheduled message holds waits for that message: the purge
-- counts its age from kept_until, the message's send time, when that is
-- later than its upload (files.Service.KeepUploads). Nullable: an upload
-- the release before wrote has none, and that release's purge ignores the
-- column, so after a rollback such an upload ages from its upload again.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.attachments ADD COLUMN kept_until timestamptz;
GRANT UPDATE (kept_until) ON chat.attachments TO aiyori_app;
