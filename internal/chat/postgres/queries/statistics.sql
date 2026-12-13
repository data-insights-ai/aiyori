-- name: WeeklyMessages :many
-- Public channels only: the statistics say nothing about private and
-- direct conversations. A system message is nobody's message.
SELECT p.start::timestamptz AS start, count(m.id)::integer AS messages,
       coalesce(array_agg(DISTINCT m.author_id) FILTER (WHERE m.id IS NOT NULL), '{}')::uuid[] AS authors
FROM (SELECT s.start, e.until
      FROM unnest(@starts::timestamptz[]) WITH ORDINALITY AS s(start, n)
      JOIN unnest(@ends::timestamptz[]) WITH ORDINALITY AS e(until, n) USING (n)) AS p
LEFT JOIN (chat.messages m JOIN chat.channels c ON c.id = m.channel_id AND c.kind = 'public')
       ON m.created_at >= p.start AND m.created_at < p.until AND m.system IS NULL
GROUP BY p.start
ORDER BY p.start;

-- name: WeeklyUploads :many
SELECT p.start::timestamptz AS start, coalesce(sum(a.size), 0)::bigint AS bytes
FROM (SELECT s.start, e.until
      FROM unnest(@starts::timestamptz[]) WITH ORDINALITY AS s(start, n)
      JOIN unnest(@ends::timestamptz[]) WITH ORDINALITY AS e(until, n) USING (n)) AS p
LEFT JOIN (chat.attachments a JOIN chat.channels c ON c.id = a.channel_id AND c.kind = 'public')
       ON a.created_at >= p.start AND a.created_at < p.until AND a.deleted_at IS NULL
GROUP BY p.start
ORDER BY p.start;

-- name: StoredBytes :one
-- Every channel's: what the blob store holds, for capacity.
SELECT coalesce(sum(size), 0)::bigint FROM chat.attachments WHERE deleted_at IS NULL;
