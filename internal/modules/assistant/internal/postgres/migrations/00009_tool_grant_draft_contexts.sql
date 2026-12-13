-- A grant's contexts held two things: where the run answers (answers,
-- mentions) and what a draft revision reads (calendar). They part:
-- contexts keeps where the run answers, now one place of answers,
-- mentions or command (a slash command's or a revision's private
-- answer), and draft_contexts what a revision reads. The release before
-- reads contexts only for mentions, which stays where it was, so it runs
-- on rows of this one; a revision it writes, with its context in
-- contexts, reads as a command's; any other contexts read as a
-- mention's, whose answer is held. The table's grants (SELECT, INSERT for
-- aiyori_app) cover the column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.run_tool_grants ADD COLUMN draft_contexts text[] NOT NULL DEFAULT '{}';
UPDATE assistant.run_tool_grants
SET draft_contexts = contexts, contexts = '{command}'
WHERE contexts <@ '{calendar,conversation}';
COMMENT ON COLUMN assistant.run_tool_grants.contexts IS 'where the run answers: {answers}, {mentions} or {command}';
