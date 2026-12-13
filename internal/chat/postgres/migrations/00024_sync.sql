-- What changed for one person since a cursor (ADR 0032, sync). A person
-- has no counter of their own: its row would be locked for every
-- recipient in the writer's transaction. Instead every row says which
-- transaction wrote it (xid), and a cursor is the oldest transaction that
-- was still running when the cursor was given: every older one has
-- committed or is gone, so reading "xid >= cursor" misses nothing, and
-- repeats at most what a long transaction held back.
-- - chat.user_changes is what chat told the person on their own topic
--   (a mention, a membership, a read position, their sidebar, a saved
--   message), identifiers only, kept 30 days and deleted with the
--   account (ErasePersonal). The conversations that changed are found
--   from the heads (00022), not written here: a message of a
--   conversation of 100,000 writes no row per member.
-- - chat.sync_epoch names this database: a cursor of another one, as
--   after a restore from a dump into a new cluster, whose transaction
--   numbers start anew, is refused and the client loads its state anew.
-- The work role tells people an assistant's answer mentions (00015), so
-- it writes changes too; it reads none. The release before neither reads
-- nor writes these tables.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE chat.user_changes (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id        uuid NOT NULL,
    xid            xid8 NOT NULL DEFAULT pg_current_xact_id(),
    kind           text NOT NULL CHECK (length(kind) BETWEEN 1 AND 64),
    channel_id     uuid,
    message_id     uuid,
    thread_root_id uuid,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX user_changes_user ON chat.user_changes (user_id, xid);
CREATE INDEX user_changes_created ON chat.user_changes (created_at);
GRANT SELECT, INSERT, DELETE ON chat.user_changes TO aiyori_app;
GRANT INSERT ON chat.user_changes TO aiyori_work;

-- The epoch is this row together with the cluster's system identifier
-- (SyncPoint): a dump restored into another cluster brings the row back
-- but not the cluster, and a physical copy keeps both, with the
-- transaction numbers.
CREATE TABLE chat.sync_epoch (
    one   boolean PRIMARY KEY DEFAULT true CHECK (one),
    epoch uuid NOT NULL DEFAULT gen_random_uuid()
);
INSERT INTO chat.sync_epoch DEFAULT VALUES;
GRANT SELECT ON chat.sync_epoch TO aiyori_app;
