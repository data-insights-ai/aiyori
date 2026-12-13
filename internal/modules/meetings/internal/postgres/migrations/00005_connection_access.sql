-- What a person's connection holds besides calls (V2-4): the accesses its
-- grant includes, asked for when first used (calendar, calendarDetails),
-- and whether the person lets their assistant read their events' details
-- or only their free and busy times. Rows from before hold calls alone.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE meetings.connections
    ADD COLUMN access text[] NOT NULL DEFAULT '{}',
    ADD COLUMN calendar_details boolean NOT NULL DEFAULT false;
GRANT UPDATE (access, calendar_details) ON meetings.connections TO aiyori_app;
