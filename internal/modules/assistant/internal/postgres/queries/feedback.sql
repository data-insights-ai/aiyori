-- name: RatedRun :one
-- The run of an answer as rating needs it.
SELECT id, assistant_id, assistant_version, channel_id, requested_by, trigger, state FROM assistant.runs WHERE id = $1;

-- name: UpsertRating :exec
-- One rating per answer and person; rating again replaces it.
INSERT INTO assistant.ratings (id, run_id, rater_id, helpful, reason, rated_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (run_id, rater_id) DO UPDATE SET helpful = excluded.helpful, reason = excluded.reason, rated_at = excluded.rated_at;

-- name: DeleteRating :execrows
DELETE FROM assistant.ratings WHERE run_id = $1 AND rater_id = $2;

-- name: RatingsOfAnswers :many
-- A person's ratings of the answers named.
SELECT g.id, g.run_id, u.assistant_id, u.assistant_version, g.helpful, g.reason, g.rated_at
FROM assistant.ratings g JOIN assistant.runs u ON u.id = g.run_id
WHERE g.rater_id = $1 AND g.run_id = ANY(@answer_ids::uuid[])
ORDER BY g.id DESC;

-- name: RatingsByRater :many
-- A person's ratings older than the cursor, newest first, for their export.
SELECT g.id, g.run_id, u.assistant_id, u.assistant_version, g.helpful, g.reason, g.rated_at
FROM assistant.ratings g JOIN assistant.runs u ON u.id = g.run_id
WHERE g.rater_id = $1 AND g.id < $2
ORDER BY g.id DESC LIMIT $3;

-- name: DeleteRatingsOf :execrows
-- A deleted account's ratings go with it.
DELETE FROM assistant.ratings WHERE rater_id = $1;

-- name: ForgetRatersBefore :execrows
-- One batch of ratings past their retention: they count on without a name.
-- The outer check repeats the age: a rating changed while the update
-- waited on its row keeps its rater.
UPDATE assistant.ratings SET rater_id = NULL
WHERE rated_at < sqlc.arg(before)::timestamptz AND id IN (
    SELECT g.id FROM assistant.ratings g
    WHERE g.rated_at < sqlc.arg(before)::timestamptz AND g.rater_id IS NOT NULL
    LIMIT sqlc.arg(batch)::bigint);

-- name: VersionResults :many
-- An assistant's versions older than the cursor, newest first, each with
-- its answers (an evaluation's and an observer's decisions are no
-- answers), failures, cost and ratings.
WITH answered AS (
    SELECT assistant_version, count(*) AS answers, count(*) FILTER (WHERE state = 'failed') AS failed,
        sum(cost_usd) AS cost
    FROM assistant.runs
    WHERE assistant_id = @assistant_id AND trigger NOT IN ('evaluation', 'observe') AND assistant_version IS NOT NULL
    GROUP BY assistant_version
), rated AS (
    SELECT u.assistant_version,
        count(*) FILTER (WHERE g.helpful) AS helpful, count(*) FILTER (WHERE NOT g.helpful) AS unhelpful,
        count(*) FILTER (WHERE g.reason = 'wrong') AS wrong, count(*) FILTER (WHERE g.reason = 'incomplete') AS incomplete,
        count(*) FILTER (WHERE g.reason = 'unclear') AS unclear, count(*) FILTER (WHERE g.reason = 'offTopic') AS off_topic,
        count(*) FILTER (WHERE g.reason = 'other') AS other
    FROM assistant.ratings g JOIN assistant.runs u ON u.id = g.run_id
    WHERE u.assistant_id = @assistant_id AND u.assistant_version IS NOT NULL
    GROUP BY u.assistant_version
)
SELECT v.version, v.provider, v.model, v.instructions, v.browser, v.workspace, v.web, v.created_at,
    coalesce(a.answers, 0)::bigint AS answers, coalesce(a.failed, 0)::bigint AS failed,
    coalesce(a.cost, 0)::float8 AS cost_usd,
    coalesce(r.helpful, 0)::bigint AS helpful, coalesce(r.unhelpful, 0)::bigint AS unhelpful,
    coalesce(r.wrong, 0)::bigint AS wrong, coalesce(r.incomplete, 0)::bigint AS incomplete,
    coalesce(r.unclear, 0)::bigint AS unclear, coalesce(r.off_topic, 0)::bigint AS off_topic,
    coalesce(r.other, 0)::bigint AS other
FROM assistant.versions v
LEFT JOIN answered a ON a.assistant_version = v.version
LEFT JOIN rated r ON r.assistant_version = v.version
WHERE v.assistant_id = @assistant_id AND v.version < @before::integer
ORDER BY v.version DESC LIMIT @lim::integer;

-- name: Version :one
SELECT version, provider, model, instructions, browser, workspace, web FROM assistant.versions WHERE assistant_id = $1 AND version = $2;

-- name: EvaluationSets :many
SELECT id, assistant_id, name, questions, created_at, updated_at FROM assistant.evaluation_sets
WHERE assistant_id = $1 ORDER BY name, id;

-- name: EvaluationSet :one
SELECT id, assistant_id, name, questions, created_at, updated_at FROM assistant.evaluation_sets WHERE id = $1;

-- name: CountEvaluationSets :one
SELECT count(*) FROM assistant.evaluation_sets WHERE assistant_id = $1;

-- name: InsertEvaluationSet :exec
INSERT INTO assistant.evaluation_sets (id, assistant_id, name, questions, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $5);

-- name: UpdateAgentEvaluationSet :execrows
UPDATE assistant.evaluation_sets SET name = $2, questions = $3, updated_at = $4 WHERE id = $1;

-- name: DeleteAgentEvaluationSet :execrows
DELETE FROM assistant.evaluation_sets WHERE id = $1;

-- name: InsertEvaluation :exec
INSERT INTO assistant.evaluations (id, assistant_id, set_id, set_name, questions, state, created_at)
VALUES ($1, $2, $3, $4, $5, 'running', $6);

-- name: InsertEvaluationStart :exec
INSERT INTO assistant.evaluation_starts (started_by, started_at) VALUES ($1, $2);

-- name: EvaluationStartsSince :one
-- How many evaluations a person started after a time, deleted ones too.
SELECT count(*) FROM assistant.evaluation_starts WHERE started_by = $1 AND started_at > $2;

-- name: EvaluationStartsOf :many
-- When a person started the evaluations still counted, for their export.
SELECT started_at FROM assistant.evaluation_starts WHERE started_by = $1 ORDER BY started_at;

-- name: DeleteEvaluationStartsOf :exec
DELETE FROM assistant.evaluation_starts WHERE started_by = $1;

-- name: ExpireEvaluationStarts :execrows
-- The starts at or before a time, which count for no limit any more.
DELETE FROM assistant.evaluation_starts WHERE started_at <= $1;

-- name: InsertEvaluationSide :exec
INSERT INTO assistant.evaluation_sides (evaluation_id, side, version, provider, model, instructions) VALUES ($1, $2, $3, $4, $5, $6);

-- name: Evaluations :many
-- An assistant's evaluations older than the cursor, newest first.
SELECT id, assistant_id, set_id, set_name, questions, state, created_at, finished_at FROM assistant.evaluations
WHERE assistant_id = $1 AND id < $2 ORDER BY id DESC LIMIT $3;

-- name: Evaluation :one
SELECT id, assistant_id, set_id, set_name, questions, state, created_at, finished_at FROM assistant.evaluations WHERE id = $1;

-- name: EvaluationSides :many
SELECT evaluation_id, side, version, provider, model, instructions FROM assistant.evaluation_sides
WHERE evaluation_id = ANY(@ids::uuid[]) ORDER BY evaluation_id, side;

-- name: EvaluationAnswers :many
-- What each question was answered with on each side, with the run's
-- tokens and cost; the runs the work role recorded.
SELECT a.question, a.side, a.text, a.state, a.problem, coalesce(u.input_tokens, 0)::integer AS input_tokens,
    coalesce(u.output_tokens, 0)::integer AS output_tokens, coalesce(u.cost_usd, 0)::float8 AS cost_usd
FROM assistant.evaluation_answers a LEFT JOIN assistant.runs u ON u.id = a.run_id
WHERE a.evaluation_id = $1 ORDER BY a.question, a.side;

-- name: DeleteAgentEvaluation :execrows
DELETE FROM assistant.evaluations WHERE id = $1;

-- name: InsertEvaluationAnswer :exec
-- A retried job keeps the answer stored first.
INSERT INTO assistant.evaluation_answers (evaluation_id, question, side, run_id, text, state, problem)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT DO NOTHING;

-- name: FinishEvaluation :execrows
UPDATE assistant.evaluations SET state = $2, finished_at = $3 WHERE id = $1 AND state = 'running';

-- name: VersionsOf :many
-- Every saved version of the assistants named, for their owner's export.
SELECT assistant_id, version, provider, model, instructions, browser, workspace, web, created_at FROM assistant.versions
WHERE assistant_id = ANY(@assistant_ids::uuid[]) ORDER BY assistant_id, version;

-- name: EvaluationSetsOf :many
SELECT id, assistant_id, name, questions, created_at, updated_at FROM assistant.evaluation_sets
WHERE assistant_id = ANY(@assistant_ids::uuid[]) ORDER BY assistant_id, name, id;

-- name: EvaluationsOf :many
SELECT id, assistant_id, set_id, set_name, questions, state, created_at, finished_at FROM assistant.evaluations
WHERE assistant_id = ANY(@assistant_ids::uuid[]) ORDER BY assistant_id, id;

-- name: EvaluationAnswersOf :many
-- The answers of the evaluations named, with their runs' tokens and cost.
SELECT a.evaluation_id, a.question, a.side, a.text, a.state, a.problem, coalesce(u.input_tokens, 0)::integer AS input_tokens,
    coalesce(u.output_tokens, 0)::integer AS output_tokens, coalesce(u.cost_usd, 0)::float8 AS cost_usd
FROM assistant.evaluation_answers a LEFT JOIN assistant.runs u ON u.id = a.run_id
WHERE a.evaluation_id = ANY(@ids::uuid[]) ORDER BY a.evaluation_id, a.question, a.side;

-- name: DeleteEvaluationSetsOf :exec
DELETE FROM assistant.evaluation_sets WHERE assistant_id = ANY(@assistant_ids::uuid[]);

-- name: DeleteEvaluationsOf :exec
DELETE FROM assistant.evaluations WHERE assistant_id = ANY(@assistant_ids::uuid[]);

-- name: DeleteOlderVersionsOf :exec
-- Every version but the current one, which the assistant runs on.
DELETE FROM assistant.versions v USING assistant.assistants a
WHERE v.assistant_id = a.user_id AND a.user_id = ANY(@assistant_ids::uuid[]) AND v.version <> a.version;

-- name: ExpireEvaluations :execrows
-- One batch of evaluations finished before a time, with their sides and
-- answers; their runs stay for billing.
DELETE FROM assistant.evaluations
WHERE id IN (
    SELECT e.id FROM assistant.evaluations e
    WHERE e.finished_at < sqlc.arg(before)::timestamptz
    LIMIT sqlc.arg(batch)::bigint);
