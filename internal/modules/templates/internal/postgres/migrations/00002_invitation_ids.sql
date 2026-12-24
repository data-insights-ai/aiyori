-- The channel part's guest invitations (docs/explanation/templates.md): they
-- are issued last, once the applied template is stored, so the api writes
-- their ids into parts afterwards. An address is never stored.

-- +goose Up
SET LOCAL lock_timeout = '5s';
GRANT UPDATE (parts) ON templates.applied TO aiyori_app;
