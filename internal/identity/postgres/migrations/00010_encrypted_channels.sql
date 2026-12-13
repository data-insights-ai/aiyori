-- Whether members may create end-to-end encrypted channels
-- (docs/adr/0006-end-to-end-encryption.md); off until an admin turns it
-- on. The release before neither reads nor writes it, and a row it writes
-- keeps the default. Adding the column waits at most a few seconds for
-- the table's lock behind a running query; on a timeout the migration
-- changes nothing and fails, and running it again retries it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.workspace ADD COLUMN encrypted_channels boolean NOT NULL DEFAULT false;
