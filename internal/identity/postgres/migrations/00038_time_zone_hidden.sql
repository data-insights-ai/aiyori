-- Whether a person keeps their time zone to themselves: their profile
-- then shows others none, while their own times still follow it. A row
-- the release before writes takes the default, shown, as it shows it;
-- that release reads nothing of the column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.profiles ADD COLUMN time_zone_hidden boolean NOT NULL DEFAULT false;
