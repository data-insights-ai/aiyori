-- The message that asked for a run, recorded with its tool grant by the
-- api (never the work role, which writes runs): its text bounds what a
-- mention's answer reads. NULL in a grant made before this; such a
-- mention's grant is refused, and grants expire within hours. The
-- table's grants (SELECT, INSERT for aiyori_app) cover the column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.run_tool_grants ADD COLUMN message_id uuid;
