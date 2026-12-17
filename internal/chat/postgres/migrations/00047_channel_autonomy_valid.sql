-- Validates the check 00046 added NOT VALID; every row is NULL before.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.channels VALIDATE CONSTRAINT channels_autonomy;
