-- A follow-up's or a recurring task's instruction counts as its person's
-- own words to the run it wakes (docs/explanation/trust-rules.md) only when they confirmed the
-- assistant's call that set it in a card: confirmed_by names them, NULL
-- when nobody was asked or a rule let the call through. The work role
-- sets it as it inserts the task; the release before writes none, so its
-- tasks count as unconfirmed.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.tasks ADD COLUMN confirmed_by uuid;
GRANT INSERT (confirmed_by) ON assistant.tasks TO aiyori_work;
