-- A revision's grant that the release before 00009 wrote while 00009
-- rolled out holds what the revision reads in contexts; like the older
-- ones 00009 turned, it becomes a command's grant with those as its
-- draft_contexts, so contexts holds only where the run answers.

-- +goose Up
SET LOCAL lock_timeout = '5s';
UPDATE assistant.run_tool_grants SET draft_contexts = contexts, contexts = '{command}'
WHERE cardinality(contexts) > 0 AND contexts <@ '{calendar,conversation}';
