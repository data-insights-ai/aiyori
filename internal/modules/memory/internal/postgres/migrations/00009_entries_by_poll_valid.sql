-- Validates the check 00008 widened NOT VALID.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE memory.entries VALIDATE CONSTRAINT entries_by_kind;
