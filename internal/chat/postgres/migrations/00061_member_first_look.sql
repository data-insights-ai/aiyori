-- first_look says the member joined since channels show new members their
-- document first (getChannel, firstLook), which they do until read_at is
-- set. NULL is a member from before this migration, who is no new one:
-- the default comes in a statement of its own, because a column added
-- with one would give it to them too. The release before never names the
-- column, so it runs on this schema, and who joins under it is new.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.members ADD COLUMN first_look boolean;
ALTER TABLE chat.members ALTER COLUMN first_look SET DEFAULT true;
