-- The workspace search (V2-8). Its queries hold the rules of the keyword
-- search (search.sql) for whom: only messages that are not deleted, in
-- channels that are not encrypted, and the filters; but they read for an
-- audience, every one of whom must read the channel: a public channel, or
-- one every account of the audience is a member of. An audience that is
-- everyone (public_only: an answer in a public channel, which anyone but
-- a guest may read) reads public channels alone, never a private one. An
-- audience with a guest (docs/explanation/guests.md) reads no public channel it is not
-- entirely in (public_reads false). An empty audience finds nothing.
-- Keep their WHERE clauses alike.

-- name: WorkspaceText :many
-- By any of the words: rank descending, then id descending.
SELECT sqlc.embed(m),
       ts_rank(s.document, to_tsquery('chat.search'::regconfig, sqlc.arg(query)::text))::real AS rank
FROM chat.message_search s
JOIN chat.messages m ON m.id = s.message_id
JOIN chat.channels c ON c.id = m.channel_id
WHERE s.document @@ to_tsquery('chat.search'::regconfig, sqlc.arg(query)::text)
  AND m.deleted_at IS NULL AND NOT c.encrypted
  AND cardinality(sqlc.arg(audience)::uuid[]) > 0
  AND (c.kind = 'public' OR NOT sqlc.arg(public_only)::boolean)
  AND ((c.kind = 'public' AND sqlc.arg(public_reads)::boolean) OR NOT EXISTS (
       SELECT 1 FROM unnest(sqlc.arg(audience)::uuid[]) a(id)
       WHERE NOT EXISTS (SELECT 1 FROM chat.members mb WHERE mb.channel_id = c.id AND mb.user_id = a.id)))
  AND (cardinality(sqlc.arg(channel_ids)::uuid[]) = 0 OR m.channel_id = ANY(sqlc.arg(channel_ids)::uuid[]))
  AND (cardinality(sqlc.arg(author_ids)::uuid[]) = 0 OR m.author_id = ANY(sqlc.arg(author_ids)::uuid[]))
  AND (sqlc.narg(since)::timestamptz IS NULL OR m.created_at >= sqlc.narg(since)::timestamptz)
  AND (sqlc.narg(until)::timestamptz IS NULL OR m.created_at < sqlc.narg(until)::timestamptz)
  AND (NOT sqlc.arg(has_file)::boolean
       OR EXISTS (SELECT 1 FROM chat.attachments a WHERE a.message_id = m.id AND a.deleted_at IS NULL))
  AND (NOT sqlc.arg(in_thread)::boolean OR m.thread_root_id IS NOT NULL
       OR EXISTS (SELECT 1 FROM chat.messages r WHERE r.thread_root_id = m.id AND r.deleted_at IS NULL))
ORDER BY rank DESC, m.id DESC
LIMIT sqlc.arg(max_hits)::integer;

-- name: WorkspaceVectors :many
-- By the distance of the vectors of the current model and the current
-- texts to the question's, nearest first: an exact search, which the
-- audience and the filters narrow before it ranks.
SELECT sqlc.embed(m),
       (e.embedding OPERATOR(pgvector.<=>) sqlc.arg(query)::text::pgvector.vector)::real AS distance
FROM chat.message_embeddings e
JOIN chat.messages m ON m.id = e.message_id
JOIN chat.channels c ON c.id = m.channel_id
WHERE e.model = sqlc.arg(model)::text
  AND e.version = (SELECT max(v.version) FROM chat.message_versions v WHERE v.message_id = m.id)
  AND m.deleted_at IS NULL AND NOT c.encrypted
  AND cardinality(sqlc.arg(audience)::uuid[]) > 0
  AND (c.kind = 'public' OR NOT sqlc.arg(public_only)::boolean)
  AND ((c.kind = 'public' AND sqlc.arg(public_reads)::boolean) OR NOT EXISTS (
       SELECT 1 FROM unnest(sqlc.arg(audience)::uuid[]) a(id)
       WHERE NOT EXISTS (SELECT 1 FROM chat.members mb WHERE mb.channel_id = c.id AND mb.user_id = a.id)))
  AND (cardinality(sqlc.arg(channel_ids)::uuid[]) = 0 OR m.channel_id = ANY(sqlc.arg(channel_ids)::uuid[]))
  AND (cardinality(sqlc.arg(author_ids)::uuid[]) = 0 OR m.author_id = ANY(sqlc.arg(author_ids)::uuid[]))
  AND (sqlc.narg(since)::timestamptz IS NULL OR m.created_at >= sqlc.narg(since)::timestamptz)
  AND (sqlc.narg(until)::timestamptz IS NULL OR m.created_at < sqlc.narg(until)::timestamptz)
  AND (NOT sqlc.arg(has_file)::boolean
       OR EXISTS (SELECT 1 FROM chat.attachments a WHERE a.message_id = m.id AND a.deleted_at IS NULL))
  AND (NOT sqlc.arg(in_thread)::boolean OR m.thread_root_id IS NOT NULL
       OR EXISTS (SELECT 1 FROM chat.messages r WHERE r.thread_root_id = m.id AND r.deleted_at IS NULL))
ORDER BY distance, m.id DESC
LIMIT sqlc.arg(max_hits)::integer;

-- name: CitableMessages :many
-- Those of the ids the audience reads now, by the same rules.
SELECT m.id
FROM chat.messages m
JOIN chat.channels c ON c.id = m.channel_id
WHERE m.id = ANY(sqlc.arg(ids)::uuid[])
  AND m.deleted_at IS NULL AND NOT c.encrypted
  AND cardinality(sqlc.arg(audience)::uuid[]) > 0
  AND (c.kind = 'public' OR NOT sqlc.arg(public_only)::boolean)
  AND ((c.kind = 'public' AND sqlc.arg(public_reads)::boolean) OR NOT EXISTS (
       SELECT 1 FROM unnest(sqlc.arg(audience)::uuid[]) a(id)
       WHERE NOT EXISTS (SELECT 1 FROM chat.members mb WHERE mb.channel_id = c.id AND mb.user_id = a.id)));

-- name: QueuedEmbeddings :many
-- The newest queued messages, but those of the skipped pairs of channel
-- and author ("channel/author"), with their current version; a message
-- without text has version 0.
SELECT q.message_id, q.queued_at, m.channel_id, m.author_id, c.kind,
       coalesce((SELECT max(v.version) FROM chat.message_versions v WHERE v.message_id = q.message_id), 0)::integer AS text_version
FROM chat.embedding_queue q
JOIN chat.messages m ON m.id = q.message_id
JOIN chat.channels c ON c.id = m.channel_id
WHERE NOT (m.channel_id::text || '/' || m.author_id::text = ANY(sqlc.arg(skip)::text[]))
ORDER BY q.queued_at DESC, q.message_id DESC
LIMIT sqlc.arg(max_rows)::integer;

-- name: DropQueued :exec
-- Takes messages that need no vector off the queue, each unless it was
-- queued again after it was read (its queued_ats).
DELETE FROM chat.embedding_queue q
USING unnest(sqlc.arg(ids)::uuid[]) WITH ORDINALITY AS i(id, n)
    JOIN unnest(sqlc.arg(queued_ats)::timestamptz[]) WITH ORDINALITY AS a(queued_at, n) USING (n)
WHERE q.message_id = i.id AND q.queued_at <= a.queued_at;

-- name: SaveEmbedding :one
SELECT chat.save_embedding(sqlc.arg(message_id)::uuid, sqlc.arg(text_version)::integer, sqlc.arg(model)::text,
    sqlc.arg(current_model)::text, sqlc.arg(embedding)::text, sqlc.arg(queued_at)::timestamptz, sqlc.arg(at)::timestamptz)::boolean AS stored;

-- name: ResetEmbeddings :exec
SELECT chat.reset_embeddings(sqlc.arg(at)::timestamptz);

-- name: EmbeddingsOf :many
-- Which of the messages have a vector, of which model and since when, for
-- their author's export.
SELECT message_id, model, embedded_at FROM chat.message_embeddings WHERE message_id = ANY(sqlc.arg(ids)::uuid[]);
