-- widens: entries_by_kind admits 'poll', a closed poll's decision (docs/adr/0038-channel-document-and-polls.md, "Outcome"); every row an earlier release wrote passes it, and after a rollback the release before answers such an entry with by "poll" as stored and treats it as an entry by automation (in effect while acting, else a proposal)
-- A closed poll adds its decision to the channel's record by "poll".

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE memory.entries DROP CONSTRAINT entries_by_kind;
ALTER TABLE memory.entries ADD CONSTRAINT entries_by_kind CHECK (by_kind IN ('person', 'assistant', 'workflow', 'poll')) NOT VALID;
