-- The work role runs the daily walk that forgets what imports gave
-- messages that are gone (imports.forget_gone): it reads the records and
-- deletes those of such messages, nothing else of the schema.

-- +goose Up
GRANT USAGE ON SCHEMA imports TO aiyori_work;
GRANT SELECT, DELETE ON imports.given TO aiyori_work;
