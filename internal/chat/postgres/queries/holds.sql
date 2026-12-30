-- Legal hold (docs/explanation/legal-holds.md). The holds
-- come flattened as kinds, ids, froms and tos (heldArgs), which
-- chat.held reads.

-- name: LockHolds :exec
-- Shared with every removal; the holds module takes it exclusively
-- (chat.HoldsLock).
SELECT pg_advisory_xact_lock_shared(hashtextextended('chat.holds', 0));

-- name: MessageCovered :one
SELECT chat.held(m.channel_id, m.author_id, m.created_at,
    sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])::boolean AS covered
FROM chat.messages m WHERE m.id = sqlc.arg(message_id)::uuid;

-- name: KeepDeletedMessage :exec
-- Before the delete clears them, the message's cards and command stay for the hold.
INSERT INTO chat.held_messages (message_id, deleted_by, deleted_at, cards, command)
SELECT m.id, sqlc.arg(deleted_by)::uuid, sqlc.arg(deleted_at)::timestamptz, m.cards, m.command FROM chat.messages m WHERE m.id = sqlc.arg(message_id)::uuid
ON CONFLICT (message_id) DO NOTHING;

-- name: KeepDeletedVersions :exec
INSERT INTO chat.held_versions (message_id, version, markdown, created_at)
SELECT v.message_id, v.version, v.markdown, v.created_at FROM chat.message_versions v WHERE v.message_id = $1
ON CONFLICT (message_id, version) DO NOTHING;

-- name: KeepDeletedReactions :exec
-- A deleted message's reactions leave the chat and stay for the hold.
WITH taken AS (DELETE FROM chat.reactions r WHERE r.message_id = $1 RETURNING r.*)
INSERT INTO chat.held_reactions (message_id, emoji, user_id, created_at)
SELECT t.message_id, t.emoji, t.user_id, t.created_at FROM taken t
ON CONFLICT DO NOTHING;

-- name: KeepDeletedAcknowledgements :exec
WITH taken AS (DELETE FROM chat.acknowledgements a WHERE a.message_id = $1 RETURNING a.*)
INSERT INTO chat.held_acknowledgements (message_id, user_id, created_at)
SELECT t.message_id, t.user_id, t.created_at FROM taken t
ON CONFLICT DO NOTHING;

-- name: KeepDeletedAnswers :exec
-- The answers to its buttons and form; the form itself stays in
-- chat.interactions, which shows nothing of a deleted message.
WITH taken AS (DELETE FROM chat.interaction_answers a WHERE a.message_id = $1 RETURNING a.*)
INSERT INTO chat.held_answers (message_id, user_id, action, "values", answered_at)
SELECT t.message_id, t.user_id, t.action, t."values", t.answered_at FROM taken t
ON CONFLICT DO NOTHING;

-- name: ExpiredRoots :many
-- Messages outside a thread written before the cut, in one channel or in
-- every channel, whose thread no hold covers in any message. It locks the
-- roots, so no reply joins their threads until the transaction ends
-- (thread_root_id's key share waits); HeldThreads then checks again.
SELECT m.id, m.channel_id, m.created_at FROM chat.messages m
WHERE m.thread_root_id IS NULL AND m.created_at < sqlc.arg(before)::timestamptz
    AND (m.created_at, m.id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid)
    AND (sqlc.arg(channel)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR m.channel_id = sqlc.arg(channel)::uuid)
    AND NOT EXISTS (
        SELECT FROM chat.messages t
        WHERE (t.id = m.id OR t.thread_root_id = m.id)
          AND chat.held(t.channel_id, t.author_id, t.created_at,
              sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])
    )
ORDER BY m.created_at, m.id
LIMIT sqlc.arg(row_limit)
FOR UPDATE OF m;

-- name: HeldThreads :many
-- Which of the locked roots' threads a hold covers in any message, read
-- after the lock: a reply committed while ExpiredRoots waited counts.
SELECT DISTINCT coalesce(t.thread_root_id, t.id)::uuid AS root_id FROM chat.messages t
WHERE (t.id = ANY(sqlc.arg(roots)::uuid[]) OR t.thread_root_id = ANY(sqlc.arg(roots)::uuid[]))
  AND chat.held(t.channel_id, t.author_id, t.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]);

-- name: ReleaseUnheld :many
-- Deleted messages no hold covers any more give up their kept text; their
-- files, marked deleted since, go with the next purge, and the caller
-- deletes what else they kept (DeleteReactionsOf and the like).
DELETE FROM chat.held_messages hm USING chat.messages m
WHERE hm.message_id = m.id
  AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])
RETURNING hm.message_id;

-- name: ReleaseWithdrawnReactions :exec
DELETE FROM chat.held_reactions h USING chat.messages m
WHERE h.message_id = m.id
  AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]);

-- name: ReleaseWithdrawnAcknowledgements :exec
DELETE FROM chat.held_acknowledgements h USING chat.messages m
WHERE h.message_id = m.id
  AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]);

-- name: ReleaseHeldAnswers :exec
DELETE FROM chat.held_answers h USING chat.messages m
WHERE h.message_id = m.id
  AND NOT chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]);

-- name: WithholdReaction :one
-- Takes a reaction off a message a hold covers and keeps it for the hold.
WITH taken AS (
    DELETE FROM chat.reactions r
    WHERE r.message_id = sqlc.arg(message_id)::uuid AND r.emoji = sqlc.arg(emoji)::text AND r.user_id = sqlc.arg(user_id)::uuid
    RETURNING r.message_id, r.emoji, r.user_id, r.created_at
), kept AS (
    INSERT INTO chat.held_reactions (message_id, emoji, user_id, created_at, withdrawn_at)
    SELECT t.message_id, t.emoji, t.user_id, t.created_at, sqlc.arg(withdrawn_at)::timestamptz FROM taken t
    ON CONFLICT DO NOTHING
)
SELECT count(*) FROM taken;

-- name: WithholdAcknowledgement :one
-- Takes an acknowledgement off a message a hold covers and keeps it for
-- the hold.
WITH taken AS (
    DELETE FROM chat.acknowledgements a
    WHERE a.message_id = sqlc.arg(message_id)::uuid AND a.user_id = sqlc.arg(user_id)::uuid
    RETURNING a.message_id, a.user_id, a.created_at
), kept AS (
    INSERT INTO chat.held_acknowledgements (message_id, user_id, created_at, withdrawn_at)
    SELECT t.message_id, t.user_id, t.created_at, sqlc.arg(withdrawn_at)::timestamptz FROM taken t
    ON CONFLICT DO NOTHING
)
SELECT count(*) FROM taken;

-- name: WithdrawnReactionsOf :many
SELECT * FROM chat.held_reactions WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY created_at, user_id;

-- name: WithdrawnAcknowledgementsOf :many
SELECT * FROM chat.held_acknowledgements WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY created_at, user_id;

-- name: HeldMessagesAfter :many
-- The messages one hold covers, deleted ones among them, by id, in one
-- channel or, for the zero id, in all.
SELECT sqlc.embed(m) FROM chat.messages m
WHERE m.id > sqlc.arg(after)::uuid
  AND (sqlc.arg(channel)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR m.channel_id = sqlc.arg(channel)::uuid)
  AND chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])
ORDER BY m.id
LIMIT sqlc.arg(row_limit);

-- name: VersionsOfMessages :many
SELECT v.message_id, v.version, v.markdown, v.created_at FROM chat.message_versions v
WHERE v.message_id = ANY(sqlc.arg(ids)::uuid[])
UNION ALL
SELECT h.message_id, h.version, h.markdown, h.created_at FROM chat.held_versions h
WHERE h.message_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY 1, 2;

-- name: HeldDeletions :many
SELECT * FROM chat.held_messages WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: HeldAttachmentsOf :many
-- The files of the messages, those of deleted ones only while kept.
SELECT sqlc.embed(a) FROM chat.attachments a
WHERE a.message_id = ANY(sqlc.arg(ids)::uuid[])
  AND (a.deleted_at IS NULL OR EXISTS (SELECT FROM chat.held_messages h WHERE h.message_id = a.message_id))
ORDER BY a.created_at, a.id;

-- name: HeldCountsBy :one
-- What the holds keep that a person wrote, uploaded or reacted with.
SELECT
    (SELECT count(*) FROM chat.messages m WHERE m.author_id = sqlc.arg(person)::uuid
        AND chat.held(m.channel_id, m.author_id, m.created_at, sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]))::bigint AS messages,
    (SELECT count(*) FROM chat.attachments a JOIN chat.messages m ON m.id = a.message_id WHERE a.uploader_id = sqlc.arg(person)::uuid
        AND chat.held(m.channel_id, m.author_id, m.created_at, sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]))::bigint AS files,
    ((SELECT count(*) FROM chat.reactions r JOIN chat.messages m ON m.id = r.message_id WHERE r.user_id = sqlc.arg(person)::uuid
        AND chat.held(m.channel_id, m.author_id, m.created_at, sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[]))
    + (SELECT count(*) FROM chat.held_reactions r JOIN chat.messages m ON m.id = r.message_id WHERE r.user_id = sqlc.arg(person)::uuid
        AND chat.held(m.channel_id, m.author_id, m.created_at, sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])))::bigint AS reactions;

-- name: HeldAmong :many
-- Which of the messages the holds keep, for the records modules derive
-- from messages (channel records, summaries).
SELECT m.id FROM chat.messages m
WHERE m.id = ANY(sqlc.arg(message_ids)::uuid[])
  AND chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])
ORDER BY m.id;

-- name: ChannelsNamed :many
-- Public and private channels, archived ones too, whose name is like
-- pattern, by name: a legal hold's channel picker, which no membership
-- limits (direct conversations come with their custodians).
SELECT * FROM chat.channels
WHERE kind <> 'direct' AND (sqlc.arg(pattern)::text = '' OR name ILIKE sqlc.arg(pattern))
ORDER BY name, id
LIMIT sqlc.arg(row_limit);

-- name: HeldChannels :many
-- The conversations a hold covers a message in, for its export.
SELECT DISTINCT m.channel_id FROM chat.messages m
WHERE chat.held(m.channel_id, m.author_id, m.created_at,
      sqlc.arg(kinds)::text[], sqlc.arg(ids)::uuid[], sqlc.arg(froms)::timestamptz[], sqlc.arg(tos)::timestamptz[])
ORDER BY m.channel_id;

-- name: ChannelsByIDs :many
-- The channels of ids that exist, whoever is in them: a hold's.
SELECT * FROM chat.channels WHERE id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id;

-- name: KeptAnswersOf :many
SELECT * FROM chat.held_answers WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY answered_at, user_id;

-- name: AnswersOfMessages :many
-- The answers to the messages' buttons and forms, for a hold's export.
SELECT * FROM chat.interaction_answers WHERE message_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY answered_at, user_id;
