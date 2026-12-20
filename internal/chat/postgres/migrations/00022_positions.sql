-- A conversation's position (ADR 0032): every change of it takes the next
-- number of chat.channel_heads in its own transaction, as late as it can,
-- so the row lock lasts to the commit, numbers are in commit order and a
-- reader never sees a gap. chat.channel_changes names what each number
-- changed, identifiers only and nobody's name, so an erasure and a legal
-- hold have nothing in it. A message keeps the number it was posted at
-- and a member the number they have read to.
-- - last_msg_seq is the newest number that can be unread to someone (a
--   message shown in the channel, a closed answer, an import), so "unread"
--   is last_msg_seq > members.read_seq without reading a message;
--   last_broadcast_seq the same for a mention of the whole channel, and
--   last_meta_seq for a change of its name, settings or members, which
--   changes its entry in a list of conversations. Only these three are
--   told to who does not look at the conversation.
-- - prev_msg_seq is last_msg_seq before it last moved: an author who had
--   read to there has, with their own message, read to it.
-- - xid is the transaction of the head's last change, by which sync finds
--   the conversations that changed since a cursor (00024).
-- The changes are complete from the oldest one kept: what was before the
-- table, or was pruned, is not in it, and a reader that asks from before
-- sees that its first change is not the next one (ChannelChangesSince).
-- The head has no index besides its key and room on its pages, so the
-- update of every change stays a heap-only one. The work role posts and
-- updates assistants' answers (docs/explanation/assistants.md#who-pays), each a change of its
-- conversation, so it advances a head, which reads it, and writes the
-- change as the api does; it reads no change.
-- The release before neither reads nor writes any of this: a message it
-- posts has no number (numbered is false) and moves no head, and is told
-- as before. The list of conversations counts such a message as unread
-- by its id (ChannelsOfUser), through the index 00023 adds.
-- 00023 fills the numbers of what there is, apart from this one, so the
-- table locks that adding the columns takes last milliseconds; they wait
-- at most a few seconds behind a running query and otherwise fail
-- without a change, and the deploy stops before the new release starts.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE chat.channel_heads (
    channel_id         uuid PRIMARY KEY REFERENCES chat.channels (id) ON DELETE CASCADE,
    seq                bigint NOT NULL DEFAULT 0,
    last_msg_seq       bigint NOT NULL DEFAULT 0,
    last_broadcast_seq bigint NOT NULL DEFAULT 0,
    last_meta_seq      bigint NOT NULL DEFAULT 0,
    prev_msg_seq       bigint NOT NULL DEFAULT 0,
    xid                xid8 NOT NULL DEFAULT pg_current_xact_id()
) WITH (fillfactor = 70);
GRANT SELECT, INSERT, UPDATE (seq, last_msg_seq, last_broadcast_seq, last_meta_seq, prev_msg_seq, xid) ON chat.channel_heads TO aiyori_app;
GRANT SELECT, INSERT, UPDATE (seq, last_msg_seq, last_broadcast_seq, last_meta_seq, prev_msg_seq, xid) ON chat.channel_heads TO aiyori_work;

CREATE TABLE chat.channel_changes (
    channel_id     uuid NOT NULL REFERENCES chat.channels (id) ON DELETE CASCADE,
    seq            bigint NOT NULL,
    kind           text NOT NULL CHECK (length(kind) BETWEEN 1 AND 64),
    message_id     uuid,
    thread_root_id uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (channel_id, seq)
);
-- For the prune of what is older than the changes are kept.
CREATE INDEX channel_changes_created ON chat.channel_changes (created_at);
GRANT SELECT, INSERT, DELETE ON chat.channel_changes TO aiyori_app;
GRANT INSERT ON chat.channel_changes TO aiyori_work;

ALTER TABLE chat.messages ADD COLUMN seq bigint;
-- Whether the message takes a position: this release inserts true, the
-- release before, which does not know the column, false. It is set once,
-- at the insert, so the index over the messages without (00023) costs
-- the update that gives a message its position nothing: seq is in no
-- index, and that update stays a heap-only one.
ALTER TABLE chat.messages ADD COLUMN numbered boolean NOT NULL DEFAULT false;
GRANT UPDATE (seq) ON chat.messages TO aiyori_app;
GRANT UPDATE (seq) ON chat.messages TO aiyori_work;

ALTER TABLE chat.members ADD COLUMN read_seq bigint NOT NULL DEFAULT 0;
GRANT UPDATE (read_seq) ON chat.members TO aiyori_app;
