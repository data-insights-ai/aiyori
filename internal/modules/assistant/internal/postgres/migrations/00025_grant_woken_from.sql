-- A woken run's grant (a follow-up's or a task's) keeps where it came
-- from: the run that set the task (woken_from) and whether the person set
-- the task through the API (person_set). The work role writes the tasks
-- it sets, so the audit log names who asked a woken run only for a task
-- the person set (ADR 0011). The release before writes neither: its woken
-- grants name nobody in the audit log.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.run_tool_grants ADD COLUMN woken_from uuid, ADD COLUMN person_set boolean NOT NULL DEFAULT false;
