-- How far a run got that is not over: the rounds whose tools ran, the
-- text and what the calls used, so the job that goes on after a deploy or
-- a crash resumes from them and no tool that acted runs twice. began says
-- the last call, without a result, was let run and may have acted;
-- without it that call waits for the decision confirmation_id took. usage
-- is what the run's row does not hold yet, with what paid it, NULL once
-- it does (FinishRun).
-- The row goes when the run ends. The work role writes it; the api drops
-- an erased person's. The release before reads nothing of it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE assistant.answer_progress (
    reply_id        uuid PRIMARY KEY,
    requested_by    uuid NOT NULL,
    confirmation_id uuid,
    turns           jsonb NOT NULL CHECK (octet_length(turns::text) <= 1048576),
    text            text NOT NULL,
    usage           jsonb,
    began           boolean NOT NULL,
    kept_at         timestamptz NOT NULL
);
CREATE INDEX answer_progress_kept_at ON assistant.answer_progress (kept_at);
CREATE INDEX answer_progress_requested_by ON assistant.answer_progress (requested_by);
GRANT SELECT, INSERT, UPDATE, DELETE ON assistant.answer_progress TO aiyori_work;
GRANT SELECT (reply_id, requested_by), UPDATE (usage), DELETE ON assistant.answer_progress TO aiyori_app;
