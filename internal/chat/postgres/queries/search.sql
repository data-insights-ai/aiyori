-- Search (CHAT-4). Both queries hold the same rules: only messages that
-- are not deleted, in channels that are not encrypted and that the user
-- reads (public unless a guest, public_reads; or a member; admins get
-- nothing more), and the filters,
-- where an empty array or a null bound means "any". Keep their WHERE
-- clauses alike. The service resolves in: and from: names to ids first.

-- name: SearchText :many
-- By the words, after the cursor: by_rank orders by rank descending, then
-- id descending; else newest first, by id descending, with a key of 0 for
-- every hit in place of the rank.
SELECT sqlc.embed(m),
       ts_rank(s.document, to_tsquery('chat.search'::regconfig, sqlc.arg(query)::text))::real AS rank
FROM chat.message_search s
JOIN chat.messages m ON m.id = s.message_id
JOIN chat.channels c ON c.id = m.channel_id
WHERE s.document @@ to_tsquery('chat.search'::regconfig, sqlc.arg(query)::text)
  AND m.deleted_at IS NULL AND NOT c.encrypted
  AND ((c.kind = 'public' AND sqlc.arg(public_reads)::boolean)
       OR EXISTS (SELECT 1 FROM chat.members mb WHERE mb.channel_id = c.id AND mb.user_id = sqlc.arg(user_id)))
  AND (cardinality(sqlc.arg(channel_ids)::uuid[]) = 0 OR m.channel_id = ANY(sqlc.arg(channel_ids)::uuid[]))
  AND (cardinality(sqlc.arg(author_ids)::uuid[]) = 0 OR m.author_id = ANY(sqlc.arg(author_ids)::uuid[]))
  AND (sqlc.narg(since)::timestamptz IS NULL OR m.created_at >= sqlc.narg(since)::timestamptz)
  AND (sqlc.narg(until)::timestamptz IS NULL OR m.created_at < sqlc.narg(until)::timestamptz)
  AND (NOT sqlc.arg(has_file)::boolean
       OR EXISTS (SELECT 1 FROM chat.attachments a WHERE a.message_id = m.id AND a.deleted_at IS NULL))
  AND (NOT sqlc.arg(in_thread)::boolean OR m.thread_root_id IS NOT NULL
       OR EXISTS (SELECT 1 FROM chat.messages r WHERE r.thread_root_id = m.id AND r.deleted_at IS NULL))
  AND (CASE WHEN sqlc.arg(by_rank)::boolean
             THEN ts_rank(s.document, to_tsquery('chat.search'::regconfig, sqlc.arg(query)::text))::real ELSE 0 END, m.id)
      < (sqlc.arg(after_rank)::real, sqlc.arg(after_id)::uuid)
ORDER BY CASE WHEN sqlc.arg(by_rank)::boolean THEN ts_rank(s.document, to_tsquery('chat.search'::regconfig, sqlc.arg(query)::text))::real ELSE 0 END DESC,
         m.id DESC
LIMIT sqlc.arg(max_hits)::integer;

-- name: SearchFiltered :many
-- By the filters alone, messages of files only too: newest first, older
-- than the cursor id. in: uses messages_channel, from: messages_author,
-- a date messages_created.
SELECT m.*
FROM chat.messages m
JOIN chat.channels c ON c.id = m.channel_id
WHERE m.id < sqlc.arg(after_id)::uuid
  AND m.deleted_at IS NULL AND NOT c.encrypted AND m.system IS NULL
  AND ((c.kind = 'public' AND sqlc.arg(public_reads)::boolean)
       OR EXISTS (SELECT 1 FROM chat.members mb WHERE mb.channel_id = c.id AND mb.user_id = sqlc.arg(user_id)))
  AND (cardinality(sqlc.arg(channel_ids)::uuid[]) = 0 OR m.channel_id = ANY(sqlc.arg(channel_ids)::uuid[]))
  AND (cardinality(sqlc.arg(author_ids)::uuid[]) = 0 OR m.author_id = ANY(sqlc.arg(author_ids)::uuid[]))
  AND (sqlc.narg(since)::timestamptz IS NULL OR m.created_at >= sqlc.narg(since)::timestamptz)
  AND (sqlc.narg(until)::timestamptz IS NULL OR m.created_at < sqlc.narg(until)::timestamptz)
  AND (NOT sqlc.arg(has_file)::boolean
       OR EXISTS (SELECT 1 FROM chat.attachments a WHERE a.message_id = m.id AND a.deleted_at IS NULL))
  AND (NOT sqlc.arg(in_thread)::boolean OR m.thread_root_id IS NOT NULL
       OR EXISTS (SELECT 1 FROM chat.messages r WHERE r.thread_root_id = m.id AND r.deleted_at IS NULL))
ORDER BY m.id DESC
LIMIT sqlc.arg(max_hits)::integer;

-- name: ChannelIDsByName :many
SELECT id FROM chat.channels WHERE name = ANY(sqlc.arg(names)::text[]);

-- name: AudienceChannels :many
-- The channels an audience reads, by the rules of the workspace search
-- (embeddings.sql), of channel_ids unless that is empty.
SELECT c.id
FROM chat.channels c
WHERE NOT c.encrypted
  AND cardinality(sqlc.arg(audience)::uuid[]) > 0
  AND (c.kind = 'public' OR NOT sqlc.arg(public_only)::boolean)
  AND ((c.kind = 'public' AND sqlc.arg(public_reads)::boolean) OR NOT EXISTS (
       SELECT 1 FROM unnest(sqlc.arg(audience)::uuid[]) a(id)
       WHERE NOT EXISTS (SELECT 1 FROM chat.members mb WHERE mb.channel_id = c.id AND mb.user_id = a.id)))
  AND (cardinality(sqlc.arg(channel_ids)::uuid[]) = 0 OR c.id = ANY(sqlc.arg(channel_ids)::uuid[]));

-- name: SetSearchTimeout :exec
-- For the rest of the transaction: a search that runs longer is cancelled.
SELECT set_config('statement_timeout', sqlc.arg(timeout)::text, true);
