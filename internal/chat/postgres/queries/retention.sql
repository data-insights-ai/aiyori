-- name: ThreadMessages :many
-- The roots and their replies.
SELECT m.id FROM chat.messages m
WHERE m.id = ANY(sqlc.arg(roots)::uuid[]) OR m.thread_root_id = ANY(sqlc.arg(roots)::uuid[]);

-- name: ReleaseAttachmentsOf :exec
-- The files of expired messages go to the purge (deleted_at), detached so
-- their messages can go.
UPDATE chat.attachments SET message_id = NULL, deleted_at = coalesce(deleted_at, sqlc.arg(at)::timestamptz)
WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteReactionsOf :exec
DELETE FROM chat.reactions WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteAcknowledgementsOf :exec
DELETE FROM chat.acknowledgements WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteMentionsOf :exec
DELETE FROM chat.mentions WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteBroadcastsOf :exec
DELETE FROM chat.broadcasts WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeletePinsOf :exec
DELETE FROM chat.pins WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteSavesOf :exec
DELETE FROM chat.saved_messages WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteThreadReadsOf :exec
DELETE FROM chat.thread_reads WHERE root_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: UnlinkQuotesOf :exec
-- A quote of an expired message keeps its words, author and time, which
-- are its own; only the link to the original goes.
UPDATE chat.messages SET quote_of = NULL WHERE quote_of = ANY(sqlc.arg(ids)::uuid[]);

-- name: RecordExpiredOrigins :exec
-- Relayed messages leave their id on the other side, so a later edit
-- from there does not post them again.
INSERT INTO chat.expired_origins (channel_id, origin_id)
SELECT channel_id, origin_id FROM chat.messages WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND origin_id IS NOT NULL
ON CONFLICT DO NOTHING;

-- name: DeleteVersionsOf :exec
DELETE FROM chat.message_versions WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: DeleteRepliesOf :execrows
DELETE FROM chat.messages WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND thread_root_id IS NOT NULL;

-- name: DeleteRootsOf :execrows
DELETE FROM chat.messages WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: MessagesByAuthor :many
SELECT * FROM chat.messages WHERE author_id = $1 AND id < $2 ORDER BY id DESC LIMIT $3;

-- name: CommandsByUser :many
-- The commands a person typed that others' messages show.
SELECT * FROM chat.messages
WHERE command IS NOT NULL AND command->>'userId' = sqlc.arg(user_id)::text AND id < sqlc.arg(before)::uuid
ORDER BY id DESC LIMIT sqlc.arg(max)::int;

-- name: ReactionsByUser :many
-- Those on deleted messages are no longer the person's in the chat; a
-- hold keeps them apart (KeepDeletedReactions).
SELECT r.* FROM chat.reactions r JOIN chat.messages m ON m.id = r.message_id
WHERE r.user_id = $1 AND m.deleted_at IS NULL ORDER BY r.created_at, r.message_id, r.emoji;

-- name: OwnedChannels :many
-- The channels, not direct ones, the account owns; the erasure checks in
-- each channel's lock whether it owns it alone.
SELECT m.channel_id FROM chat.members m JOIN chat.channels c ON c.id = m.channel_id
WHERE m.user_id = $1 AND m.role = 'owner' AND c.kind <> 'direct'
ORDER BY m.channel_id;

-- name: MakeOwner :exec
INSERT INTO chat.members (channel_id, user_id, role, joined_at, last_read_id, read_seq)
VALUES ($1, $2, 'owner', $3, (
    SELECT id FROM chat.messages
    WHERE channel_id = $1 AND (thread_root_id IS NULL OR also_in_channel)
    ORDER BY id DESC LIMIT 1),
    coalesce((SELECT h.seq FROM chat.channel_heads h WHERE h.channel_id = $1), 0))
ON CONFLICT (channel_id, user_id) DO UPDATE SET role = 'owner';

-- name: DeleteStatusOf :exec
DELETE FROM chat.statuses WHERE user_id = $1;

-- name: DeleteSavedOf :exec
DELETE FROM chat.saved_messages WHERE user_id = $1;

-- name: DeleteThreadFollowsOf :exec
DELETE FROM chat.thread_reads WHERE user_id = $1;

-- name: VisitorMessages :many
-- A demo visitor's messages, the assistants' answers to them and the
-- workflows' messages that show a command the visitor typed, but
-- those whose thread (a reply's: the reply) a hold covers in any message,
-- which stay (docs/explanation/legal-holds.md). It locks them, so no
-- reply joins their threads until the transaction ends; HeldThreads then
-- checks again.
SELECT m.id, m.channel_id FROM chat.messages m
WHERE (m.author_id = sqlc.arg(visitor)::uuid OR m.answer_for = sqlc.arg(visitor)::uuid
        OR (m.command IS NOT NULL AND m.command->>'userId' = sqlc.arg(visitor)::uuid::text))
    AND m.id > sqlc.arg(after)::uuid
    AND NOT EXISTS (
        SELECT FROM chat.messages t
        WHERE (t.id = m.id OR t.thread_root_id = m.id)
          AND chat.held(t.channel_id, t.author_id, t.created_at,
              sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])
    )
ORDER BY m.id
LIMIT sqlc.arg(row_limit)
FOR UPDATE OF m;

-- name: DeleteReactionsBy :exec
-- A person's reactions go; those on a message a hold covers leave the
-- chat for the hold, as a deleted message's do (KeepDeletedReactions).
WITH taken AS (
    DELETE FROM chat.reactions r USING chat.messages m
    WHERE r.user_id = sqlc.arg(user_id)::uuid AND m.id = r.message_id
    RETURNING r.*, chat.held(m.channel_id, m.author_id, m.created_at,
        sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]) AS held
)
INSERT INTO chat.held_reactions (message_id, emoji, user_id, created_at)
SELECT t.message_id, t.emoji, t.user_id, t.created_at FROM taken t WHERE t.held
ON CONFLICT DO NOTHING;

-- name: DeleteAcknowledgementsBy :exec
-- As DeleteReactionsBy.
WITH taken AS (
    DELETE FROM chat.acknowledgements a USING chat.messages m
    WHERE a.user_id = sqlc.arg(user_id)::uuid AND m.id = a.message_id
    RETURNING a.*, chat.held(m.channel_id, m.author_id, m.created_at,
        sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]) AS held
)
INSERT INTO chat.held_acknowledgements (message_id, user_id, created_at)
SELECT t.message_id, t.user_id, t.created_at FROM taken t WHERE t.held
ON CONFLICT DO NOTHING;

-- name: ReleaseUploadsBy :exec
-- The visitor's files that no message holds go to the purge.
UPDATE chat.attachments SET deleted_at = sqlc.arg(at)::timestamptz
WHERE uploader_id = sqlc.arg(uploader)::uuid AND deleted_at IS NULL AND message_id IS NULL;

-- name: ChannelsCreatedBy :many
SELECT id FROM chat.channels WHERE created_by = $1 AND kind <> 'direct' ORDER BY id;

-- name: DeleteMembershipsOf :many
DELETE FROM chat.members WHERE user_id = $1 RETURNING channel_id;

-- name: DeleteSidebarOf :exec
DELETE FROM chat.sidebars WHERE user_id = $1;

-- name: VisitorTrace :many
-- Every message a demo visitor's erasure removes outside its own
-- channels: its messages, the answers to it, those that show a command it
-- typed and the threads they start,
-- but those that stay as a hold covers the thread (a reply's of the
-- visitor: the reply) they go with, as VisitorMessages leaves them.
SELECT m.id, m.channel_id FROM chat.messages m
LEFT JOIN chat.messages r ON r.id = m.thread_root_id
WHERE ((m.author_id = sqlc.arg(visitor)::uuid OR m.answer_for = sqlc.arg(visitor)::uuid
        OR (m.command IS NOT NULL AND m.command->>'userId' = sqlc.arg(visitor)::uuid::text)) OR (r.author_id = sqlc.arg(visitor)::uuid OR r.answer_for = sqlc.arg(visitor)::uuid
        OR (r.command IS NOT NULL AND r.command->>'userId' = sqlc.arg(visitor)::uuid::text)))
  AND NOT EXISTS (
      SELECT FROM chat.messages t
      WHERE (t.id = CASE WHEN (m.author_id = sqlc.arg(visitor)::uuid OR m.answer_for = sqlc.arg(visitor)::uuid
        OR (m.command IS NOT NULL AND m.command->>'userId' = sqlc.arg(visitor)::uuid::text)) THEN m.id ELSE r.id END
             OR t.thread_root_id = CASE WHEN (m.author_id = sqlc.arg(visitor)::uuid OR m.answer_for = sqlc.arg(visitor)::uuid
        OR (m.command IS NOT NULL AND m.command->>'userId' = sqlc.arg(visitor)::uuid::text)) THEN m.id ELSE r.id END)
        AND chat.held(t.channel_id, t.author_id, t.created_at,
            sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])
  );
