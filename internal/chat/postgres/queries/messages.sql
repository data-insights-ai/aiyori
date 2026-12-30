-- name: InsertMessage :exec
INSERT INTO chat.messages (id, channel_id, author_id, created_at, thread_root_id, also_in_channel, answer_state, answer_problem, answer_for, answer_to, answer_event_rule,
    quote_of, quote_author_id, quote_created_at, agent_depth, origin_id, origin_author_id, origin_author_name, origin_changed_at, edited_at, imported, system, persona, cards,
    priority, request_ack, no_previews, answer_workflow_run, read_grant, read_grant_documents, automation, command)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27,
    sqlc.narg(answer_workflow_run)::uuid, sqlc.narg(read_grant)::text, sqlc.narg(read_grant_documents)::boolean, sqlc.narg(automation)::jsonb,
    sqlc.narg(command)::jsonb);

-- name: MessageByID :one
SELECT * FROM chat.messages WHERE id = $1;

-- name: MessagesByID :many
SELECT * FROM chat.messages WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: MessageStates :many
-- Whether each message was edited or deleted, for the answers the api
-- keeps (internal/app/idempotency); one retention removed is not found.
SELECT id, edited_at, deleted_at FROM chat.messages WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: MessagesOfChannel :many
-- Newest first, older than the cursor id (UUIDv7: id order is time order).
-- Replies stay in their thread unless they were also sent to the channel.
SELECT * FROM chat.messages
WHERE channel_id = $1 AND id < $2 AND (thread_root_id IS NULL OR also_in_channel)
ORDER BY id DESC LIMIT $3;

-- name: MessagesOfChannelAfter :many
-- Oldest first, newer than the cursor id; the same messages as above.
SELECT * FROM chat.messages
WHERE channel_id = $1 AND id > $2 AND (thread_root_id IS NULL OR also_in_channel)
ORDER BY id LIMIT $3;

-- name: RepliesOf :many
-- A thread's replies, newest first, older than the cursor id.
SELECT * FROM chat.messages WHERE thread_root_id = $1 AND id < $2 ORDER BY id DESC LIMIT $3;

-- name: RepliesOfAfter :many
-- A thread's replies, oldest first, newer than the cursor id.
SELECT * FROM chat.messages WHERE thread_root_id = $1 AND id > $2 ORDER BY id LIMIT $3;

-- name: MessagesOfChannelWithin :many
-- MessagesOfChannel of what an invocation's grant reads (chat.ReadBounds,
-- as in FilesOfChannelByName), so an agent that is no member gets a full
-- page while more follows; read_from and read_to are the ends of what it
-- reads (Span), so the index is walked nowhere else.
SELECT * FROM chat.messages
WHERE channel_id = sqlc.arg(channel_id) AND id < sqlc.arg(cursor_id) AND (thread_root_id IS NULL OR also_in_channel)
    AND id BETWEEN sqlc.arg(read_from) AND sqlc.arg(read_to)
    AND (id = ANY(sqlc.arg(read_ids)::uuid[])
        OR id <= sqlc.narg(read_up_to)::uuid
        OR EXISTS (SELECT 1 FROM unnest(sqlc.arg(thread_roots)::uuid[]) WITH ORDINALITY AS r(root, n)
            JOIN unnest(sqlc.arg(thread_up_tos)::uuid[]) WITH ORDINALITY AS u(up_to, n) USING (n)
            WHERE (chat.messages.id = r.root OR chat.messages.thread_root_id = r.root) AND chat.messages.id <= u.up_to))
ORDER BY id DESC LIMIT sqlc.arg(row_limit);

-- name: MessagesOfChannelAfterWithin :many
SELECT * FROM chat.messages
WHERE channel_id = sqlc.arg(channel_id) AND id > sqlc.arg(cursor_id) AND (thread_root_id IS NULL OR also_in_channel)
    AND id BETWEEN sqlc.arg(read_from) AND sqlc.arg(read_to)
    AND (id = ANY(sqlc.arg(read_ids)::uuid[])
        OR id <= sqlc.narg(read_up_to)::uuid
        OR EXISTS (SELECT 1 FROM unnest(sqlc.arg(thread_roots)::uuid[]) WITH ORDINALITY AS r(root, n)
            JOIN unnest(sqlc.arg(thread_up_tos)::uuid[]) WITH ORDINALITY AS u(up_to, n) USING (n)
            WHERE (chat.messages.id = r.root OR chat.messages.thread_root_id = r.root) AND chat.messages.id <= u.up_to))
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: RepliesOfWithin :many
SELECT * FROM chat.messages
WHERE thread_root_id = sqlc.arg(root_id) AND id < sqlc.arg(cursor_id)
    AND id BETWEEN sqlc.arg(read_from) AND sqlc.arg(read_to)
    AND (id = ANY(sqlc.arg(read_ids)::uuid[])
        OR id <= sqlc.narg(read_up_to)::uuid
        OR EXISTS (SELECT 1 FROM unnest(sqlc.arg(thread_roots)::uuid[]) WITH ORDINALITY AS r(root, n)
            JOIN unnest(sqlc.arg(thread_up_tos)::uuid[]) WITH ORDINALITY AS u(up_to, n) USING (n)
            WHERE (chat.messages.id = r.root OR chat.messages.thread_root_id = r.root) AND chat.messages.id <= u.up_to))
ORDER BY id DESC LIMIT sqlc.arg(row_limit);

-- name: RepliesOfAfterWithin :many
SELECT * FROM chat.messages
WHERE thread_root_id = sqlc.arg(root_id) AND id > sqlc.arg(cursor_id)
    AND id BETWEEN sqlc.arg(read_from) AND sqlc.arg(read_to)
    AND (id = ANY(sqlc.arg(read_ids)::uuid[])
        OR id <= sqlc.narg(read_up_to)::uuid
        OR EXISTS (SELECT 1 FROM unnest(sqlc.arg(thread_roots)::uuid[]) WITH ORDINALITY AS r(root, n)
            JOIN unnest(sqlc.arg(thread_up_tos)::uuid[]) WITH ORDINALITY AS u(up_to, n) USING (n)
            WHERE (chat.messages.id = r.root OR chat.messages.thread_root_id = r.root) AND chat.messages.id <= u.up_to))
ORDER BY id LIMIT sqlc.arg(row_limit);

-- name: ThreadSummaries :many
-- The number of replies that are not deleted and the newest one's time,
-- for those of the ids that have any.
SELECT thread_root_id::uuid AS root_id, count(*)::integer AS replies, max(created_at)::timestamptz AS last_reply_at
FROM chat.messages
WHERE thread_root_id = ANY(sqlc.arg(ids)::uuid[]) AND deleted_at IS NULL
GROUP BY thread_root_id;

-- name: MarkEdited :exec
UPDATE chat.messages SET edited_at = $2 WHERE id = $1;

-- name: MarkDeleted :exec
-- A deleted answer keeps no steps of its run and a deleted message no
-- cards and no command: they are its words too. A hold keeps both
-- (KeepDeletedMessage, before this).
UPDATE chat.messages SET deleted_at = $2, answer_steps = NULL, cards = NULL, command = NULL WHERE id = $1;

-- name: InsertVersion :exec
INSERT INTO chat.message_versions (message_id, version, markdown, created_at) VALUES ($1, $2, $3, $4);

-- name: LatestVersions :many
-- The current text of those of the ids that are messages of the channel.
SELECT DISTINCT ON (v.message_id) v.* FROM chat.message_versions v
JOIN chat.messages m ON m.id = v.message_id
WHERE m.channel_id = sqlc.arg(channel_id) AND v.message_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY v.message_id, v.version DESC;

-- name: VersionsOfMessage :many
SELECT * FROM chat.message_versions WHERE message_id = $1 ORDER BY version;

-- name: DeleteVersions :exec
DELETE FROM chat.message_versions WHERE message_id = $1;

-- name: MessageForUpdate :one
SELECT * FROM chat.messages WHERE id = $1 FOR UPDATE;

-- name: ThreadParticipants :many
-- Who follows the thread or wrote its first message or a reply in it,
-- deleted ones included, and is still a member of the channel: the people
-- a new reply notifies. Someone who unfollowed it, left or was removed
-- hears nothing more of it.
SELECT x.author_id AS user_id FROM chat.messages x
JOIN chat.members m ON m.channel_id = x.channel_id AND m.user_id = x.author_id
WHERE (x.id = sqlc.arg(root_id) OR x.thread_root_id = sqlc.arg(root_id))
    AND NOT EXISTS (SELECT FROM chat.thread_reads t WHERE t.root_id = sqlc.arg(root_id) AND t.user_id = x.author_id AND NOT t.following AND NOT t.only_read)
UNION
SELECT t.user_id FROM chat.thread_reads t
JOIN chat.messages r ON r.id = t.root_id
JOIN chat.members m ON m.channel_id = r.channel_id AND m.user_id = t.user_id
WHERE t.root_id = sqlc.arg(root_id) AND t.following;

-- name: HoldAnswer :exec
-- The api holds an answer for the person it is for, or ends the hold
-- (NULL): only it may (a column grant).
UPDATE chat.messages SET answer_held_for = sqlc.narg(held_for)::uuid WHERE id = $1;

-- name: SetAnswer :exec
UPDATE chat.messages SET answer_state = $2, answer_problem = $3, answer_waiting_for = $4, answer_place = $5, answer_closed_at = sqlc.narg(closed_at)
WHERE id = $1;

-- name: StopAnswer :exec
-- The person an answer is for, or someone who manages its conversation,
-- canceled it or took it over.
UPDATE chat.messages SET answer_state = 'failed', answer_problem = $2, answer_waiting_for = NULL, answer_place = NULL,
    answer_closed_at = sqlc.arg(closed_at)::timestamptz, answer_stopped_by = sqlc.arg(stopped_by)::uuid
WHERE id = $1;

-- name: SetAnswerSteps :exec
-- The steps an open answer's run went through, newest last.
UPDATE chat.messages SET answer_steps = sqlc.arg(steps)::jsonb WHERE id = $1;

-- name: PlaceAnswer :execrows
-- A queued run's place changed; only an answer that still waits for its
-- sandbox shows it.
UPDATE chat.messages SET answer_place = sqlc.narg(place)
WHERE id = $1 AND answer_state = 'waiting' AND answer_waiting_for = 'sandbox' AND deleted_at IS NULL;

-- name: PutFirstVersion :exec
-- An answer's text while it streams: version 1, written anew each time.
INSERT INTO chat.message_versions (message_id, version, markdown, created_at) VALUES ($1, 1, $2, $3)
ON CONFLICT (message_id, version) DO UPDATE SET markdown = EXCLUDED.markdown;

-- name: OpenAnswersBefore :many
-- Answers still queued or writing that were opened before $1, oldest first.
SELECT id, author_id FROM chat.messages
WHERE answer_state IN ('queued', 'writing') AND deleted_at IS NULL AND created_at < $1
ORDER BY created_at LIMIT $2;

-- name: MessageByOrigin :one
SELECT * FROM chat.messages WHERE channel_id = $1 AND origin_id = $2;

-- name: ForgetOriginAuthor :execrows
-- The other side of a shared channel removed the author: their name goes
-- from the copies of their messages.
UPDATE chat.messages SET origin_author_name = '', origin_author_id = NULL
WHERE channel_id = $1 AND author_id = $2 AND origin_author_id = $3;

-- name: SetOriginChangedAt :exec
UPDATE chat.messages SET origin_changed_at = $2 WHERE id = $1 AND origin_id IS NOT NULL;

-- name: SetNoPreviews :exec
UPDATE chat.messages SET no_previews = $2 WHERE id = $1;

-- name: OriginExpired :one
SELECT EXISTS (SELECT 1 FROM chat.expired_origins WHERE channel_id = $1 AND origin_id = $2);

-- name: DeleteExpiredOrigins :exec
DELETE FROM chat.expired_origins WHERE channel_id = $1;
