-- Google's writing accesses (docs/explanation/connectors.md, step 4): a person may also let
-- Aiyori change their calendar's events and their Drive, edit their
-- documents, spreadsheets and presentations, and send and label their
-- own mail. The release before offers only the accesses it knows: one it
-- does not know asks Google for no scope and grants nothing.

-- +goose Up
UPDATE connectors.servers
SET accesses = '{calendar,calendarDetails,calendarWrite,drive,driveWrite,documents,personalMail,personalMailDrafts,personalMailSend,personalMailModify}',
    description = 'Your Google Calendar, Drive, Docs, Sheets, Slides and Gmail.'
WHERE id = '0193f2a0-0000-7000-8000-00000000600e';
