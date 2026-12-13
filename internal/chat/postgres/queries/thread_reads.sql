-- name: FollowMentioned :exec
-- A mention makes its person follow the thread again, also after an
-- unfollow, and touches no read position: the work role, which records an
-- answer's mentions, may set following alone.
INSERT INTO chat.thread_reads (root_id, user_id) VALUES ($1, $2)
ON CONFLICT (root_id, user_id) DO UPDATE SET following = true, only_read = false;

-- name: FollowThread :exec
-- Following a thread again keeps the read position, unless a newer one is
-- given. refollow follows again one who unfollowed (a reply of theirs, a
-- mention); without it an unfollow sticks (the first message's author on
-- someone's reply).
INSERT INTO chat.thread_reads (root_id, user_id, last_read_id) VALUES ($1, $2, sqlc.narg(read_id))
ON CONFLICT (root_id, user_id) DO UPDATE SET
    last_read_id = CASE
        WHEN excluded.last_read_id IS NOT NULL
            AND (chat.thread_reads.last_read_id IS NULL OR chat.thread_reads.last_read_id < excluded.last_read_id)
        THEN excluded.last_read_id ELSE chat.thread_reads.last_read_id END,
    following = chat.thread_reads.following OR chat.thread_reads.only_read OR sqlc.arg(refollow)::boolean,
    only_read = false;

-- name: SetThreadFollowing :execrows
-- Follows or unfollows a thread by choice; 0 rows when it was so already.
-- A new row starts read up to the newest reply, so following a thread one
-- never read marks none of its old replies unread.
INSERT INTO chat.thread_reads (root_id, user_id, last_read_id, following)
VALUES ($1, $2, (SELECT r.id FROM chat.messages r WHERE r.thread_root_id = $1 ORDER BY r.id DESC LIMIT 1), sqlc.arg(following)::boolean)
ON CONFLICT (root_id, user_id) DO UPDATE SET following = excluded.following, only_read = false
WHERE chat.thread_reads.following <> excluded.following OR chat.thread_reads.only_read;

-- name: FollowsAmong :many
-- The rows of the person among the threads of those ids, followed or not.
SELECT root_id, following FROM chat.thread_reads
WHERE user_id = sqlc.arg(user_id) AND root_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: MarkThreadRead :execrows
-- Moves the read position forward only; marking the same reply again
-- records the time, as MarkRead. A reader without a row gets one, so web
-- push sees what they read (ThreadReadStates): following when they wrote
-- in the thread, as ThreadParticipants counts them already, else a row
-- only reading made (only_read), which following treats as none.
INSERT INTO chat.thread_reads (root_id, user_id, last_read_id, read_at, following, only_read)
SELECT sqlc.arg(root_id), sqlc.arg(user_id), sqlc.arg(read_id), sqlc.arg(read_at), w.wrote, NOT w.wrote
FROM (SELECT EXISTS (
    SELECT FROM chat.messages x
    WHERE (x.id = sqlc.arg(root_id) OR x.thread_root_id = sqlc.arg(root_id)) AND x.author_id = sqlc.arg(user_id)) AS wrote) w
ON CONFLICT (root_id, user_id) DO UPDATE SET last_read_id = excluded.last_read_id, read_at = excluded.read_at
WHERE chat.thread_reads.last_read_id IS NULL OR chat.thread_reads.last_read_id <= excluded.last_read_id;

-- name: ThreadsOfUser :many
-- The threads a person follows in conversations they may read, newest reply
-- first and older than the cursor, with the time of the newest reply not
-- deleted (none when every reply is, as the thread summaries count) and
-- the replies from others they have not read (counted up to 100; both for
-- the page's threads only); with unread_only only those with any. reach, when
-- set, keeps only threads in those channels (a key limited to channels);
-- roots, when set, only those threads.
-- It reads the person's rows newest reply first along their index
-- (thread_reads_followed, 00030) and stops after the page, so a page costs
-- the same however many threads they follow; a thread whose newest reply
-- is not past the read position has nothing unread, so the search for
-- unread replies runs only for the others. The optional conditions are
-- CASEs: written as "$n IS NULL OR …" the generic plan, which a
-- connection uses after five runs, expects almost no row to pass them,
-- sorts every followed thread instead of reading the index in order, and
-- the cost grows with them again.
WITH page AS (
    SELECT t.root_id, t.user_id, t.last_reply_id,
        coalesce(t.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid) AS read_id, t.read_at
    FROM chat.thread_reads t
    JOIN chat.messages m ON m.id = t.root_id
    JOIN chat.channels c ON c.id = m.channel_id
    WHERE t.user_id = sqlc.arg(user_id) AND t.following
        AND t.last_reply_id < sqlc.arg(before)::uuid
        AND CASE WHEN NOT sqlc.arg(unread_only)::boolean THEN true ELSE (
            (t.last_reply_id > coalesce(t.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
                OR EXISTS (SELECT 1 FROM chat.messages a WHERE a.thread_root_id = t.root_id AND a.answer_closed_at > t.read_at))
            AND EXISTS (
                SELECT 1 FROM chat.messages r
                WHERE r.thread_root_id = t.root_id AND r.author_id <> t.user_id AND r.deleted_at IS NULL
                    AND (r.id > coalesce(t.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
                        OR r.answer_closed_at > t.read_at))) END
        AND ((c.kind = 'public' AND sqlc.arg(public_reads)::boolean) OR EXISTS (
            SELECT 1 FROM chat.members x WHERE x.channel_id = c.id AND x.user_id = sqlc.arg(user_id)))
        AND CASE WHEN sqlc.narg(roots)::uuid[] IS NULL THEN true ELSE t.root_id = ANY(sqlc.narg(roots)::uuid[]) END
        AND CASE WHEN sqlc.narg(reach)::uuid[] IS NULL THEN true ELSE c.id = ANY(sqlc.narg(reach)::uuid[]) END
    ORDER BY t.last_reply_id DESC
    LIMIT sqlc.arg(row_limit)
)
SELECT sqlc.embed(m), p.last_reply_id::uuid AS last_reply_id, lr.created_at AS last_reply_at,
    coalesce((SELECT h.seq FROM chat.thread_heads h WHERE h.root_id = p.root_id), 0)::bigint AS thread_seq,
    (SELECT count(*) FROM (
        SELECT 1 FROM chat.messages r
        WHERE r.thread_root_id = p.root_id AND r.author_id <> p.user_id AND r.deleted_at IS NULL
            AND (r.id > p.read_id OR r.answer_closed_at > p.read_at)
        LIMIT 100) unread)::integer AS unread
FROM page p
JOIN chat.messages m ON m.id = p.root_id
LEFT JOIN chat.messages lr ON lr.id = (
    SELECT r.id FROM chat.messages r
    WHERE r.thread_root_id = p.root_id AND r.deleted_at IS NULL
    ORDER BY r.id DESC LIMIT 1)
ORDER BY p.last_reply_id DESC;

-- name: SetThreadRead :exec
-- Follows the thread with the read position as given, back too (marking
-- unread), also one who had unfollowed it; NULL when none of it is read.
INSERT INTO chat.thread_reads (root_id, user_id, last_read_id) VALUES ($1, $2, sqlc.narg(read_id))
ON CONFLICT (root_id, user_id) DO UPDATE SET last_read_id = excluded.last_read_id, following = true, only_read = false;

-- name: ThreadReadStates :many
-- ReadStates for a reply in its thread, of the people with a row for it.
SELECT t.user_id, coalesce(t.last_read_id >= x.id
        AND (x.answer_closed_at IS NULL OR t.read_at IS NULL OR x.answer_closed_at <= t.read_at), false)::boolean AS read
FROM chat.thread_reads t JOIN chat.messages x ON x.id = sqlc.arg(message_id)::uuid
WHERE t.root_id = sqlc.arg(root_id)::uuid AND t.user_id = ANY(sqlc.arg(user_ids)::uuid[]);
