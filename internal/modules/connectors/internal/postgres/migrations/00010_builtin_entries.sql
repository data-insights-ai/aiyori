-- A built-in connector's catalog entry (its name, title, description and
-- accesses) comes from the module that provides it (connectors.Builtin),
-- which the api writes at its start, keeping the row's id, which the
-- connections reference, and an admin's settings. The rows 00003 and
-- 00004 wrote are where it starts. The release before reads the row only.

-- +goose Up
GRANT UPDATE (name, title, description, accesses) ON connectors.servers TO aiyori_app;
