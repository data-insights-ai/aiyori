-- The api writes events into the outbox in the transaction of a change and
-- its relay claims, marks and cleans them up; the work role writes events
-- in the transaction of a change (an answer's text, its closing, a
-- notification request). inbox_entries stays unused.

-- +goose Up
GRANT SELECT, INSERT, UPDATE, DELETE ON outbox.outbox_entries TO aiyori_app;
GRANT USAGE ON SCHEMA outbox TO aiyori_work;
GRANT INSERT ON outbox.outbox_entries TO aiyori_work;
