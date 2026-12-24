-- name: InsertChannel :exec
-- encrypted is fixed at creation: no login may update it.
INSERT INTO chat.channels (id, kind, name, topic, direct_key, created_by, created_at, encrypted)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ChannelByID :one
SELECT * FROM chat.channels WHERE id = $1;

-- name: ReadableChannels :many
-- The channels of ids the user reads (members theirs, everyone but a
-- guest public ones: public_reads) with the user's role, '' where they
-- are not in; the others are left out.
SELECT sqlc.embed(c), coalesce(m.role, '')::text AS caller_role
FROM chat.channels c
LEFT JOIN chat.members m ON m.channel_id = c.id AND m.user_id = sqlc.arg(user_id)
WHERE c.id = ANY(sqlc.arg(ids)::uuid[])
    AND ((c.kind = 'public' AND sqlc.arg(public_reads)::boolean) OR m.user_id IS NOT NULL);

-- name: ChannelByDirectKey :one
SELECT * FROM chat.channels WHERE direct_key = $1;

-- name: UpdateChannel :execrows
UPDATE chat.channels SET name = $2, topic = $3, archived_at = $4, kind = $5, description = $6, is_default = $7,
    assistant_mode = $8, observer_id = $9, observe_paused_until = $10, observe_pause_reason = $11, observe_pause_lifted_at = $12,
    posting_mode = $13, reader_reactions = $14, reader_replies = $15, link_previews = $16, autonomy = $17
WHERE id = $1;

-- name: ChannelsObservedBy :many
SELECT * FROM chat.channels WHERE observer_id = $1 ORDER BY id;

-- name: DirectChannelsOf :many
SELECT * FROM chat.channels c
WHERE c.kind = 'direct' AND EXISTS (SELECT 1 FROM chat.members m WHERE m.channel_id = c.id AND m.user_id = $1)
ORDER BY c.id;

-- name: SetObservePause :exec
UPDATE chat.channels SET observe_paused_until = $2, observe_pause_reason = $3 WHERE id = $1;

-- name: LiftObservePause :exec
-- Ends a pause for billing and records when, which serve does: the work
-- role, which only pauses, may not write it.
UPDATE chat.channels SET observe_paused_until = NULL, observe_pause_reason = NULL, observe_pause_lifted_at = $2 WHERE id = $1;

-- name: ChannelsPausedForBilling :many
SELECT * FROM chat.channels
WHERE observe_pause_reason IN ('spendingLimit', 'billing') AND observe_paused_until > $1
ORDER BY id;

-- name: ChannelNameTaken :one
-- Whether a channel, an archived one too, has the name.
SELECT EXISTS (SELECT 1 FROM chat.channels WHERE name = sqlc.arg(name)::text);

-- name: DefaultChannels :many
-- The channels every new member joins, by id; archived ones join nobody.
SELECT * FROM chat.channels WHERE is_default AND archived_at IS NULL ORDER BY id;

-- name: ChannelsOfUser :many
-- The caller's channels with their role, when they closed it in their
-- sidebar (hidden_at), the conversation's positions and their read
-- position (ADR 0032), whether messages from others are unread (system
-- messages count for neither) and, in a direct conversation, how many,
-- how many of those mention them and how many others mention the whole
-- channel (each counted up to 100), and when the newest
-- message shown in each was posted, system ones aside (its creation
-- before the first), after
-- the cursor, by id. Like unread, mentions count only messages shown in
-- the channel: reading the channel
-- passes a reply that stays in its thread, which would otherwise count
-- for good. The person such a reply mentions follows its thread instead,
-- where it is unread until they read the thread (thread_reads.sql). reach,
-- when set, limits the list to those channels (a key limited to channels);
-- readable_by, when set, keeps the conversations that account reads too:
-- public ones unless it is a guest (public_reads false), and those it is
-- a member of. An answer that closed after the last mark (read_at) is
-- unread and mentions too, within the read position (ReadStates).
-- Whether a channel has unread messages stops at the newest one, in the
-- channel's index (messages_channel, ordered as MarkRead says why); the
-- count of a direct conversation walks the messages after the read
-- position in index order and stops at 100. Both look at the closed
-- answers apart: one condition with OR would read every message a
-- member is behind. Mentions are the member's own rows and broadcasts
-- the channel's, so they cost what there is of them.
-- None of the three is counted where nothing can be unread (may, ADR
-- 0032): what can be unread, a message shown in the channel, a closed
-- answer or an import, moved the head's last_msg_seq past the member's
-- read_seq, so a conversation read to its end costs the head's row and
-- no look at its messages.
SELECT sqlc.embed(c), m.role, m.hidden_at,
    coalesce(h.seq, 0)::bigint AS seq, coalesce(h.last_msg_seq, 0)::bigint AS last_msg_seq,
    coalesce(h.last_broadcast_seq, 0)::bigint AS last_broadcast_seq, coalesce(h.last_meta_seq, 0)::bigint AS last_meta_seq, m.read_seq,
    coalesce(g.may AND c.kind <> 'direct' AND ((
        SELECT x.id FROM chat.messages x
        WHERE x.channel_id = c.id AND x.id > coalesce(m.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
            AND x.author_id <> m.user_id AND x.deleted_at IS NULL AND x.system IS NULL
            AND (x.thread_root_id IS NULL OR x.also_in_channel)
        ORDER BY x.id DESC LIMIT 1) IS NOT NULL
        OR EXISTS (
        SELECT 1 FROM chat.messages x
        WHERE x.channel_id = c.id AND x.answer_closed_at > m.read_at
            AND x.id <= coalesce(m.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
            AND x.author_id <> m.user_id AND x.deleted_at IS NULL AND x.system IS NULL
            AND (x.thread_root_id IS NULL OR x.also_in_channel))), false)::boolean AS unread_channel,
    CASE WHEN g.may AND c.kind = 'direct' THEN (SELECT count(*) FROM (
        (SELECT 1 FROM chat.messages x
        WHERE x.channel_id = c.id AND x.id > coalesce(m.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
            AND x.author_id <> m.user_id AND x.deleted_at IS NULL AND x.system IS NULL
            AND (x.thread_root_id IS NULL OR x.also_in_channel)
        LIMIT 100)
        UNION ALL
        (SELECT 1 FROM chat.messages x
        WHERE x.channel_id = c.id AND x.answer_closed_at > m.read_at
            AND x.id <= coalesce(m.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
            AND x.author_id <> m.user_id AND x.deleted_at IS NULL AND x.system IS NULL
            AND (x.thread_root_id IS NULL OR x.also_in_channel)
        LIMIT 100)
        LIMIT 100) unread)::integer ELSE 0 END AS unread_count,
    CASE WHEN g.may THEN (SELECT count(*) FROM (
        SELECT 1 FROM chat.messages x
        WHERE x.id IN (
                SELECT n.message_id FROM chat.mentions n
                WHERE n.user_id = m.user_id AND n.channel_id = c.id
                    AND (n.message_id > coalesce(m.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid)
                        OR n.message_id IN (SELECT a.id FROM chat.messages a
                            WHERE a.channel_id = c.id AND a.answer_closed_at > m.read_at)))
            AND x.author_id <> m.user_id AND x.deleted_at IS NULL
            AND (x.thread_root_id IS NULL OR x.also_in_channel)
        LIMIT 100) mentioned)::integer ELSE 0 END AS mentions,
    CASE WHEN g.may THEN (SELECT count(*) FROM (
        SELECT 1 FROM chat.messages x
        WHERE x.id IN (
                SELECT b.message_id FROM chat.broadcasts b
                WHERE b.channel_id = c.id
                    AND b.message_id > coalesce(m.last_read_id, '00000000-0000-0000-0000-000000000000'::uuid))
            AND x.id NOT IN (SELECT n.message_id FROM chat.mentions n WHERE n.user_id = m.user_id AND n.channel_id = c.id)
            AND x.author_id <> m.user_id AND x.deleted_at IS NULL
            AND (x.thread_root_id IS NULL OR x.also_in_channel)
        LIMIT 100) broadcast)::integer ELSE 0 END AS broadcasts,
    coalesce((SELECT x.created_at FROM chat.messages x
        WHERE x.channel_id = c.id AND (x.thread_root_id IS NULL OR x.also_in_channel) AND x.system IS NULL
        ORDER BY x.id DESC LIMIT 1), c.created_at)::timestamptz AS last_activity_at
FROM chat.channels c JOIN chat.members m ON m.channel_id = c.id
    LEFT JOIN chat.channel_heads h ON h.channel_id = c.id
    CROSS JOIN LATERAL (SELECT coalesce(h.last_msg_seq, 0) > m.read_seq AS may) g
WHERE m.user_id = sqlc.arg(user_id) AND c.id > sqlc.arg(after)
    AND (sqlc.narg(reach)::uuid[] IS NULL OR c.id = ANY(sqlc.narg(reach)::uuid[]))
    AND (sqlc.narg(readable_by)::uuid IS NULL OR (c.kind = 'public' AND sqlc.arg(public_reads)::boolean)
        OR EXISTS (SELECT 1 FROM chat.members o WHERE o.channel_id = c.id AND o.user_id = sqlc.narg(readable_by)))
ORDER BY c.id
LIMIT sqlc.arg(row_limit);

-- name: DirectoryByName :many
-- The channel directory by name: the channels the caller is a member of
-- and the other public ones (none for a guest, public_reads false), never
-- another private one or a direct conversation. channel_type picks the open ones (all), the open
-- public or private ones, or the archived ones (archived); show those the
-- caller is in (joined) or not (notJoined). reach, when set, limits
-- the list to those channels (a key limited to channels); pattern, when
-- not empty, to names or topics like it; label, when set, to the channels
-- with that label. With continues, the page goes on
-- behind the last one's key, compared and never looked up. Each order has
-- a query of its own, so name and newest walk the channels in their order
-- and count the members (the lateral join) of a page's rows only.
SELECT sqlc.embed(c),
    n.members AS member_count,
    coalesce(m.role, '')::text AS caller_role
FROM chat.channels c
CROSS JOIN LATERAL (SELECT count(*)::integer AS members FROM chat.members WHERE channel_id = c.id) n
LEFT JOIN chat.members m ON m.channel_id = c.id AND m.user_id = sqlc.arg(caller)
WHERE c.kind IN ('public', 'private') AND (m.user_id IS NOT NULL OR c.kind = 'public' AND sqlc.arg(public_reads)::boolean)
    AND CASE sqlc.arg(channel_type)::text
        WHEN 'archived' THEN c.archived_at IS NOT NULL
        WHEN 'public' THEN c.archived_at IS NULL AND c.kind = 'public'
        WHEN 'private' THEN c.archived_at IS NULL AND c.kind = 'private'
        ELSE c.archived_at IS NULL
    END
    AND CASE sqlc.arg(show)::text
        WHEN 'joined' THEN m.user_id IS NOT NULL
        WHEN 'notJoined' THEN m.user_id IS NULL
        ELSE true
    END
    AND (sqlc.narg(reach)::uuid[] IS NULL OR c.id = ANY(sqlc.narg(reach)::uuid[]))
    AND (sqlc.arg(pattern)::text = '' OR c.name ILIKE sqlc.arg(pattern) OR c.topic ILIKE sqlc.arg(pattern))
    AND (sqlc.narg(label)::uuid IS NULL
        OR EXISTS (SELECT 1 FROM chat.channel_labels cl WHERE cl.channel_id = c.id AND cl.label_id = sqlc.narg(label)))
    AND (NOT sqlc.arg(continues)::boolean OR c.name > sqlc.arg(after_name)::text)
ORDER BY c.name
LIMIT sqlc.arg(row_limit);

-- name: DirectoryNewest :many
-- The channel directory newest first (by id, a UUIDv7); the filters and the
-- cursor as in DirectoryByName.
SELECT sqlc.embed(c),
    n.members AS member_count,
    coalesce(m.role, '')::text AS caller_role
FROM chat.channels c
CROSS JOIN LATERAL (SELECT count(*)::integer AS members FROM chat.members WHERE channel_id = c.id) n
LEFT JOIN chat.members m ON m.channel_id = c.id AND m.user_id = sqlc.arg(caller)
WHERE c.kind IN ('public', 'private') AND (m.user_id IS NOT NULL OR c.kind = 'public' AND sqlc.arg(public_reads)::boolean)
    AND CASE sqlc.arg(channel_type)::text
        WHEN 'archived' THEN c.archived_at IS NOT NULL
        WHEN 'public' THEN c.archived_at IS NULL AND c.kind = 'public'
        WHEN 'private' THEN c.archived_at IS NULL AND c.kind = 'private'
        ELSE c.archived_at IS NULL
    END
    AND CASE sqlc.arg(show)::text
        WHEN 'joined' THEN m.user_id IS NOT NULL
        WHEN 'notJoined' THEN m.user_id IS NULL
        ELSE true
    END
    AND (sqlc.narg(reach)::uuid[] IS NULL OR c.id = ANY(sqlc.narg(reach)::uuid[]))
    AND (sqlc.arg(pattern)::text = '' OR c.name ILIKE sqlc.arg(pattern) OR c.topic ILIKE sqlc.arg(pattern))
    AND (sqlc.narg(label)::uuid IS NULL
        OR EXISTS (SELECT 1 FROM chat.channel_labels cl WHERE cl.channel_id = c.id AND cl.label_id = sqlc.narg(label)))
    AND (NOT sqlc.arg(continues)::boolean OR c.id < sqlc.arg(after_id)::uuid)
ORDER BY c.id DESC
LIMIT sqlc.arg(row_limit);

-- name: DirectoryByMembers :many
-- The channel directory with the most members first, then by name; the
-- filters and the cursor as in DirectoryByName. This order counts the
-- members of every channel the filters leave (an index-only count each
-- on the members' primary key) before it takes a page.
SELECT sqlc.embed(c),
    n.members AS member_count,
    coalesce(m.role, '')::text AS caller_role
FROM chat.channels c
CROSS JOIN LATERAL (SELECT count(*)::integer AS members FROM chat.members WHERE channel_id = c.id) n
LEFT JOIN chat.members m ON m.channel_id = c.id AND m.user_id = sqlc.arg(caller)
WHERE c.kind IN ('public', 'private') AND (m.user_id IS NOT NULL OR c.kind = 'public' AND sqlc.arg(public_reads)::boolean)
    AND CASE sqlc.arg(channel_type)::text
        WHEN 'archived' THEN c.archived_at IS NOT NULL
        WHEN 'public' THEN c.archived_at IS NULL AND c.kind = 'public'
        WHEN 'private' THEN c.archived_at IS NULL AND c.kind = 'private'
        ELSE c.archived_at IS NULL
    END
    AND CASE sqlc.arg(show)::text
        WHEN 'joined' THEN m.user_id IS NOT NULL
        WHEN 'notJoined' THEN m.user_id IS NULL
        ELSE true
    END
    AND (sqlc.narg(reach)::uuid[] IS NULL OR c.id = ANY(sqlc.narg(reach)::uuid[]))
    AND (sqlc.arg(pattern)::text = '' OR c.name ILIKE sqlc.arg(pattern) OR c.topic ILIKE sqlc.arg(pattern))
    AND (sqlc.narg(label)::uuid IS NULL
        OR EXISTS (SELECT 1 FROM chat.channel_labels cl WHERE cl.channel_id = c.id AND cl.label_id = sqlc.narg(label)))
    -- Fewer members, or as many and a later name.
    AND (NOT sqlc.arg(continues)::boolean
        OR (sqlc.arg(after_members)::integer, c.name) > (n.members, sqlc.arg(after_name)::text))
ORDER BY n.members DESC, c.name
LIMIT sqlc.arg(row_limit);

-- name: ChannelForUpdate :one
SELECT * FROM chat.channels WHERE id = $1 FOR UPDATE;

-- name: ChannelForKeyShare :one
-- A write holds its channel so; a removal or archiving, which locks it
-- FOR UPDATE, waits for the write or is seen by it.
SELECT * FROM chat.channels WHERE id = $1 FOR KEY SHARE;
