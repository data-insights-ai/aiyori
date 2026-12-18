-- The ballot check 00053 widened holds for every poll.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.polls VALIDATE CONSTRAINT polls_ballot_check;
