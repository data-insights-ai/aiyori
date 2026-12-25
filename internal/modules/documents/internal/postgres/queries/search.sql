-- name: UnindexedDocuments :many
-- The documents that changed since their index was written, the newest
-- change first, which a round asks for every few seconds. Those that failed
-- come last, the one that waits longest first, so they hold up no other.
-- One a later release wrote waits for that release, and a sealed one is the
-- members' devices' to search.
SELECT d.id FROM documents.documents d
WHERE d.searched_at IS DISTINCT FROM d.updated_at AND d.tree_schema <= sqlc.arg(tree_schema)
  AND NOT EXISTS (SELECT FROM documents.sealed s WHERE s.document_id = d.id)
ORDER BY d.search_failed_at NULLS FIRST, d.updated_at DESC
LIMIT sqlc.arg(row_limit);

-- name: MarkIndexed :execrows
-- None when the document changed again, is gone or sealed, or another
-- process of the api indexed it already.
UPDATE documents.documents d SET searched_at = d.updated_at, search_failed_at = NULL
WHERE d.id = sqlc.arg(id) AND d.updated_at = sqlc.arg(updated_at) AND d.searched_at IS DISTINCT FROM d.updated_at
  AND NOT EXISTS (SELECT FROM documents.sealed s WHERE s.document_id = d.id);

-- name: IndexFailed :exec
UPDATE documents.documents SET search_failed_at = sqlc.arg(at) WHERE id = sqlc.arg(id);

-- name: SetIndex :exec
-- The words are folded already, so they go into the index as they are.
INSERT INTO documents.words (document_id, version, words, places, texts, folded)
VALUES (sqlc.arg(document_id), sqlc.arg(version), sqlc.arg(words)::text::tsvector, sqlc.arg(places)::integer[], sqlc.arg(texts)::text[], sqlc.arg(folded)::text[])
ON CONFLICT (document_id) DO UPDATE SET version = excluded.version, words = excluded.words, places = excluded.places, texts = excluded.texts, folded = excluded.folded;

-- name: FindDocuments :many
-- By the index words_words, then by each phrase: queries and patterns have
-- one element per phrase, for the document's words and for the pieces'
-- folded text, which alone knows the order of a phrase's words. The rank
-- counts the phrases first, then how often their words stand there. Of
-- those within the limit, the piece with the most phrases is what
-- matched, a block before the title. Each array is expanded once: an
-- element read by its number reads the whole array anew. Behind are the
-- documents whose index is of an earlier state, and tree_bytes tells the
-- reader what looking at the current one costs.
SELECT hit.id, hit.channel_id, hit.message_id, hit.title, hit.updated_at, hit.tree_bytes, hit.found::integer AS found, best.place::integer AS place,
       (CASE WHEN best.place < 0 THEN coalesce(hit.texts[2], '') ELSE hit.texts[best.n] END)::text AS text
FROM (
    SELECT d.id, d.channel_id, d.message_id, d.title, d.updated_at, octet_length(d.tree) AS tree_bytes, w.places, w.texts, w.folded, counted.found,
           CASE WHEN sqlc.arg(by_rank)::boolean THEN counted.found ELSE 0 END AS most,
           CASE WHEN sqlc.arg(by_rank)::boolean THEN ts_rank(w.words, sqlc.arg(any_query)::text::tsquery) ELSE 0 END AS often
    FROM documents.words w
    JOIN documents.documents d ON d.id = w.document_id
    CROSS JOIN LATERAL (
        SELECT count(*) AS found
        FROM generate_subscripts(sqlc.arg(queries)::text[], 1) AS p(i)
        WHERE w.words @@ (sqlc.arg(queries)::text[])[p.i]::tsquery
          AND (strpos((sqlc.arg(queries)::text[])[p.i], '&') = 0
               OR EXISTS (SELECT 1 FROM unnest(w.folded) AS f(folded) WHERE f.folded ~ (sqlc.arg(patterns)::text[])[p.i]))
    ) counted
    WHERE w.words @@ sqlc.arg(query)::text::tsquery
      AND counted.found >= sqlc.arg(least)::integer
      AND (d.searched_at IS NOT DISTINCT FROM d.updated_at AND w.version = d.version) <> sqlc.arg(behind)::boolean
      AND d.channel_id = ANY(sqlc.arg(channel_ids)::uuid[])
      AND (sqlc.narg(since)::timestamptz IS NULL OR d.updated_at >= sqlc.narg(since)::timestamptz)
      AND (sqlc.narg(until)::timestamptz IS NULL OR d.updated_at < sqlc.narg(until)::timestamptz)
    ORDER BY most DESC, often DESC, d.updated_at DESC, d.id DESC
    LIMIT sqlc.arg(row_limit)
) hit
CROSS JOIN LATERAL (
    SELECT f.n, p.place
    FROM unnest(hit.folded) WITH ORDINALITY AS f(folded, n)
    JOIN unnest(hit.places) WITH ORDINALITY AS p(place, n) USING (n)
    ORDER BY (SELECT count(*) FROM unnest(sqlc.arg(patterns)::text[]) AS q(pattern) WHERE f.folded ~ q.pattern) DESC,
             p.place < 0, f.n
    LIMIT 1
) best
ORDER BY hit.most DESC, hit.often DESC, hit.updated_at DESC, hit.id DESC;
