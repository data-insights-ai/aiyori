-- contract: v0.1.23 the function that froze the assistant module's old connector tables goes with them (docs/explanation/connectors.md, step 12): the assistant module's migration 00018 dropped the tables and their triggers, the only callers; a rollback to a release before v0.1.23 restores the backup taken before its deploy (deploy/OPERATIONS.md)

-- +goose Up
DROP FUNCTION connectors.old_tables_are_frozen();
