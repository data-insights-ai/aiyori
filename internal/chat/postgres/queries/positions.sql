-- name: AdvanceChannel :one
-- Takes the conversation's next positions, one or as many as changes are
-- told together, and returns the last (ADR 0032). The head's row stays
-- locked to the commit, so positions are in commit order; news moves what
-- can be unread, broadcast what mentions the whole channel, meta what
-- its entry in a list shows. prev_msg_seq is what could be unread before
-- this change.
INSERT INTO chat.channel_heads AS h (channel_id, seq, last_msg_seq, last_broadcast_seq, last_meta_seq)
VALUES (sqlc.arg(channel_id), sqlc.arg(steps)::bigint,
    CASE WHEN sqlc.arg(news)::boolean THEN sqlc.arg(steps)::bigint ELSE 0 END,
    CASE WHEN sqlc.arg(broadcast)::boolean THEN sqlc.arg(steps)::bigint ELSE 0 END,
    CASE WHEN sqlc.arg(meta)::boolean THEN sqlc.arg(steps)::bigint ELSE 0 END)
ON CONFLICT (channel_id) DO UPDATE SET
    seq = h.seq + sqlc.arg(steps)::bigint,
    prev_msg_seq = CASE WHEN sqlc.arg(news)::boolean THEN h.last_msg_seq ELSE h.prev_msg_seq END,
    last_msg_seq = CASE WHEN sqlc.arg(news)::boolean THEN h.seq + sqlc.arg(steps)::bigint ELSE h.last_msg_seq END,
    last_broadcast_seq = CASE WHEN sqlc.arg(broadcast)::boolean THEN h.seq + sqlc.arg(steps)::bigint ELSE h.last_broadcast_seq END,
    last_meta_seq = CASE WHEN sqlc.arg(meta)::boolean THEN h.seq + sqlc.arg(steps)::bigint ELSE h.last_meta_seq END,
    xid = pg_current_xact_id()
RETURNING h.seq, h.prev_msg_seq, h.last_msg_seq, h.last_broadcast_seq, h.last_meta_seq, h.large, h.large_since;

-- name: LockMember :exec
-- Locks a member's row to the end of the transaction, before the
-- conversation's head is taken: a post moves its author's read position
-- after it took its position, and a removal or an erasure holds the
-- member's row before it takes the head. NO KEY: the row's key does not
-- change, so a member's groups, which reference it, go on being added.
SELECT 1 FROM chat.members WHERE channel_id = $1 AND user_id = $2 FOR NO KEY UPDATE;

-- name: ReadOwnMessage :exec
-- An author who had read everything that could be unread before their
-- message has read to it: their own message is nothing unread to them.
-- The post holds the row already (LockMember), so this never waits with
-- the head taken.
UPDATE chat.members SET read_seq = sqlc.arg(seq)
WHERE channel_id = $1 AND user_id = $2 AND read_seq >= sqlc.arg(read_before)::bigint AND read_seq < sqlc.arg(seq);
-- name: InsertChannelChange :exec
INSERT INTO chat.channel_changes (channel_id, seq, kind, message_id, thread_root_id)
VALUES ($1, $2, $3, sqlc.narg(message_id), sqlc.narg(thread_root_id));

-- name: SetMessageSeq :exec
-- The position a message was posted at; set once.
UPDATE chat.messages SET seq = sqlc.arg(seq)::bigint WHERE id = $1 AND seq IS NULL;

-- name: ChannelChangesSince :many
-- A conversation's position and what changed after a position, oldest
-- first, in one statement and so one snapshot: a prune in between cannot
-- hide a gap, and the position is never behind the last change. One row
-- without a change when nothing came after; no row before the
-- conversation's first change.
SELECT h.seq AS head, coalesce(c.seq, 0)::bigint AS seq, coalesce(c.kind, '')::text AS kind, c.message_id, c.thread_root_id
FROM chat.channel_heads h LEFT JOIN LATERAL (
    SELECT x.seq, x.kind, x.message_id, x.thread_root_id FROM chat.channel_changes x
    WHERE x.channel_id = h.channel_id AND x.seq > sqlc.arg(since)
    ORDER BY x.seq LIMIT sqlc.arg(max_rows)) c ON true
WHERE h.channel_id = $1
ORDER BY c.seq;

-- name: InsertUserChange :exec
-- What chat tells a person on their own topic, kept for sync.
INSERT INTO chat.user_changes (user_id, kind, channel_id, message_id, thread_root_id)
VALUES ($1, $2, sqlc.narg(channel_id), sqlc.narg(message_id), sqlc.narg(thread_root_id));

-- name: SyncPoint :one
-- This database's name and the oldest transaction still running: the
-- cursor of what is read after it (00024). The name is the epoch row
-- with the cluster's identifier, which a restore into another cluster
-- changes, where the transaction numbers start anew.
SELECT e.epoch, (SELECT s.system_identifier FROM pg_control_system() s)::text AS cluster,
    pg_snapshot_xmin(pg_current_snapshot())::text AS xmin
FROM chat.sync_epoch e;

-- name: HeadsSince :many
-- The positions of a person's conversations whose head a transaction at
-- or after the cursor moved, with the position the person has read to;
-- reach, when set, limits them (a key limited to channels). By the
-- person's memberships and each head's key.
SELECT h.channel_id, h.seq, h.last_msg_seq, h.last_broadcast_seq, h.last_meta_seq, m.read_seq
FROM chat.members m JOIN chat.channel_heads h ON h.channel_id = m.channel_id
WHERE m.user_id = $1 AND h.xid >= sqlc.arg(since)::text::xid8
    AND (sqlc.narg(reach)::uuid[] IS NULL OR h.channel_id = ANY(sqlc.narg(reach)::uuid[]))
ORDER BY h.channel_id;

-- name: AdvanceThread :exec
-- Gives a thread the position its news took: a reply, or an answer in it
-- that closed (00028). After the head, whose lock orders the positions,
-- so it only moves forward.
INSERT INTO chat.thread_heads AS t (root_id, channel_id, seq) VALUES (sqlc.arg(root_id), sqlc.arg(channel_id), sqlc.arg(seq))
ON CONFLICT (root_id) DO UPDATE SET seq = excluded.seq, xid = pg_current_xact_id()
WHERE t.seq < excluded.seq;

-- name: ThreadsSince :many
-- The positions of the threads a person follows, in conversations they are
-- a member of, whose news a transaction at or after the cursor positioned;
-- reach, when set, limits them (a key limited to channels). By the
-- person's rows of thread_reads and each first message's key, as the
-- relay tells a thread's followers who are members.
SELECT m.channel_id, t.root_id, h.seq
FROM chat.thread_reads t
JOIN chat.thread_heads h ON h.root_id = t.root_id
JOIN chat.messages m ON m.id = t.root_id AND m.channel_id = h.channel_id
JOIN chat.members x ON x.channel_id = m.channel_id AND x.user_id = t.user_id
WHERE t.user_id = $1 AND t.following AND h.xid >= sqlc.arg(since)::text::xid8
    AND (sqlc.narg(reach)::uuid[] IS NULL OR m.channel_id = ANY(sqlc.narg(reach)::uuid[]))
ORDER BY t.root_id;

-- name: UserChangesSince :many
SELECT kind, channel_id, message_id, thread_root_id FROM chat.user_changes
WHERE user_id = $1 AND xid >= sqlc.arg(since)::text::xid8
ORDER BY id LIMIT sqlc.arg(max_rows);

-- name: PruneUserChanges :execrows
-- A batch of the changes older than they are kept.
DELETE FROM chat.user_changes WHERE id IN (
    SELECT u.id FROM chat.user_changes u WHERE u.created_at < $1 LIMIT sqlc.arg(batch));

-- name: PruneChannelChanges :execrows
-- A batch of the changes older than they are kept. It touches no head,
-- so no post waits for it: a reader sees from the changes themselves
-- where they begin (ChannelChangesSince).
DELETE FROM chat.channel_changes WHERE (channel_id, seq) IN (
    SELECT x.channel_id, x.seq FROM chat.channel_changes x WHERE x.created_at < $1 LIMIT sqlc.arg(batch));

-- name: DeleteUserChangesOf :exec
DELETE FROM chat.user_changes WHERE user_id = $1;

-- name: TakenTurns :one
-- The conversations this transaction took a position of, in the order of
-- their ids, comma-separated; empty for none. Positioning refuses a
-- transaction that takes a new one out of that order, which could wait
-- for one that takes them in order. The note is the transaction's own (a
-- local setting) and ends with it.
SELECT coalesce(current_setting('chat.positioned', true), '')::text;

-- name: TakeTurn :exec
SELECT set_config('chat.positioned', sqlc.arg(taken)::text, true);

-- name: MemberIDsOfChannel :many
-- Who is in a conversation, their ids alone: whom the relay tells how it
-- stands.
SELECT user_id FROM chat.members WHERE channel_id = $1;

-- name: SizeChannel :one
-- Sets whether a conversation is large after a member came or went: from
-- large_from members it is, below small_below it is not, in between it
-- stays what it was. The members are counted no further than large_from,
-- in the order of the primary key: without it the generic plan reads the
-- members of every conversation until it found as many of this one.
-- It runs with the head locked (AdvanceChannel), so two members at once
-- count one after the other.
UPDATE chat.channel_heads h SET
    large = CASE WHEN n.members >= sqlc.arg(large_from)::int THEN true
                 WHEN n.members < sqlc.arg(small_below)::int THEN false ELSE h.large END,
    large_since = CASE WHEN n.members >= sqlc.arg(large_from)::int AND NOT h.large THEN now() ELSE h.large_since END
FROM (SELECT count(*)::int AS members FROM (
        SELECT 1 FROM chat.members m WHERE m.channel_id = sqlc.arg(channel_id)
        ORDER BY m.user_id LIMIT sqlc.arg(large_from)::int) counted) n
WHERE h.channel_id = sqlc.arg(channel_id)
RETURNING h.large, h.large_since;

-- name: HeadTopicsOf :many
-- The conversations whose head topic a connection of a person follows:
-- the person's large ones, those read most recently first; or, for a key
-- limited to channels (reach), those of its channels the person is in,
-- whatever their size. By the person's memberships.
SELECT m.channel_id FROM chat.members m LEFT JOIN chat.channel_heads h ON h.channel_id = m.channel_id
WHERE m.user_id = $1
    AND CASE WHEN sqlc.narg(reach)::uuid[] IS NULL THEN coalesce(h.large, false)
             ELSE m.channel_id = ANY(sqlc.narg(reach)::uuid[]) END
ORDER BY m.read_at DESC NULLS LAST, m.channel_id
LIMIT sqlc.arg(most);

-- name: ChannelIsLarge :one
-- Whether a conversation is large (SizeChannel); one that never changed
-- has no head and is not.
SELECT COALESCE((SELECT h.large FROM chat.channel_heads h WHERE h.channel_id = $1), false)::boolean;
