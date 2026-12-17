-- Validates the check 00005 widened NOT VALID; every row met the narrower
-- one before.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE memory.entries VALIDATE CONSTRAINT entries_confirmed;
