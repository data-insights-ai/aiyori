-- contract: v0.2.0 every message takes its position when it is posted, and v0.2.0 neither reads nor writes numbered, which told the messages v0.1.29 posted while v0.1.30 rolled out; those keep no position, and the list of conversations no longer counts them unread by their id. v0.1.35 reads numbered with every message and writes it with every post: on this schema its replicas fail to post, read and list messages until they stop, so the api and work stop before the deploy (deploy/OPERATIONS.md). A rollback to v0.1.35 restores the backup taken before the deploy
-- The index over those messages goes with the column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
DROP INDEX chat.messages_unnumbered;
ALTER TABLE chat.messages DROP COLUMN numbered;
