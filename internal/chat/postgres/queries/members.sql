-- name: InsertMember :execrows
-- A new member has read what the channel showed before they joined.
INSERT INTO chat.members (channel_id, user_id, role, joined_at, added_by, last_read_id, read_seq)
VALUES ($1, $2, $3, $4, sqlc.narg(added_by), (
    SELECT id FROM chat.messages
    WHERE channel_id = $1 AND (thread_root_id IS NULL OR also_in_channel)
    ORDER BY id DESC LIMIT 1),
    coalesce((SELECT h.seq FROM chat.channel_heads h WHERE h.channel_id = $1), 0))
ON CONFLICT (channel_id, user_id) DO NOTHING;

-- name: Member :one
SELECT * FROM chat.members WHERE channel_id = $1 AND user_id = $2;

-- name: MembersOfChannel :many
SELECT * FROM chat.members WHERE channel_id = $1 ORDER BY joined_at, user_id;

-- name: MembersAmong :many
-- Those of user_ids who are members, by the primary key: a mention or a
-- notification asks about a few people, however many the channel has.
SELECT user_id FROM chat.members
WHERE channel_id = sqlc.arg(channel_id) AND user_id = ANY(sqlc.arg(user_ids)::uuid[])
ORDER BY user_id;

-- name: OwnersOfChannel :many
-- By members_owners, so a channel of thousands costs its owners.
SELECT user_id FROM chat.members WHERE channel_id = $1 AND role = 'owner' ORDER BY joined_at, user_id;

-- name: ReadStates :many
-- Whether each of the people who are members read a message of the
-- conversation, for notify and web push: their read position is at or
-- past it, and an answer closed before they last marked it read (read_at;
-- an answer is posted empty and is news when it closes). By the primary
-- keys.
SELECT m.user_id, coalesce(m.last_read_id >= x.id
        AND (x.answer_closed_at IS NULL OR m.read_at IS NULL OR x.answer_closed_at <= m.read_at), false)::boolean AS read
FROM chat.members m JOIN chat.messages x ON x.id = sqlc.arg(message_id)::uuid
WHERE m.channel_id = sqlc.arg(channel_id)::uuid AND m.user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: CountMembers :one
SELECT count(*) FROM chat.members WHERE channel_id = $1;

-- name: CountMembersUpTo :one
-- How many members the channel has, counted no further than most: a
-- caller that only asks whether a channel is small reads that many, in
-- the primary key's order (SizeChannel says why).
SELECT count(*) FROM (SELECT 1 FROM chat.members WHERE channel_id = sqlc.arg(channel_id)
    ORDER BY user_id LIMIT sqlc.arg(most)) m;

-- name: DeleteMembers :execrows
DELETE FROM chat.members WHERE channel_id = $1 AND user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: MarkRead :exec
-- Moves the read position forward only, so an older tab cannot move it
-- back; marking the same message again records the time (read_at), as a
-- tab does when an answer there closes. read_seq follows as a position
-- (ADR 0032): the conversation's own when nothing from others is shown
-- after the message, so a closed answer or a deleted message leaves
-- nothing unread behind it, and the message's otherwise. Whether
-- something is shown after it is the newest such message in the
-- channel's index (messages_channel), not an EXISTS: under the generic
-- plan PostgreSQL guesses a third of the messages lie after any
-- position and reads the table from its start for the first, which it
-- finds only at the end; the order makes reading the whole table cost a
-- sort as well, so the index wins.
UPDATE chat.members m SET last_read_id = sqlc.arg(message_id), read_at = sqlc.arg(read_at),
    read_seq = greatest(m.read_seq, coalesce(CASE WHEN (
            SELECT n.id FROM chat.messages n
            WHERE n.channel_id = $1 AND n.id > sqlc.arg(message_id) AND n.author_id <> m.user_id
                AND n.deleted_at IS NULL AND n.system IS NULL AND (n.thread_root_id IS NULL OR n.also_in_channel)
            ORDER BY n.id DESC LIMIT 1) IS NOT NULL
        THEN (SELECT x.seq FROM chat.messages x WHERE x.id = sqlc.arg(message_id))
        ELSE (SELECT h.seq FROM chat.channel_heads h WHERE h.channel_id = $1) END, m.read_seq))
WHERE m.channel_id = $1 AND m.user_id = $2 AND (m.last_read_id IS NULL OR m.last_read_id <= sqlc.arg(message_id));

-- name: SetReadPosition :exec
-- Sets the read position as given, back too (marking unread); NULL when
-- the member has read nothing. read_seq follows as in MarkRead, and is 0
-- for nothing read or a message without a position.
UPDATE chat.members m SET last_read_id = sqlc.narg(message_id),
    read_seq = CASE WHEN sqlc.narg(message_id)::uuid IS NULL THEN 0 ELSE coalesce(CASE WHEN (
            SELECT n.id FROM chat.messages n
            WHERE n.channel_id = $1 AND n.id > sqlc.narg(message_id)::uuid AND n.author_id <> m.user_id
                AND n.deleted_at IS NULL AND n.system IS NULL AND (n.thread_root_id IS NULL OR n.also_in_channel)
            ORDER BY n.id DESC LIMIT 1) IS NOT NULL
        THEN (SELECT x.seq FROM chat.messages x WHERE x.id = sqlc.narg(message_id)::uuid)
        ELSE (SELECT h.seq FROM chat.channel_heads h WHERE h.channel_id = $1) END, 0) END
WHERE m.channel_id = $1 AND m.user_id = $2;

-- name: HideConversation :execrows
-- Closes the conversation in the member's sidebar; a message posted after
-- hidden_at shows it again.
UPDATE chat.members SET hidden_at = sqlc.arg(hidden_at)
WHERE channel_id = $1 AND user_id = $2;

-- name: ShowConversation :execrows
-- Shows a closed conversation again; no row when it was shown.
UPDATE chat.members SET hidden_at = NULL
WHERE channel_id = $1 AND user_id = $2 AND hidden_at IS NOT NULL;
