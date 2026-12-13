-- Empty: the foreign key from a skill to its source connector goes in the
-- connectors module's first migration, in the transaction that freezes
-- assistant.connectors, so the release before can no longer delete a
-- connector whose skills that would leave behind. The module list
-- migrates this module first, so a foreign key dropped here would be gone
-- while the old table could still be written. The version stays for the
-- test hosts that applied it.

-- +goose Up
SELECT 1;
