-- name: Summary :one
SELECT * FROM assistant.summaries WHERE assistant_id = $1 AND channel_id = $2 AND thread_root_id = $3;

-- name: InsertSummary :execrows
-- The first summary of a conversation; another run's first wins.
INSERT INTO assistant.summaries (assistant_id, channel_id, thread_root_id, person_id, text, through_id, messages, oldest_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT DO NOTHING;

-- name: ExtendSummary :execrows
-- A summary extended from the one that covers through @after only.
UPDATE assistant.summaries
SET person_id = $4, text = $5, through_id = $6, messages = $7, oldest_at = $8, updated_at = $9
WHERE assistant_id = $1 AND channel_id = $2 AND thread_root_id = $3 AND through_id = sqlc.arg(after)::uuid;

-- name: PersonSummaries :many
SELECT * FROM assistant.summaries
WHERE person_id = $1 AND (channel_id = sqlc.arg(channel_id)::uuid OR sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000')
ORDER BY channel_id, assistant_id;

-- name: LockHolds :exec
-- Shared, around a removal that keeps what legal holds cover (chat.HoldsLock).
SELECT pg_advisory_xact_lock_shared(hashtextextended('chat.holds', 0));

-- name: PersonSummaryMessages :many
-- The messages the summaries DeletePersonSummaries considers fold.
SELECT DISTINCT unnest(messages)::uuid AS message_id FROM assistant.summaries
WHERE person_id = sqlc.arg(person_id)::uuid AND (channel_id = sqlc.arg(channel_id)::uuid OR sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000');

-- name: DeletePersonSummaries :execrows
-- A summary that folds a message a legal hold keeps stays (keep), and so
-- does one that folds a message chat was not asked about (checked).
DELETE FROM assistant.summaries
WHERE person_id = sqlc.arg(person_id)::uuid AND (channel_id = sqlc.arg(channel_id)::uuid OR sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000')
    AND NOT (messages && coalesce(sqlc.arg(keep)::uuid[], '{}'))
    AND messages <@ sqlc.arg(checked)::uuid[];

-- name: ForgottenSummaryMessages :many
-- The messages the summaries ForgetSummaryMessage considers fold.
SELECT DISTINCT unnest(messages)::uuid AS message_id FROM assistant.summaries
WHERE messages @> ARRAY[sqlc.arg(message_id)::uuid];

-- name: ForgetSummaryMessage :execrows
-- The summaries that fold a deleted message go, but one that folds a
-- message a legal hold keeps (keep) or chat was not asked about (checked).
DELETE FROM assistant.summaries WHERE messages @> ARRAY[sqlc.arg(message_id)::uuid]
    AND NOT (messages && coalesce(sqlc.arg(keep)::uuid[], '{}')) AND messages <@ sqlc.arg(checked)::uuid[];

-- name: ExpiringSummaryMessages :many
-- The messages the summaries ExpireSummaries considers fold.
SELECT DISTINCT unnest(messages)::uuid AS message_id FROM assistant.summaries
WHERE oldest_at < sqlc.arg(before)::timestamptz
    AND (channel_id = sqlc.arg(channel_id)::uuid
        OR sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000');

-- name: ExpireSummaries :execrows
-- As chat expires messages: one channel's, or every channel's; a
-- summary that folds a message a legal hold keeps stays (keep), and so
-- does one that folds a message chat was not asked about (checked).
DELETE FROM assistant.summaries
WHERE oldest_at < sqlc.arg(before)::timestamptz
    AND (channel_id = sqlc.arg(channel_id)::uuid
        OR sqlc.arg(channel_id)::uuid = '00000000-0000-0000-0000-000000000000')
    AND NOT (messages && coalesce(sqlc.arg(keep)::uuid[], '{}'))
    AND messages <@ sqlc.arg(checked)::uuid[];

-- name: DropSummary :exec
DELETE FROM assistant.summaries WHERE assistant_id = $1 AND channel_id = $2 AND thread_root_id = $3;
