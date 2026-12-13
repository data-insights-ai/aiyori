-- contract: v0.1.30 the DROP INDEX removes only messages_unnumbered, which this migration builds right after: an earlier run that was interrupted leaves it invalid, and no release before v0.1.30 knows it, so a rollback loses nothing.
-- Fills the positions of 00022 for what there is, a conversation at a
-- time and each in a transaction of its own, so it holds only that
-- conversation's rows, for as long as numbering them takes, and the
-- release still serving goes on reading and writing. A lock it cannot
-- get within a few seconds fails the migration; running it again goes on
-- with the conversations that have no head yet.
-- The messages of a conversation are numbered in the order of their ids,
-- which is the order they were posted in, and its head starts at the last
-- of them. Nothing before was recorded as a change, so the changes are
-- complete only from there. A member has read to the newest numbered
-- message at or before their read position.
-- A message the release still serving posts meanwhile, and any it posts
-- until the new one has replaced it, takes no position and moves no head
-- (numbered stays false). The index below holds exactly those, so the
-- list of conversations finds one that is newer than a member's read
-- position at once and counts it by its id (ChannelsOfUser): such a
-- message, and a mention in it, is unread as before. It is built without
-- blocking writes, after the numbering, when it holds next to nothing. A
-- build that was interrupted leaves an invalid index behind, which the
-- drop before it removes, so running the migration again builds it anew.

-- +goose NO TRANSACTION
-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN
        SELECT ch.id FROM chat.channels ch
        WHERE NOT EXISTS (SELECT 1 FROM chat.channel_heads h WHERE h.channel_id = ch.id)
            AND EXISTS (SELECT 1 FROM chat.messages x WHERE x.channel_id = ch.id)
        ORDER BY ch.id
    LOOP
        SET LOCAL lock_timeout = '5s';

        UPDATE chat.messages m SET seq = r.n, numbered = true
        FROM (SELECT id, row_number() OVER (ORDER BY id) AS n FROM chat.messages WHERE channel_id = c.id) r
        WHERE m.id = r.id AND NOT m.numbered;

        INSERT INTO chat.channel_heads (channel_id, seq, last_msg_seq, prev_msg_seq, last_broadcast_seq)
        SELECT c.id, max(x.seq),
            coalesce(max(x.seq) FILTER (WHERE x.system IS NULL AND (x.thread_root_id IS NULL OR x.also_in_channel)), 0),
            coalesce(max(x.seq) FILTER (WHERE x.system IS NULL AND (x.thread_root_id IS NULL OR x.also_in_channel)), 0),
            coalesce(max(x.seq) FILTER (WHERE x.id IN (SELECT b.message_id FROM chat.broadcasts b WHERE b.channel_id = c.id)), 0)
        FROM chat.messages x WHERE x.channel_id = c.id AND x.seq IS NOT NULL
        HAVING max(x.seq) IS NOT NULL
        ON CONFLICT (channel_id) DO NOTHING;

        UPDATE chat.members m SET read_seq = coalesce((
            SELECT x.seq FROM chat.messages x
            WHERE x.channel_id = m.channel_id AND x.id <= m.last_read_id AND x.seq IS NOT NULL
            ORDER BY x.id DESC LIMIT 1), 0)
        WHERE m.channel_id = c.id AND m.last_read_id IS NOT NULL;

        COMMIT;
    END LOOP;
END
$$;
-- +goose StatementEnd

DROP INDEX CONCURRENTLY IF EXISTS chat.messages_unnumbered;

CREATE INDEX CONCURRENTLY messages_unnumbered ON chat.messages (channel_id, id) WHERE NOT numbered;
