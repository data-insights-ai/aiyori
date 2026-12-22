-- An import that did not work out is queued again when somebody asks for
-- its meeting again, with the key they ask with. The release before only
-- inserts the key.

-- +goose Up
SET LOCAL lock_timeout = '5s';
GRANT UPDATE (key_id) ON meetings.imports TO aiyori_app;
